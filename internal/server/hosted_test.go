package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

const (
	tokenA = "ghp_aaaaaaaaaaaaaaaaaaaa"
	tokenB = "ghp_bbbbbbbbbbbbbbbbbbbb"
)

// fakeGitHub knows two users; only alice can read acme/private.
type fakeGitHub struct {
	computed, authChecks, reads atomic.Int32
	revoked                     atomic.Bool
}

func (f *fakeGitHub) authenticate(ctx context.Context) (string, error) {
	f.authChecks.Add(1)
	switch {
	case auth.Token(ctx) == tokenA && !f.revoked.Load():
		return "alice", nil
	case auth.Token(ctx) == tokenB:
		return "bob", nil
	}
	return "", &github.StatusError{Code: 401, Msg: "bad credentials"}
}

func (f *fakeGitHub) canRead(ctx context.Context, repo string) error {
	f.reads.Add(1)
	if repo == "acme/public" || auth.Login(ctx) == "alice" {
		return nil
	}
	return &github.StatusError{Code: 404, Msg: "repository not found"}
}

func hostedHandler(t *testing.T, f *fakeGitHub, edit func(*Options)) http.Handler {
	t.Helper()
	read := func(context.Context, string, string) (string, error) { return "secret file", nil }
	m := session.NewManager(context.Background(), func(ctx context.Context, k session.Key, _ any, logf func(string, ...any)) (session.Entry, error) {
		f.computed.Add(1)
		logf("computing for %s", auth.Login(ctx))
		return session.Entry{Review: model.Review{PR: model.PR{Repo: k.Repo, Number: k.Number, Title: "secret title", HeadSha: "H"}}, Read: read}, nil
	}, func(context.Context, session.Key) (string, any, error) { return "H", nil, nil })
	m.Isolate(session.Isolation{Owner: auth.Owner, Carry: auth.Carry})
	who := func(ctx context.Context) string { return auth.Login(ctx) }
	o := Options{
		Config:   Config{Version: "1.0", DefaultRepo: "acme/private"},
		Sessions: m,
		Repos: func(ctx context.Context) (model.RepoList, error) {
			return model.RepoList{Viewer: who(ctx), Repos: []model.RepoSummary{{NameWithOwner: who(ctx) + "/own"}}}, nil
		},
		SearchPRs: func(ctx context.Context, _ github.SearchParams, _ model.RepoList) (model.PRSearchResult, error) {
			return model.PRSearchResult{Scope: who(ctx)}, nil
		},
		ListPRs: func(ctx context.Context, _, _, _ string, _ int) ([]model.PRSummary, error) {
			return []model.PRSummary{{Title: who(ctx)}}, nil
		},
		Conversation: func(ctx context.Context, _ string, _ int) (model.Conversation, error) {
			return model.Conversation{Description: model.Description{HTML: "for " + who(ctx), Author: "alice"}}, nil
		},
		Checks: func(ctx context.Context, _ string, _ int) (model.Checks, error) {
			return model.Checks{Overall: "for " + who(ctx)}, nil
		},
		AddComment: func(ctx context.Context, _ string, _ int, _ string) (model.Comment, error) {
			return model.Comment{Author: who(ctx)}, nil
		},
		Update:         &fakeUpdater{},
		ReposCacheFile: "/nonexistent/repos.json",
		Hosted:         &Hosted{Authenticate: f.authenticate, CanRead: f.canRead, Rate: 1000, Burst: 1000},
	}
	if edit != nil {
		edit(&o)
	}
	return New(o)
}

func call(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Breview", "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func code(w *httptest.ResponseRecorder) string {
	var v struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return v.Code
}

func TestHostedAuthCodes(t *testing.T) {
	h := hostedHandler(t, &fakeGitHub{}, nil)
	for _, p := range []string{"/api/repos", "/api/review?repo=acme/public&number=1", "/api/nope", "/api/update/status"} {
		if w := call(h, "GET", p, "", ""); w.Code != 401 || code(w) != "auth_required" || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s without token: %d %s", p, w.Code, w.Body)
		}
	}
	if w := call(h, "POST", "/api/comments", "", "{}"); w.Code != 401 || code(w) != "auth_required" {
		t.Errorf("POST without token: %d %s", w.Code, w.Body)
	}
	for _, tok := range []string{"ghp_wrongwrongwrongwrong", "no spaces allowed here", "x"} {
		w := call(h, "GET", "/api/config", tok, "")
		if w.Code != 401 || code(w) != "auth_invalid" || strings.Contains(w.Body.String(), tok+`"`) {
			t.Errorf("bad token %q: %d %s", tok, w.Code, w.Body)
		}
	}
}

func TestHostedConfig(t *testing.T) {
	h := hostedHandler(t, &fakeGitHub{}, nil)
	w := call(h, "GET", "/api/config", "", "")
	if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != `{"authRequired":true,"hosted":true,"version":"1.0"}` {
		t.Errorf("anonymous config: %d %s", w.Code, got)
	}
	w = call(h, "GET", "/api/config", tokenA, "")
	want := `{"defaultRepo":"","local":false,"version":"1.0","viewer":"alice","hosted":true,"authRequired":true}`
	if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != want {
		t.Errorf("config: %d %s", w.Code, got)
	}
}

