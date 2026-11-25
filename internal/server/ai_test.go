package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/ai"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

const aiAnswer = `{"overview":"Does a thing.","riskLevel":"low","risks":[],"reviewOrder":[{"nodeId":"a1","why":"only one"}],"questions":[]}`

type aiFixture struct {
	h       http.Handler
	runs    atomic.Int32
	release chan struct{}
	killed  atomic.Bool
}

func (f *aiFixture) run(ctx context.Context, _ ai.Invocation, onLine func([]byte)) (string, error) {
	f.runs.Add(1)
	esc := strings.ReplaceAll(aiAnswer, `"`, `\"`)
	onLine([]byte(`{"type":"result","subtype":"success","is_error":false,"result":"` + esc + `"}`))
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			f.killed.Store(true)
			return "", ctx.Err()
		}
	}
	return "", nil
}

func newAIFixture(t *testing.T, local bool) *aiFixture {
	t.Helper()
	f := &aiFixture{}
	var n atomic.Int64
	env := ai.DefaultEnv()
	env.LookPath = func(c string) (string, error) { return "/fake/" + c, nil }
	env.Version = func(context.Context, string) (string, error) { return "9.9", nil }
	env.Run = f.run
	env.NewID = func() string { return fmt.Sprintf("job%03d", n.Add(1)) }
	env.TempDir = func() (string, error) { return t.TempDir(), nil }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	svc := ai.New(ctx, ai.Settings{Timeout: 5 * time.Second}, ai.Cache{Dir: t.TempDir()}, env)

	rev := model.Review{PR: model.PR{Number: 3, Title: "T", HeadSha: "h1", Repo: "/some/local/repo"}, Nodes: []model.Node{{ID: "a1", Name: "a", Status: model.Modified}}, Pipelines: []model.Pipeline{}, Edges: []model.Edge{}, OtherFiles: []model.FileDiff{}}
	o := Options{Port: 7878, AI: svc}
	if local {
		o.Config = Config{Local: true}
		o.Local = &session.Entry{Review: rev}
	} else {
		o.Sessions = session.NewManager(ctx, func(context.Context, session.Key, any, func(string, ...any)) (session.Entry, error) {
			return session.Entry{Review: rev}, nil
		}, nil)
	}
	f.h = New(o)
	return f
}

func decodeJob(t *testing.T, body string) model.AIJob {
	t.Helper()
	var j model.AIJob
	if err := json.Unmarshal([]byte(body), &j); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return j
}

