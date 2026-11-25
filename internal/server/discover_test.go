package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/model"
)

func TestDiscoveryLocalMode(t *testing.T) {
	h := New(Options{Config: Config{Local: true}})
	for _, u := range []string{"/api/repos", "/api/search/prs?scope=all"} {
		if rec := get(h, u, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", u, rec.Code, rec.Body)
		}
	}
}

func TestDiscoveryHostGuard(t *testing.T) {
	h := New(Options{Port: 7878, Repos: func(context.Context) (model.RepoList, error) { return model.RepoList{}, nil }})
	if rec := get(h, "/api/repos", "http://evil.example"); rec.Code != 403 {
		t.Errorf("origin: %d", rec.Code)
	}
}

func TestReposHandlerCache(t *testing.T) {
	var calls atomic.Int32
	list := model.RepoList{Viewer: "jdoe", Orgs: []string{"hidden"}, Repos: []model.RepoSummary{{NameWithOwner: "a/b", Owner: "a", Name: "b", OpenPRs: 2}}}
	h := New(Options{Repos: func(context.Context) (model.RepoList, error) { calls.Add(1); return list, nil }})
	for range 3 {
		rec := get(h, "/api/repos", "")
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 4 || len(got["fetchedAt"]) == 0 || string(got["viewer"]) != `"jdoe"` || string(got["truncated"]) != "false" || !strings.Contains(string(got["repos"]), `"openPRs":2`) {
			t.Errorf("body: %s", rec.Body)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("fetches = %d, want 1 (cached)", calls.Load())
	}
	get(h, "/api/repos?refresh=1", "")
	if calls.Load() != 2 {
		t.Errorf("refresh=1 must refetch: %d", calls.Load())
	}
}

func TestReposHandlerNeverNullAndErrors(t *testing.T) {
	h := New(Options{Repos: func(context.Context) (model.RepoList, error) { return model.RepoList{}, nil }})
	if rec := get(h, "/api/repos", ""); !strings.Contains(rec.Body.String(), `"repos":[]`) {
		t.Errorf("null repos: %s", rec.Body)
	}
	var fail atomic.Bool
	fail.Store(true)
	h = New(Options{Repos: func(context.Context) (model.RepoList, error) {
		if fail.Load() {
			return model.RepoList{}, &github.StatusError{Code: 401, Msg: "not authenticated"}
		}
		return model.RepoList{Repos: []model.RepoSummary{}}, nil
	}})
	if rec := get(h, "/api/repos", ""); rec.Code != 401 || !strings.Contains(rec.Body.String(), "not authenticated") {
		t.Errorf("status error: %d %s", rec.Code, rec.Body)
	}
	fail.Store(false)
	if rec := get(h, "/api/repos", ""); rec.Code != 200 { // errors are not cached
		t.Errorf("after failure: %d", rec.Code)
	}
	h = New(Options{Repos: func(context.Context) (model.RepoList, error) { return model.RepoList{}, errors.New("boom") }})
	if rec := get(h, "/api/repos", ""); rec.Code != 502 {
		t.Errorf("plain error: %d", rec.Code)
	}
}

func TestReposSingleflight(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	h := New(Options{Repos: func(context.Context) (model.RepoList, error) {
		calls.Add(1)
		<-release
		return model.RepoList{Repos: []model.RepoSummary{}}, nil
	}})
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = get(h, "/api/repos?refresh=1", "").Code }()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("concurrent requests made %d fetches, want 1", calls.Load())
	}
	for _, c := range codes {
		if c != 200 {
			t.Errorf("codes: %v", codes)
		}
	}
}

type searchCall struct {
	p     github.SearchParams
	repos int
}

func searchHandler(calls *[]searchCall, mu *sync.Mutex, repoCalls *atomic.Int32) (opts Options) {
	opts.Repos = func(context.Context) (model.RepoList, error) {
		repoCalls.Add(1)
		return model.RepoList{Repos: []model.RepoSummary{{NameWithOwner: "a/b"}}}, nil
	}
	opts.SearchPRs = func(_ context.Context, p github.SearchParams, repos model.RepoList) (model.PRSearchResult, error) {
		mu.Lock()
		*calls = append(*calls, searchCall{p, len(repos.Repos)})
		mu.Unlock()
		return model.PRSearchResult{Scope: p.Scope}, nil // nil PRs
	}
	return opts
}

