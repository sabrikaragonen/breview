package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

func TestValidPath(t *testing.T) {
	for p, want := range map[string]bool{
		"a/b.sql": true, "": false, "/etc/passwd": false, "../x": false,
		"a/../../x": false, "a//b": false, "a\\b": false, "./a": false,
	} {
		if validPath(p) != want {
			t.Errorf("validPath(%q) != %v", p, want)
		}
	}
}

func get(h http.Handler, url, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Host = "127.0.0.1:7878"
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLocalHandler(t *testing.T) {
	static := fstest.MapFS{"index.html": {Data: []byte("INDEX")}, "app.js": {Data: []byte("JS")}}
	read := func(_ context.Context, sha, p string) (string, error) { return sha + ":" + p, nil }
	h := New(Options{
		Config: Config{Local: true},
		Local:  &session.Entry{Review: model.Review{PR: model.PR{MergeBaseSha: "B", HeadSha: "H"}}, Read: read},
		Static: static,
	})
	if rec := get(h, "/api/review", "http://localhost:5173"); rec.Code != 200 ||
		rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Errorf("review: %d %v", rec.Code, rec.Header())
	}
	if rec := get(h, "/api/config", ""); !strings.Contains(rec.Body.String(), `"local":true`) {
		t.Errorf("config: %s", rec.Body)
	}
	if rec := get(h, "/api/status", ""); !strings.Contains(rec.Body.String(), `"done"`) {
		t.Errorf("status: %s", rec.Body)
	}
	if rec := get(h, "/api/prs", ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("prs: %d %s", rec.Code, rec.Body)
	}
	if rec := get(h, "/api/file?path=a/b.sql&side=base", ""); rec.Body.String() != "B:a/b.sql" {
		t.Errorf("file base: %q", rec.Body.String())
	}
	if rec := get(h, "/api/file?path=a/b.sql&side=head", ""); rec.Body.String() != "H:a/b.sql" {
		t.Errorf("file head: %q", rec.Body.String())
	}
	if rec := get(h, "/api/file?path=../x&side=head", ""); rec.Code != 400 {
		t.Errorf("traversal code = %d", rec.Code)
	}
	if rec := get(h, "/app.js", ""); rec.Body.String() != "JS" {
		t.Errorf("static: %q", rec.Body.String())
	}
	if rec := get(h, "/some/spa/route", ""); !strings.Contains(rec.Body.String(), "INDEX") {
		t.Errorf("spa fallback: %q", rec.Body.String())
	}
	if rec := get(h, "/api/nope", ""); rec.Code != 404 {
		t.Errorf("api 404 = %d", rec.Code)
	}
}