func pollJob(t *testing.T, h http.Handler, id, want string) model.AIJob {
	t.Helper()
	for i := 0; i < 200; i++ {
		rec := do(h, req{method: http.MethodGet, path: "/api/ai/summary?jobId=" + id})
		if j := decodeJob(t, rec.Body.String()); j.State == want {
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s never reached %s", id, want)
	return model.AIJob{}
}

func TestAIProvidersEndpoint(t *testing.T) {
	f := newAIFixture(t, true)
	rec := do(f.h, req{method: http.MethodGet, path: "/api/ai/providers"})
	var p model.AIProviders
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != 200 || p.Default != "claude" || len(p.Providers) != 2 || !p.Providers[1].Available {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// without a service the list is empty, not an error
	h := New(Options{Config: Config{Local: true}, Local: &session.Entry{}})
	rec = do(h, req{method: http.MethodGet, path: "/api/ai/providers"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"providers":[]`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec = do(h, req{path: "/api/ai/summary", body: `{"scope":"pr"}`}); rec.Code != 404 {
		t.Errorf("summary without a service: %d", rec.Code)
	}
}

func TestAISummaryLocalMode(t *testing.T) {
	f := newAIFixture(t, true)
	// nothing yet: a lookup is a cheap "none" and runs nothing
	rec := do(f.h, req{method: http.MethodGet, path: "/api/ai/summary?scope=pr"})
	if j := decodeJob(t, rec.Body.String()); rec.Code != 200 || j.State != "none" || f.runs.Load() != 0 {
		t.Fatalf("lookup: %d %s runs=%d", rec.Code, rec.Body, f.runs.Load())
	}
	rec = do(f.h, req{path: "/api/ai/summary", body: `{"scope":"pr"}`})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	job := decodeJob(t, rec.Body.String())
	done := pollJob(t, f.h, job.JobID, "done")
	if done.Result == nil || done.Result.Overview != "Does a thing." || len(done.Result.ReviewOrder) != 1 || done.Result.Provider != "claude" {
		t.Fatalf("%+v", done.Result)
	}
	// reopening: the lookup returns the finished summary without a run
	rec = do(f.h, req{method: http.MethodGet, path: "/api/ai/summary?scope=pr"})
	if j := decodeJob(t, rec.Body.String()); j.State != "done" || f.runs.Load() != 1 {
		t.Errorf("lookup after: %s runs=%d", rec.Body, f.runs.Load())
	}
	// node scope with an unknown node, a bad provider
	for body, code := range map[string]int{
		`{"scope":"node","nodeId":"zzz"}`:        400,
		`{"scope":"pr","provider":"x"}`:          400,
		`{"scope":"pr","repo":"o/r","number":1}`: 400, // local mode has no PRs
		`{"scope":"pr","extra":1}`:               400,
	} {
		if rec := do(f.h, req{path: "/api/ai/summary", body: body}); rec.Code != code {
			t.Errorf("%s -> %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := do(f.h, req{method: http.MethodGet, path: "/api/ai/summary?jobId=nope"}); rec.Code != 404 {
		t.Errorf("unknown job: %d", rec.Code)
	}
}

func TestAISummaryPRModeAndCancel(t *testing.T) {
	f := newAIFixture(t, false)
	f.release = make(chan struct{})
	if rec := do(f.h, req{path: "/api/ai/summary", body: `{"scope":"pr"}`}); rec.Code != 400 {
		t.Errorf("PR mode needs repo and number: %d %s", rec.Code, rec.Body)
	}
	if rec := do(f.h, req{path: "/api/ai/summary", body: `{"repo":"../x","number":1,"scope":"pr"}`}); rec.Code != 400 {
		t.Errorf("invalid repo: %d", rec.Code)
	}
	body := `{"repo":"o/r","number":3,"scope":"node","nodeId":"a1"}`
	a := decodeJob(t, do(f.h, req{path: "/api/ai/summary", body: body}).Body.String())
	b := decodeJob(t, do(f.h, req{path: "/api/ai/summary", body: body}).Body.String())
	if a.JobID == "" || a.JobID != b.JobID || a.NodeID != "a1" {
		t.Fatalf("not shared: %+v %+v", a, b)
	}
	rec := do(f.h, req{method: http.MethodDelete, path: "/api/ai/summary?jobId=" + a.JobID})
	if j := decodeJob(t, rec.Body.String()); rec.Code != 200 || j.State != "cancelled" {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	for i := 0; i < 100 && !f.killed.Load(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !f.killed.Load() {
		t.Error("the run's context was not cancelled")
	}
	if rec := do(f.h, req{method: http.MethodDelete, path: "/api/ai/summary?jobId=nope"}); rec.Code != 404 {
		t.Errorf("%d", rec.Code)
	}
}

func TestAIGuard(t *testing.T) {
	f := newAIFixture(t, true)
	body := `{"scope":"pr"}`
	for name, r := range map[string]req{
		"missing header":     {path: "/api/ai/summary", body: body, noHeader: true},
		"wrong content-type": {path: "/api/ai/summary", body: body, ctype: "text/plain"},
		"foreign origin":     {path: "/api/ai/summary", body: body, origin: "https://evil.example"},
		"rebinding host":     {path: "/api/ai/summary", body: body, host: "evil.example:7878"},
		"delete no header":   {method: http.MethodDelete, path: "/api/ai/summary?jobId=x", noHeader: true},
		"delete foreign":     {method: http.MethodDelete, path: "/api/ai/summary?jobId=x", origin: "https://evil.example"},
		"get rebinding":      {method: http.MethodGet, path: "/api/ai/providers", host: "evil.example:7878"},
	} {
		if rec := do(f.h, r); rec.Code != 403 && rec.Code != 415 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.runs.Load() != 0 {
		t.Error("a rejected request must never start a process")
	}
	// the dev origin may use DELETE
	rec := do(f.h, req{method: http.MethodOptions, path: "/api/ai/summary", origin: "http://localhost:5173"})
	if !strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "DELETE") {
		t.Errorf("CORS methods: %q", rec.Header().Get("Access-Control-Allow-Methods"))
	}
}
