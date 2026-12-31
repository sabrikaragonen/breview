// Package server serves the review API, raw file contents and the embedded frontend.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/ai"
	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

// FileReader returns the content of a repo-relative file at a commit.
type FileReader = session.FileReader

// Initial is the PR the UI should open on.
type Initial struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// Config is the response of GET /api/config.
type Config struct {
	DefaultRepo string   `json:"defaultRepo"`
	Local       bool     `json:"local"`
	Initial     *Initial `json:"initial,omitempty"`
	// Version is the breview build version (additive field).
	Version string `json:"version"`
}

// PRLister lists PRs of a (validated) repo.
type PRLister func(ctx context.Context, repo, state, query string, limit int) ([]model.PRSummary, error)

// ConversationFetcher loads the description, comments and review threads of a (validated) PR.
type ConversationFetcher func(ctx context.Context, repo string, number int) (model.Conversation, error)

// Write operations on a (validated) PR; implemented in internal/github, injectable for tests.
type (
	CommentAdder   func(ctx context.Context, repo string, number int, body string) (model.Comment, error)
	ThreadAdder    func(ctx context.Context, repo string, number int, t model.NewThread) (model.Thread, error)
	ThreadReplier  func(ctx context.Context, repo string, number int, threadID, body string) (model.Comment, error)
	ThreadResolver func(ctx context.Context, repo string, number int, threadID string, resolved bool) (model.ThreadResolution, error)
	// ViewerFetcher returns the login of the authenticated GitHub user.
	ViewerFetcher func(ctx context.Context) (string, error)
)

const (
	// maxBodyBytes bounds a write request's JSON body.
	maxBodyBytes = 256 << 10
	// maxCommentLen bounds a comment body (GitHub's own limit).
	maxCommentLen = 65536
	// viewerWait is how long /api/config waits for the viewer login on a cold start.
	viewerWait = 2 * time.Second
)

// conversationTTL is how long a fetched conversation is reused unless refresh=1.
const conversationTTL = 20 * time.Second

// Options configures the handler.
type Options struct {
	Config   Config
	Sessions *session.Manager // PR mode
	ListPRs  PRLister         // PR mode
	// Conversation serves /api/conversation (PR mode); responses are cached in memory for ConversationTTL.
	Conversation    ConversationFetcher
	ConversationTTL time.Duration // 0 means conversationTTL
	// Write endpoints (PR mode); each is unavailable (400) when nil.
	AddComment    CommentAdder
	AddThread     ThreadAdder
	ReplyThread   ThreadReplier
	ResolveThread ThreadResolver
	SubmitReview  ReviewSubmitter
	// Repos serves /api/repos (cached 5 min); SearchPRs serves /api/search/prs (cached 30 s). PR mode only.
	Repos RepoFetcher
	// ReposCacheFile, when set, persists the repository list so the next start
	// can show it immediately while a fresh one loads.
	ReposCacheFile string
	SearchPRs      PRSearcher
	Checks         ChecksFetcher  // serves /api/checks (PR mode), cached 20 s
	Viewer         ViewerFetcher  // resolved lazily, once, for /api/config
	Host           string         // extra allowed Host name (the --host value); loopback names are always allowed
	Port           int            // the port the server listens on; non-zero enables the Host port check
	Local          *session.Entry // local mode: the single review
	Static         fs.FS          // may be nil (API only)
	// AI runs AI summaries with a locally installed agent CLI; the endpoints answer 404 when nil.
	AI *ai.Service
	// Update serves the update notice in /api/config and POST /api/update; nil disables both.
	Update Updater
	// Restart is called with the new executable once an update is installed (the server then re-execs it).
	Restart func(exe string)
	// Hosted, when set, serves many users, each with their own GitHub token. It
	// turns off AI summaries, self-update, the default repository and the
	// on-disk repository cache.
	Hosted *Hosted
}

var allowedOrigins = map[string]bool{
	"http://localhost:5173": true,
	"http://127.0.0.1:5173": true,
}

const (
	defaultLimit = 50
	maxLimit     = 200
)

