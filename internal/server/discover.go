package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/model"
)

// RepoFetcher lists the repositories the viewer can access.
type RepoFetcher func(ctx context.Context) (model.RepoList, error)

// PRSearcher searches PRs. repos is the (cached) repository list, set only for scope "all".
type PRSearcher func(ctx context.Context, p github.SearchParams, repos model.RepoList) (model.PRSearchResult, error)

const (
	reposTTL  = 5 * time.Minute
	searchTTL = 30 * time.Second
	// discoveryTimeout bounds one shared fetch; it is independent of the
	// requesting client so that one client leaving does not fail the others.
	discoveryTimeout = 2 * time.Minute
	maxSearchEntries = 200
)

type flight[V any] struct {
	done chan struct{}
	val  V
	err  error
}

type cached[V any] struct {
	val V
	at  time.Time
}

// ttlCache is an in-memory cache with a shared in-flight fetch per key:
// concurrent callers (also with refresh) wait for one fetch. Errors are not cached.
type ttlCache[V any] struct {
	mu      sync.Mutex
	entries map[string]cached[V]
	flights map[string]*flight[V]
}

func (c *ttlCache[V]) get(ctx context.Context, key string, ttl time.Duration, refresh bool, fetch func(context.Context) (V, error)) (V, error) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries, c.flights = map[string]cached[V]{}, map[string]*flight[V]{}
	}
	if e, ok := c.entries[key]; ok && !refresh && time.Since(e.at) < ttl {
		c.mu.Unlock()
		return e.val, nil
	}
	f, running := c.flights[key]
	if !running {
		f = &flight[V]{done: make(chan struct{})}
		c.flights[key] = f
		go func() {
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discoveryTimeout)
			defer cancel()
			f.val, f.err = fetch(fctx)
			c.mu.Lock()
			delete(c.flights, key)
			if f.err == nil {
				if len(c.entries) >= maxSearchEntries {
					for k, e := range c.entries {
						if time.Since(e.at) >= ttl {
							delete(c.entries, k)
						}
					}
				}
				for len(c.entries) >= maxSearchEntries { // many users: drop the oldest
					oldest := ""
					for k, e := range c.entries {
						if oldest == "" || e.at.Before(c.entries[oldest].at) {
							oldest = k
						}
					}
					delete(c.entries, oldest)
				}
				c.entries[key] = cached[V]{val: f.val, at: time.Now()}
			}
			c.mu.Unlock()
			close(f.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		return f.val, f.err
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	}
}

func (s *srv) discoveryAvailable(w http.ResponseWriter, ok bool) bool {
	if s.o.Config.Local || !ok {
		writeErr(w, http.StatusBadRequest, "listing repositories and searching PRs is not available in local mode")
		return false
	}
	return true
}

// peek returns the cached value for key regardless of its age.
func (c *ttlCache[V]) peek(key string) (V, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	return e.val, e.at, ok
}

// seed stores a value fetched at the given time, unless the key is already set.
func (c *ttlCache[V]) seed(key string, val V, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries, c.flights = map[string]cached[V]{}, map[string]*flight[V]{}
	}
	if _, ok := c.entries[key]; !ok {
		c.entries[key] = cached[V]{val: val, at: at}
	}
}

const reposKey = "repos"

// userKey makes a cache key private to the user of ctx. Outside hosted mode
// there is no token and the key is unchanged.
func userKey(ctx context.Context, key string) string {
	if o := auth.Owner(ctx); o != "" {
		return o + "\x00" + key
	}
	return key
}

// repoCacheFile is the on-disk form of the repository list.
type repoCacheFile struct {
	Schema int            `json:"schema"`
	List   model.RepoList `json:"list"`
	Orgs   []string       `json:"orgs"`
}

const repoCacheSchema = 1