func TestSearchPRsHandler(t *testing.T) {
	var (
		calls     []searchCall
		mu        sync.Mutex
		repoCalls atomic.Int32
	)
	h := New(searchHandler(&calls, &mu, &repoCalls))

	rec := get(h, "/api/search/prs?scope=authored&state=closed&q=%20fix%20bug%20&limit=500", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"prs":[]`) || !strings.Contains(rec.Body.String(), `"scope":"authored"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if want := (github.SearchParams{Scope: "authored", State: "closed", Text: "fix bug", Limit: 200}); calls[0].p != want || calls[0].repos != 0 {
		t.Errorf("call: %+v", calls[0])
	}
	// defaults
	get(h, "/api/search/prs", "")
	if want := (github.SearchParams{Scope: "review-requested", State: "open", Limit: 50}); calls[1].p != want {
		t.Errorf("defaults: %+v", calls[1].p)
	}
	// scope=all hands the cached repo list to the searcher.
	get(h, "/api/search/prs?scope=all", "")
	get(h, "/api/search/prs?scope=all&q=x", "")
	if calls[2].repos != 1 || repoCalls.Load() != 1 {
		t.Errorf("all: repos=%d repoFetches=%d", calls[2].repos, repoCalls.Load())
	}
}

func TestSearchPRsCache(t *testing.T) {
	var (
		calls     []searchCall
		mu        sync.Mutex
		repoCalls atomic.Int32
	)
	h := New(searchHandler(&calls, &mu, &repoCalls))
	get(h, "/api/search/prs?scope=involved&state=open&q=a", "")
	get(h, "/api/search/prs?scope=involved&state=open&q=a", "")
	if len(calls) != 1 {
		t.Fatalf("same key must hit the cache: %d", len(calls))
	}
	for _, u := range []string{"state=open&q=b", "state=open&q=a&limit=10", "state=all&q=a"} {
		get(h, "/api/search/prs?scope=involved&"+u, "")
	}
	if len(calls) != 4 {
		t.Errorf("different keys must refetch: %d", len(calls))
	}
	get(h, "/api/search/prs?scope=involved&state=open&q=a&refresh=1", "")
	if len(calls) != 5 {
		t.Errorf("refresh=1 must bypass: %d", len(calls))
	}
}

func TestSearchPRsValidation(t *testing.T) {
	var (
		calls     []searchCall
		mu        sync.Mutex
		repoCalls atomic.Int32
	)
	h := New(searchHandler(&calls, &mu, &repoCalls))
	for _, u := range []string{
		"scope=bogus", "scope=all&state=bogus", "limit=0", "limit=abc", "limit=-3", "scope=Authored",
	} {
		if rec := get(h, "/api/search/prs?"+u, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", u, rec.Code, rec.Body)
		}
	}
	if len(calls) != 0 {
		t.Errorf("invalid requests reached GitHub: %d", len(calls))
	}
}

func TestSearchPRsError(t *testing.T) {
	h := New(Options{SearchPRs: func(context.Context, github.SearchParams, model.RepoList) (model.PRSearchResult, error) {
		return model.PRSearchResult{}, &github.StatusError{Code: 403, Msg: "rate limited"}
	}})
	if rec := get(h, "/api/search/prs?scope=authored", ""); rec.Code != 403 || !strings.Contains(rec.Body.String(), "rate limited") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestReposPersistedAndServedStale(t *testing.T) {
	file := filepath.Join(t.TempDir(), "repos.json")
	var calls atomic.Int32
	fetch := func(context.Context) (model.RepoList, error) {
		calls.Add(1)
		return model.RepoList{Viewer: "jdoe", Orgs: []string{"acme"}, Repos: []model.RepoSummary{{NameWithOwner: "a/b"}}}, nil
	}
	if rec := get(New(Options{Repos: fetch, ReposCacheFile: file}), "/api/repos", ""); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	// Age the persisted list past the TTL: a new server serves it at once,
	// marked stale, and refreshes in the background.
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var f repoCacheFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Orgs) != 1 {
		t.Fatalf("orgs not persisted: %s", data)
	}
	f.List.FetchedAt = time.Now().Add(-2 * reposTTL).UTC().Format(time.RFC3339)
	data, _ = json.Marshal(f)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}

	h := New(Options{Repos: fetch, ReposCacheFile: file})
	rec := get(h, "/api/repos", "")
	var got model.RepoList
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Stale || len(got.Repos) != 1 {
		t.Fatalf("want a stale list, got %s (%v)", rec.Body, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if calls.Load() != 2 {
		t.Fatalf("background refresh did not run: %d fetches", calls.Load())
	}
	for time.Now().Before(deadline) {
		rec = get(h, "/api/repos", "")
		got = model.RepoList{}
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if !got.Stale {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("list stayed stale after the refresh")
}