// New builds the HTTP handler.
func New(o Options) http.Handler {
	if o.Hosted != nil {
		o.AI, o.Update, o.Restart, o.Local, o.Viewer = nil, nil, nil, nil, nil
		o.ReposCacheFile, o.Config.DefaultRepo, o.Config.Initial, o.Config.Local = "", "", nil, false
	}
	s := &srv{o: o, convs: map[convKey]convEntry{}, gen: map[session.Key]int{}, viewer: &viewerCache{fetch: o.Viewer}}
	if o.Hosted != nil {
		s.gate = newGate(*o.Hosted, o.Config.Version)
	}
	s.loadRepoCache()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/comments", s.postComment)
	mux.HandleFunc("POST /api/threads", s.postThread)
	mux.HandleFunc("POST /api/threads/reply", s.postReply)
	mux.HandleFunc("POST /api/threads/resolve", s.postResolve)
	mux.HandleFunc("GET /api/ai/providers", s.aiProviders)
	mux.HandleFunc("POST /api/ai/summary", s.postAISummary)
	mux.HandleFunc("GET /api/ai/summary", s.getAISummary)
	mux.HandleFunc("DELETE /api/ai/summary", s.deleteAISummary)
	mux.HandleFunc("POST /api/review/submit", s.postReview)
	mux.HandleFunc("GET /api/prs", s.prs)
	mux.HandleFunc("GET /api/repos", s.reposHandler)
	mux.HandleFunc("GET /api/search/prs", s.searchPRs)
	mux.HandleFunc("GET /api/review", s.review)
	mux.HandleFunc("GET /api/conversation", s.conversation)
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/checks", checksHandler(s, o.Checks))
	mux.HandleFunc("POST /api/update", s.postUpdate)
	mux.HandleFunc("GET /api/update/status", s.updateStatus)
	mux.HandleFunc("GET /api/file", s.file)
	mux.HandleFunc("GET /api/interdiff", s.interdiff)
	mux.HandleFunc("GET /api/commits", s.commits)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { writeErr(w, http.StatusNotFound, "not found") })
	if o.Static != nil {
		if _, err := fs.Stat(o.Static, "index.html"); err != nil {
			mux.HandleFunc("/", uiNotBuilt)
		} else {
			mux.Handle("/", spa(o.Static))
		}
	}
	if s.gate != nil {
		return s.gate.handler(o.Port, mux)
	}
	return guard(o.Port, o.Host, mux)
}

// convKey keys the conversation cache; owner is "" outside hosted mode.
type convKey struct {
	session.Key
	owner string
}

type convEntry struct {
	conv model.Conversation
	at   time.Time
}

type srv struct {
	o     Options
	mu    sync.Mutex
	convs map[convKey]convEntry
	gate  *gate // nil outside hosted mode
	// gen counts invalidations per PR so a conversation fetch that started
	// before a write cannot re-cache its stale result.
	gen    map[session.Key]int
	viewer *viewerCache

	repos    ttlCache[model.RepoList]
	searches ttlCache[model.PRSearchResult]
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encode response: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// target resolves the PR a request is about. local is true when the request
// addresses the single local review.
func (s *srv) target(r *http.Request) (key session.Key, local bool, err error) {
	q := r.URL.Query()
	repo, num := q.Get("repo"), q.Get("number")
	if s.o.Local != nil && repo == "" && num == "" {
		return key, true, nil
	}
	if s.o.Sessions == nil {
		return key, false, errors.New("this server is in local mode: omit repo and number")
	}
	n, convErr := strconv.Atoi(num)
	if convErr != nil {
		return key, false, errors.New("number must be a positive integer")
	}
	key = session.Key{Repo: repo, Number: n}
	return key, false, session.ValidKey(key)
}

func (s *srv) prs(w http.ResponseWriter, r *http.Request) {
	if s.o.Config.Local || s.o.ListPRs == nil {
		writeErr(w, http.StatusBadRequest, "listing PRs is not available in local mode")
		return
	}
	q := r.URL.Query()
	repo := q.Get("repo")
	if repo == "" {
		repo = s.o.Config.DefaultRepo
	}
	if !session.ValidRepo(repo) {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("invalid repo %q: expected owner/repo", repo))
		return
	}
	state := q.Get("state")
	switch state {
	case "":
		state = "open"
	case "open", "merged", "closed", "all":
	default:
		writeErr(w, http.StatusBadRequest, "state must be open, merged, closed or all")
		return
	}
	limit := defaultLimit
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 {
			writeErr(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, maxLimit)
	}
	prs, err := s.o.ListPRs(r.Context(), repo, state, strings.TrimSpace(q.Get("q")), limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "prs": prs})
}