func TestPRModeHandler(t *testing.T) {
	read := func(_ context.Context, sha, p string) (string, error) { return sha + ":" + p, nil }
	m := session.NewManager(context.Background(), func(_ context.Context, k session.Key, _ any, logf func(string, ...any)) (session.Entry, error) {
		logf("working")
		return session.Entry{Review: model.Review{PR: model.PR{Number: k.Number, Repo: k.Repo, HeadSha: "H", MergeBaseSha: "B"}}, Read: read}, nil
	}, nil)
	var gotState, gotQ string
	var gotLimit int
	h := New(Options{
		Config:   Config{DefaultRepo: "o/r"},
		Sessions: m,
		ListPRs: func(_ context.Context, repo, state, q string, limit int) ([]model.PRSummary, error) {
			gotState, gotQ, gotLimit = state, q, limit
			return []model.PRSummary{{Number: 1, Labels: []string{}}}, nil
		},
	})
	if rec := get(h, "/api/prs", ""); rec.Code != 200 || gotState != "open" || gotLimit != 50 || !strings.Contains(rec.Body.String(), `"repo":"o/r"`) {
		t.Errorf("prs: %d %s %q %d", rec.Code, rec.Body, gotState, gotLimit)
	}
	if rec := get(h, "/api/prs?repo=a/b&state=merged&q=x+y&limit=9999", ""); rec.Code != 200 || gotState != "merged" || gotQ != "x y" || gotLimit != 200 {
		t.Errorf("prs params: %d %q %q %d", rec.Code, gotState, gotQ, gotLimit)
	}
	for _, u := range []string{"/api/prs?repo=bad", "/api/prs?repo=a/b&state=x", "/api/prs?repo=a/b&limit=0", "/api/review", "/api/review?repo=a/b&number=x", "/api/review?repo=../x&number=1", "/api/status?repo=a/b"} {
		if rec := get(h, u, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", u, rec.Code, rec.Body)
		}
	}
	if rec := get(h, "/api/status?repo=a/b&number=5", ""); !strings.Contains(rec.Body.String(), `"idle"`) {
		t.Errorf("idle status: %s", rec.Body)
	}
	if rec := get(h, "/api/review?repo=a/b&number=5", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"number":5`) {
		t.Errorf("review: %d %s", rec.Code, rec.Body)
	}
	if rec := get(h, "/api/status?repo=a/b&number=5", ""); !strings.Contains(rec.Body.String(), `"done"`) || !strings.Contains(rec.Body.String(), "working") {
		t.Errorf("done status: %s", rec.Body)
	}
	if rec := get(h, "/api/file?repo=a/b&number=5&path=x.sql&side=head", ""); rec.Body.String() != "H:x.sql" {
		t.Errorf("file: %q", rec.Body)
	}
}

func TestConversationHandler(t *testing.T) {
	calls := 0
	h := New(Options{
		Config:   Config{DefaultRepo: "o/r"},
		Sessions: session.NewManager(context.Background(), nil, nil),
		Conversation: func(_ context.Context, repo string, n int) (model.Conversation, error) {
			calls++
			if n == 404 {
				return model.Conversation{}, errors.New("pull request not found")
			}
			return model.Conversation{
				Description: model.Description{HTML: repo},
				Comments:    []model.Comment{},
				Threads:     []model.Thread{},
			}, nil
		},
	})
	rec := get(h, "/api/conversation?repo=a/b&number=5", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"html":"a/b"`) || !strings.Contains(rec.Body.String(), `"comments":[]`) ||
		!strings.Contains(rec.Body.String(), `"threads":[]`) || !strings.Contains(rec.Body.String(), `"truncated":false`) {
		t.Errorf("conversation: %d %s", rec.Code, rec.Body)
	}
	get(h, "/api/conversation?repo=a/b&number=5", "")
	if calls != 1 {
		t.Errorf("cache miss: calls = %d", calls)
	}
	get(h, "/api/conversation?repo=a/b&number=6", "")
	get(h, "/api/conversation?repo=a/b&number=5&refresh=1", "")
	if calls != 3 {
		t.Errorf("calls = %d, want 3 (other PR + refresh)", calls)
	}
	if rec := get(h, "/api/conversation?repo=a/b&number=404", ""); rec.Code != 502 || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("fetch error: %d %s", rec.Code, rec.Body)
	}
	for _, u := range []string{"/api/conversation", "/api/conversation?repo=../x&number=1", "/api/conversation?repo=a/b&number=x", "/api/conversation?repo=a/b"} {
		if rec := get(h, u, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", u, rec.Code, rec.Body)
		}
	}
	local := New(Options{Config: Config{Local: true}, Local: &session.Entry{}})
	if rec := get(local, "/api/conversation", ""); rec.Code != 400 {
		t.Errorf("local mode: %d", rec.Code)
	}
}

func TestConfigExposesVersion(t *testing.T) {
	h := New(Options{Config: Config{Version: "1.2.3", Local: true}, Local: &session.Entry{}})
	if rec := get(h, "/api/config", ""); !strings.Contains(rec.Body.String(), `"version":"1.2.3"`) {
		t.Errorf("config = %s", rec.Body.String())
	}
}

func TestUINotBuilt(t *testing.T) {
	// web/dist holds only .gitkeep when built without the frontend.
	h := New(Options{Local: &session.Entry{}, Static: fstest.MapFS{".gitkeep": {}}})
	rec := get(h, "/", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "UI not built: run `make build`") {
		t.Errorf("/ = %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(h, "/some/route", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("/some/route = %d", rec.Code)
	}
	if rec := get(h, "/api/nope", ""); rec.Code != http.StatusNotFound {
		t.Errorf("/api/nope = %d", rec.Code)
	}
}