func (s *srv) loadRepoCache() {
	if s.o.ReposCacheFile == "" {
		return
	}
	data, err := os.ReadFile(s.o.ReposCacheFile)
	if err != nil {
		return
	}
	var f repoCacheFile
	if json.Unmarshal(data, &f) != nil || f.Schema != repoCacheSchema {
		return
	}
	at, err := time.Parse(time.RFC3339, f.List.FetchedAt)
	if err != nil {
		return
	}
	f.List.Orgs = f.Orgs
	s.repos.seed(reposKey, f.List, at)
}

// fetchRepos reads the list from GitHub, stamps it and persists it.
func (s *srv) fetchRepos(ctx context.Context) (model.RepoList, error) {
	l, err := s.o.Repos(ctx)
	if err != nil {
		return l, err
	}
	l.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	if s.o.ReposCacheFile != "" {
		if data, err := json.Marshal(repoCacheFile{Schema: repoCacheSchema, List: l, Orgs: l.Orgs}); err == nil {
			tmp := s.o.ReposCacheFile + ".tmp"
			if os.MkdirAll(filepath.Dir(tmp), 0o755) == nil && os.WriteFile(tmp, data, 0o600) == nil {
				_ = os.Rename(tmp, s.o.ReposCacheFile)
			}
		}
	}
	return l, nil
}

// repoList returns the repository list. A list older than reposTTL is served
// as is, marked stale, while one shared refresh runs in the background: with
// hundreds of repositories a fresh read takes several seconds.
func (s *srv) repoList(ctx context.Context, refresh bool) (model.RepoList, error) {
	rkey := userKey(ctx, reposKey)
	if !refresh {
		if l, at, ok := s.repos.peek(rkey); ok && time.Since(at) >= reposTTL {
			go func() {
				_, _ = s.repos.get(context.WithoutCancel(ctx), rkey, reposTTL, true, s.fetchRepos)
			}()
			l.Stale = true
			return l, nil
		}
	}
	return s.repos.get(ctx, rkey, reposTTL, refresh, s.fetchRepos)
}

func (s *srv) reposHandler(w http.ResponseWriter, r *http.Request) {
	if !s.discoveryAvailable(w, s.o.Repos != nil) {
		return
	}
	l, err := s.repoList(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		if r.Context().Err() == nil {
			writeFailure(w, err)
		}
		return
	}
	if l.Repos == nil {
		l.Repos = []model.RepoSummary{}
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *srv) searchPRs(w http.ResponseWriter, r *http.Request) {
	if !s.discoveryAvailable(w, s.o.SearchPRs != nil) {
		return
	}
	q := r.URL.Query()
	p := github.SearchParams{Scope: q.Get("scope"), State: q.Get("state"), Text: strings.TrimSpace(q.Get("q")), Limit: defaultLimit}
	if p.State == "" {
		p.State = "open"
	}
	if p.Scope == "" {
		p.Scope = "review-requested"
	}
	if !slices.Contains(github.SearchScopes, p.Scope) {
		writeErr(w, http.StatusBadRequest, "scope must be "+strings.Join(github.SearchScopes, ", "))
		return
	}
	if !slices.Contains(github.SearchStates, p.State) {
		writeErr(w, http.StatusBadRequest, "state must be "+strings.Join(github.SearchStates, ", "))
		return
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 {
			writeErr(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		p.Limit = min(n, maxLimit)
	}
	refresh := q.Get("refresh") == "1"
	key := strings.Join([]string{p.Scope, p.State, strconv.Itoa(p.Limit), p.Text}, "\x00")
	res, err := s.searches.get(r.Context(), userKey(r.Context(), key), searchTTL, refresh, func(ctx context.Context) (model.PRSearchResult, error) {
		var repos model.RepoList
		if p.Scope == "all" && s.o.Repos != nil {
			var err error
			if repos, err = s.repoList(ctx, false); err != nil {
				return model.PRSearchResult{}, err
			}
		}
		return s.o.SearchPRs(ctx, p, repos)
	})
	if err != nil {
		if r.Context().Err() == nil {
			writeFailure(w, err)
		}
		return
	}
	if res.PRs == nil {
		res.PRs = []model.PRSummary{}
	}
	writeJSON(w, http.StatusOK, res)
}