func TestHostedDisablesLocalFeatures(t *testing.T) {
	h := hostedHandler(t, &fakeGitHub{}, nil)
	if w := call(h, "GET", "/api/ai/providers", tokenA, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"providers":[]`) {
		t.Errorf("providers: %d %s", w.Code, w.Body)
	}
	if w := call(h, "POST", "/api/ai/summary", tokenA, `{}`); w.Code != 404 {
		t.Errorf("summary: %d", w.Code)
	}
	if w := call(h, "POST", "/api/update", tokenA, `{}`); w.Code != 400 {
		t.Errorf("update: %d %s", w.Code, w.Body)
	}
}

func TestHostedTenantIsolation(t *testing.T) {
	f := &fakeGitHub{}
	h := hostedHandler(t, f, nil)
	pr := "?repo=acme/private&number=7"
	// Alice warms every cache.
	warm := []string{
		"/api/review" + pr, "/api/conversation" + pr, "/api/checks" + pr, "/api/status" + pr,
		"/api/file" + pr + "&path=a.sql&side=head", "/api/repos", "/api/search/prs?scope=all", "/api/prs?repo=acme/private",
	}
	for _, p := range warm {
		if w := call(h, "GET", p, tokenA, ""); w.Code != 200 {
			t.Fatalf("alice %s: %d %s", p, w.Code, w.Body)
		}
	}
	// Bob has no access to the repository: nothing, not even that it exists.
	for _, p := range append(warm[:5:5], "/api/prs?repo=acme/private", "/api/interdiff"+pr+"&path=a.sql&from=abcdef1", "/api/commits"+pr+"&from=abcdef1") {
		w := call(h, "GET", p, tokenB, "")
		if w.Code != 404 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "alice") {
			t.Errorf("bob %s: %d %s", p, w.Code, w.Body)
		}
	}
	for p, body := range map[string]string{
		"/api/comments":        `{"repo":"acme/private","number":7,"body":"x"}`,
		"/api/threads":         `{"repo":"acme/private","number":7,"path":"a","line":1,"side":"RIGHT","body":"x"}`,
		"/api/threads/reply":   `{"repo":"acme/private","number":7,"threadId":"T","body":"x"}`,
		"/api/threads/resolve": `{"repo":"acme/private","number":7,"threadId":"T","resolved":true}`,
		"/api/review/submit":   `{"repo":"acme/private","number":7,"event":"APPROVE"}`,
	} {
		h := hostedHandler(t, f, func(o *Options) {
			o.AddThread = func(context.Context, string, int, model.NewThread) (model.Thread, error) { panic("write") }
			o.ReplyThread = func(context.Context, string, int, string, string) (model.Comment, error) { panic("write") }
			o.ResolveThread = func(context.Context, string, int, string, bool) (model.ThreadResolution, error) { panic("write") }
			o.SubmitReview = func(context.Context, string, int, model.ReviewSubmission) (model.ReviewResult, error) { panic("write") }
			o.AddComment = func(context.Context, string, int, string) (model.Comment, error) { panic("write") }
		})
		if w := call(h, "POST", p, tokenB, body); w.Code != 404 {
			t.Errorf("bob POST %s: %d %s", p, w.Code, w.Body)
		}
	}
	// Caches that depend on who asks are not shared.
	for _, p := range []string{"/api/repos", "/api/search/prs?scope=all"} {
		if w := call(h, "GET", p, tokenB, ""); w.Code != 200 || strings.Contains(w.Body.String(), "alice") || !strings.Contains(w.Body.String(), "bob") {
			t.Errorf("bob %s: %d %s", p, w.Code, w.Body)
		}
	}
	// A repository both can read: the review is shared, per-user data is not.
	pub := "?repo=acme/public&number=1"
	before := f.computed.Load()
	for _, tok := range []string{tokenA, tokenB} {
		if w := call(h, "GET", "/api/review"+pub, tok, ""); w.Code != 200 {
			t.Fatalf("review: %d %s", w.Code, w.Body)
		}
	}
	if n := f.computed.Load() - before; n != 1 {
		t.Errorf("computed %d times, want 1", n)
	}
	if w := call(h, "GET", "/api/status"+pub, tokenB, ""); strings.Contains(w.Body.String(), "alice") {
		t.Errorf("bob sees alice's progress: %s", w.Body)
	}
	for _, p := range []string{"/api/conversation", "/api/checks"} {
		call(h, "GET", p+pub, tokenA, "")
		if w := call(h, "GET", p+pub, tokenB, ""); !strings.Contains(w.Body.String(), "for bob") {
			t.Errorf("%s: %s", p, w.Body)
		}
	}
}

func TestHostedUnauthorisedIsOnly401ForInvalidTokens(t *testing.T) {
	f := &fakeGitHub{}
	h := hostedHandler(t, f, func(o *Options) {
		o.Repos = func(context.Context) (model.RepoList, error) {
			return model.RepoList{}, &github.StatusError{Code: 401, Msg: "requires authentication"}
		}
	})
	if w := call(h, "GET", "/api/repos", tokenA, ""); w.Code != 403 || code(w) != "" || !strings.Contains(w.Body.String(), "SSO") {
		t.Errorf("valid token: %d %s", w.Code, w.Body)
	}
	f.revoked.Store(true) // revoked while the login is still cached
	if w := call(h, "GET", "/api/repos?refresh=1", tokenA, ""); w.Code != 401 || code(w) != "auth_invalid" {
		t.Errorf("revoked token: %d %s", w.Code, w.Body)
	}
}

func TestHostedRateLimit(t *testing.T) {
	h := hostedHandler(t, &fakeGitHub{}, func(o *Options) { o.Hosted.Rate, o.Hosted.Burst = 0.001, 2 })
	var last *httptest.ResponseRecorder
	for range 3 {
		last = call(h, "GET", "/api/config", tokenA, "")
	}
	if last.Code != 429 || code(last) != "rate_limited" {
		t.Errorf("%d %s", last.Code, last.Body)
	}
	if w := call(h, "GET", "/api/config", tokenB, ""); w.Code != 200 {
		t.Errorf("another token is limited too: %d", w.Code)
	}
}

func TestHostedUnknownTokensDoNotLockOutKnownOnes(t *testing.T) {
	f := &fakeGitHub{}
	g := newGate(Hosted{Authenticate: f.authenticate}, "")
	if _, err := g.login(context.Background(), tokenA, auth.Hash(tokenA)); err != nil {
		t.Fatal(err)
	}
	g.fresh = bucket{at: time.Now().Add(time.Hour)} // exhausted
	l := g.logins[auth.Hash(tokenA)]
	l.at = l.at.Add(-2 * authTTL)
	g.logins[auth.Hash(tokenA)] = l
	if name, err := g.login(context.Background(), tokenA, auth.Hash(tokenA)); name != "alice" || err != nil {
		t.Errorf("known token: %q %v", name, err)
	}
	if _, err := g.login(context.Background(), tokenB, auth.Hash(tokenB)); err != errTooMany {
		t.Errorf("unknown token: %v", err)
	}
}

func TestHostedChecksAreCached(t *testing.T) {
	f := &fakeGitHub{}
	h := hostedHandler(t, f, nil)
	var wg sync.WaitGroup
	call(h, "GET", "/api/prs?repo=acme/public", tokenA, "")
	for range 5 {
		wg.Add(1)
		go func() { defer wg.Done(); call(h, "GET", "/api/prs?repo=acme/public", tokenA, "") }()
	}
	wg.Wait()
	if f.authChecks.Load() != 1 || f.reads.Load() != 1 {
		t.Errorf("auth checks %d, access checks %d, want 1 and 1", f.authChecks.Load(), f.reads.Load())
	}
}

func TestHostedHeadersAndOrigins(t *testing.T) {
	public, _ := url.Parse("https://breview.example.com")
	h := hostedHandler(t, &fakeGitHub{}, func(o *Options) {
		o.Hosted.PublicURL, o.Port = public, 8080
		o.Static = fstest.MapFS{"index.html": {Data: []byte("<html>")}}
	})
	do := func(host, origin, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := do("breview.example.com", "https://breview.example.com", "/api/config")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Frame-Options") != "DENY" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("api: %d %v", w.Code, w.Header())
	}
	csp := do("breview.example.com:443", "", "/").Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("csp: %q", csp)
	}
	if w := do("127.0.0.1:8080", "", "/api/config"); w.Code != 200 {
		t.Errorf("loopback health check: %d", w.Code)
	}
	for _, c := range [][2]string{
		{"evil.example", ""},
		{"breview.example.com", "https://evil.example"},
		{"breview.example.com", "http://breview.example.com"},
		{"breview.example.com", "http://localhost:5173"},
	} {
		if w := do(c[0], c[1], "/api/config"); w.Code != 403 {
			t.Errorf("host %q origin %q: %d", c[0], c[1], w.Code)
		}
	}
}

func TestLocalModeHasNoHostedBehaviour(t *testing.T) {
	h := New(Options{Config: Config{Local: true, Version: "1.0"}, Local: &session.Entry{}})
	w := call(h, "GET", "/api/config", "", "")
	if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != `{"defaultRepo":"","local":true,"version":"1.0","viewer":""}` {
		t.Errorf("config: %d %s", w.Code, got)
	}
	for _, k := range []string{"Content-Security-Policy", "Cache-Control", "X-Frame-Options"} {
		if w.Header().Get(k) != "" {
			t.Errorf("%s is set in local mode", k)
		}
	}
	if userKey(context.Background(), "repos") != "repos" {
		t.Error("local cache keys changed")
	}
}