func (s *srv) entry(w http.ResponseWriter, r *http.Request, refresh bool) (session.Entry, bool) {
	key, local, err := s.target(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return session.Entry{}, false
	}
	if local {
		return *s.o.Local, true
	}
	e, err := s.o.Sessions.Review(r.Context(), key, refresh)
	if err != nil {
		if r.Context().Err() != nil {
			return session.Entry{}, false // client went away
		}
		writeFailure(w, err)
		return session.Entry{}, false
	}
	return e, true
}

func (s *srv) review(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh") == "1"
	if e, ok := s.entry(w, r, refresh); ok {
		writeJSON(w, http.StatusOK, e.Review)
	}
}

func (s *srv) conversation(w http.ResponseWriter, r *http.Request) {
	if s.o.Config.Local || s.o.Conversation == nil {
		writeErr(w, http.StatusBadRequest, "the PR conversation is not available in local mode")
		return
	}
	key, _, err := s.target(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ck := convKey{key, auth.Owner(r.Context())}
	ttl := s.o.ConversationTTL
	if ttl <= 0 {
		ttl = conversationTTL
	}
	if r.URL.Query().Get("refresh") != "1" {
		s.mu.Lock()
		e, ok := s.convs[ck]
		s.mu.Unlock()
		if ok && time.Since(e.at) < ttl {
			writeJSON(w, http.StatusOK, s.forViewer(r, e.conv))
			return
		}
	}
	s.mu.Lock()
	gen := s.gen[key]
	s.mu.Unlock()
	conv, err := s.o.Conversation(r.Context(), key.Repo, key.Number)
	if err != nil {
		if r.Context().Err() == nil {
			writeErr(w, http.StatusBadGateway, err.Error())
		}
		return
	}
	s.mu.Lock()
	if s.gen[key] == gen {
		if s.gate != nil { // other users' entries would otherwise pile up
			for k, e := range s.convs {
				if time.Since(e.at) >= ttl {
					delete(s.convs, k)
				}
			}
		}
		s.convs[ck] = convEntry{conv: conv, at: time.Now()}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.forViewer(r, conv))
}

func (s *srv) status(w http.ResponseWriter, r *http.Request) {
	key, local, err := s.target(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if local {
		writeJSON(w, http.StatusOK, session.Status{State: session.StateDone, Log: []string{}})
		return
	}
	writeJSON(w, http.StatusOK, s.o.Sessions.StatusFor(r.Context(), key))
}

func (s *srv) file(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if !validPath(p) {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	side := r.URL.Query().Get("side")
	if side != "base" && side != "head" {
		writeErr(w, http.StatusBadRequest, "side must be base or head")
		return
	}
	key, local, err := s.target(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var e session.Entry
	switch {
	case local:
		e = *s.o.Local
	default:
		var ok bool
		if e, ok = s.o.Sessions.Peek(key); !ok {
			if e, ok = s.entry(w, r, false); !ok {
				return
			}
		}
	}
	sha := e.Review.PR.HeadSha
	if side == "base" {
		sha = e.Review.PR.MergeBaseSha
	}
	content, err := e.Read(r.Context(), sha, p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(content))
}

// validPath rejects absolute paths, traversal and odd characters.
func validPath(p string) bool {
	if p == "" || strings.ContainsAny(p, "\x00\\") || strings.HasPrefix(p, "/") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return path.Clean(p) == p
}

// uiNotBuilt answers every non-API request when the binary was built without
// the frontend (web/dist has no index.html).
func uiNotBuilt(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, "UI not built: run `make build`\n\nThis binary was compiled without the embedded web UI. The JSON API under /api/ still works.\n")
}

// spa serves static files and falls back to index.html for unknown non-API paths.
func spa(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		if st, err := fs.Stat(static, p); err != nil || st.IsDir() {
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}

// Serve listens on addr until ctx is cancelled. It reports the bound address on ready.
func Serve(ctx context.Context, addr string, h http.Handler, ready func(net.Addr)) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	if ready != nil {
		ready(ln.Addr())
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	}
}
