package ai

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

func writeFile(path, s string) error { return os.WriteFile(path, []byte(s), 0o644) }

func newService(t *testing.T, run *fakeRunner, set Settings) (*Service, Cache) {
	t.Helper()
	cache := Cache{Dir: t.TempDir()}
	env := testEnv(run.run)
	env.TempDir = func() (string, error) { return t.TempDir(), nil }
	if set.Timeout == 0 {
		set.Timeout = 5 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return New(ctx, set, cache, env), cache
}

func prReq() Request {
	return Request{Repo: "acme/data", Number: 7, Review: sampleReview(), Scope: model.AIScopePR}
}

func waitState(t *testing.T, s *Service, id, want string) model.AIJob {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := s.Get(id); ok && j.State == want {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	j, _ := s.Get(id)
	t.Fatalf("job %s never reached %s (state %s, err %q)", id, want, j.State, j.Error)
	return j
}

func TestProviders(t *testing.T) {
	s, _ := newService(t, newFakeRunner(), Settings{Provider: Codex})
	p := s.Providers(context.Background())
	if len(p.Providers) != 2 || p.Default != Codex || !p.Providers[0].Available || p.Providers[0].Version != "1.2.3 (fake)" {
		t.Errorf("%+v", p)
	}
	// nothing installed
	env := testEnv(nil)
	env.LookPath = func(string) (string, error) { return "", errors.New("not found") }
	none := New(context.Background(), Settings{}, Cache{}, env).Providers(context.Background())
	if none.Default != "" || none.Providers[0].Available || none.Providers[1].Available {
		t.Errorf("%+v", none)
	}
	// configured command is looked up instead of the default name
	var asked []string
	env.LookPath = func(c string) (string, error) { asked = append(asked, c); return "/x/" + c, nil }
	env.Version = func(context.Context, string) (string, error) { return "v", nil }
	New(context.Background(), Settings{Cmd: map[string]string{Claude: "/opt/my-claude"}}, Cache{}, env).Providers(context.Background())
	if asked[0] != "/opt/my-claude" || asked[1] != "codex" {
		t.Errorf("asked %v", asked)
	}
}

func TestStartRunsAndCaches(t *testing.T) {
	run := newFakeRunner(claudeLines(goodAnswer)...)
	s, cache := newService(t, run, Settings{Model: map[string]string{Claude: "sonnet"}})
	job, err := s.Start(context.Background(), prReq())
	if err != nil {
		t.Fatal(err)
	}
	if job.State != model.AIStateRunning || job.Provider != Claude || job.JobID == "" {
		t.Fatalf("%+v", job)
	}
	done := waitState(t, s, job.JobID, model.AIStateDone)
	r := done.Result
	if r == nil || r.Overview != "Changes the join key." || r.Provider != Claude || r.Model != "sonnet" || r.HeadSha != "abc123" || r.Scope != "pr" || r.Cached {
		t.Fatalf("%+v", r)
	}
	if r.Usage == nil || r.Usage.OutputTokens != 20 || r.GeneratedAt == "" {
		t.Errorf("usage/time: %+v", r)
	}
	inv := run.invocation()
	if inv.Path != "/fake/claude" || !strings.Contains(inv.Stdin, "Fix revenue join") || !pair(inv.Args, "--model", "sonnet") || !pair(inv.Args, "--tools", "") {
		t.Errorf("invocation = %+v", inv)
	}
	if _, ok := cache.Load(jobKey{repo: "acme/data", number: 7, head: "abc123", scope: "pr", provider: "claude"}); !ok {
		t.Error("result not cached on disk")
	}

	// the same request again: in-memory result, no new run
	again, _ := s.Start(context.Background(), prReq())
	if again.JobID != job.JobID || run.calls.Load() != 1 {
		t.Errorf("second start: %+v, runs=%d", again, run.calls.Load())
	}

	// a new service (new process) answers from the disk cache without running
	run2 := newFakeRunner()
	s2, _ := newService(t, run2, Settings{})
	s2.cache = cache
	j2, err := s2.Start(context.Background(), prReq())
	if err != nil || j2.State != model.AIStateDone || j2.Result == nil || !j2.Result.Cached || run2.calls.Load() != 0 {
		t.Fatalf("cache hit: %+v err=%v runs=%d", j2, err, run2.calls.Load())
	}
	// Lookup shows the same without starting anything
	l, err := s2.Lookup(context.Background(), prReq())
	if err != nil || l.State != model.AIStateDone || !l.Result.Cached {
		t.Fatalf("lookup: %+v %v", l, err)
	}

	// refresh reruns
	r2 := prReq()
	r2.Refresh = true
	j3, err := s.Start(context.Background(), r2)
	if err != nil || j3.JobID == job.JobID {
		t.Fatalf("refresh: %+v %v", j3, err)
	}
	waitState(t, s, j3.JobID, model.AIStateDone)
	if run.calls.Load() != 2 {
		t.Errorf("runs = %d", run.calls.Load())
	}

	// another head commit is another job
	r3 := prReq()
	r3.Review.PR.HeadSha = "def456"
	if l, _ := s2.Lookup(context.Background(), r3); l.State != model.AIStateNone {
		t.Errorf("new head must not see the old summary: %+v", l)
	}
	// cache entries of the old head are pruned when a new one is stored
	run3 := newFakeRunner(claudeLines(goodAnswer)...)
	s3, c3 := newService(t, run3, Settings{})
	s3.cache = cache
	j4, _ := s3.Start(context.Background(), r3)
	waitState(t, s3, j4.JobID, model.AIStateDone)
	if _, ok := c3.Load(jobKey{repo: "acme/data", number: 7, head: "abc123", scope: "pr", provider: "claude"}); ok {
		t.Error("old head entry should be pruned")
	}
}

func TestConcurrentRequestsShareOneJob(t *testing.T) {
	run := newFakeRunner(claudeLines(goodAnswer)...)
	run.block = make(chan struct{})
	s, _ := newService(t, run, Settings{})
	a, err := s.Start(context.Background(), prReq())
	if err != nil {
		t.Fatal(err)
	}
	<-run.started
	b, _ := s.Start(context.Background(), prReq())
	if a.JobID != b.JobID {
		t.Fatalf("not shared: %s vs %s", a.JobID, b.JobID)
	}
	// refresh while running joins as well
	r := prReq()
	r.Refresh = true
	if c, _ := s.Start(context.Background(), r); c.JobID != a.JobID {
		t.Fatal("refresh must not start a second process while one runs")
	}
	// a different provider is a different job
	r = prReq()
	r.Provider = Codex
	d, err := s.Start(context.Background(), r)
	if err != nil || d.JobID == a.JobID || d.Provider != Codex {
		t.Fatalf("%+v %v", d, err)
	}
	// while running, polling shows the streamed overview
	got, _ := s.Get(a.JobID)
	if got.State != model.AIStateRunning || got.Partial != "Changes the join key." && !strings.HasPrefix("Changes the join key.", got.Partial) {
		t.Errorf("partial = %q", got.Partial)
	}
	// lookup joins the running job
	if l, _ := s.Lookup(context.Background(), prReq()); l.JobID != a.JobID || l.State != model.AIStateRunning {
		t.Errorf("lookup: %+v", l)
	}
	close(run.block)
	waitState(t, s, a.JobID, model.AIStateDone)
	if n := run.calls.Load(); n != 2 {
		t.Errorf("runs = %d, want 2 (claude once, codex once)", n)
	}
}

func TestCancelKillsTheRun(t *testing.T) {
	run := newFakeRunner()
	run.block = make(chan struct{})
	s, _ := newService(t, run, Settings{})
	job, _ := s.Start(context.Background(), prReq())
	<-run.started
	got, ok := s.Cancel(job.JobID)
	if !ok || got.State != model.AIStateCancelled {
		t.Fatalf("%+v %v", got, ok)
	}
	// the cancelled job leaves the slot free; nothing is cached
	time.Sleep(20 * time.Millisecond)
	if j, _ := s.Get(job.JobID); j.State != model.AIStateCancelled || j.Result != nil {
		t.Errorf("state after the run noticed: %+v", j)
	}
	if l, _ := s.Lookup(context.Background(), prReq()); l.State != model.AIStateNone {
		t.Errorf("lookup after cancel: %+v", l)
	}
	if _, ok := s.Cancel("nope"); ok {
		t.Error("unknown job")
	}
	// a new request starts a new run
	run.block = nil
	run.lines = claudeLines(goodAnswer)
	j2, _ := s.Start(context.Background(), prReq())
	if j2.JobID == job.JobID {
		t.Fatal("expected a fresh job after a cancel")
	}
	waitState(t, s, j2.JobID, model.AIStateDone)
}

func TestTimeout(t *testing.T) {
	run := newFakeRunner()
	run.block = make(chan struct{})
	s, _ := newService(t, run, Settings{Timeout: 40 * time.Millisecond})
	job, _ := s.Start(context.Background(), prReq())
	j := waitState(t, s, job.JobID, model.AIStateError)
	if !strings.Contains(j.Error, "did not finish within") {
		t.Errorf("error = %q", j.Error)
	}
}

func TestFailures(t *testing.T) {
	t.Run("cli error result", func(t *testing.T) {
		run := newFakeRunner(`{"type":"result","subtype":"error","is_error":true,"result":"Not logged in"}`)
		run.err = errors.New("exit status 1")
		s, _ := newService(t, run, Settings{})
		job, _ := s.Start(context.Background(), prReq())
		if j := waitState(t, s, job.JobID, model.AIStateError); !strings.Contains(j.Error, "Not logged in") {
			t.Errorf("%q", j.Error)
		}
	})
	t.Run("no output uses stderr", func(t *testing.T) {
		run := newFakeRunner()
		run.err, run.stderr = errors.New("exit status 2"), "error: unknown option '--safe-mode'"
		s, _ := newService(t, run, Settings{})
		job, _ := s.Start(context.Background(), prReq())
		j := waitState(t, s, job.JobID, model.AIStateError)
		if !strings.Contains(j.Error, "exit status 2") || !strings.Contains(j.Error, "--safe-mode") {
			t.Errorf("%q", j.Error)
		}
		// an error is not cached and a retry runs again
		run.err, run.stderr, run.lines = nil, "", claudeLines(goodAnswer)
		again, _ := s.Start(context.Background(), prReq())
		if again.JobID == job.JobID {
			t.Fatal("a failed job must not be reused")
		}
		waitState(t, s, again.JobID, model.AIStateDone)
	})
	t.Run("unparseable answer is kept as raw", func(t *testing.T) {
		run := newFakeRunner(claudeLines("Sorry, here is a plain text summary.")...)
		s, _ := newService(t, run, Settings{})
		job, _ := s.Start(context.Background(), prReq())
		j := waitState(t, s, job.JobID, model.AIStateDone)
		if j.Result.Raw != "Sorry, here is a plain text summary." || j.Result.Overview != "" {
			t.Errorf("%+v", j.Result)
		}
	})
}

func TestStartValidation(t *testing.T) {
	s, _ := newService(t, newFakeRunner(), Settings{})
	bad := func(mut func(*Request), code int) {
		t.Helper()
		r := prReq()
		mut(&r)
		_, err := s.Start(context.Background(), r)
		var e *Error
		if !errors.As(err, &e) || e.Code != code {
			t.Errorf("err = %v, want code %d", err, code)
		}
	}
	bad(func(r *Request) { r.Scope = "everything" }, 400)
	bad(func(r *Request) { r.Scope, r.NodeID = model.AIScopeNode, "nope" }, 400)
	bad(func(r *Request) { r.NodeID = "n_orders" }, 400)
	bad(func(r *Request) { r.Provider = "gemini" }, 400)

	env := testEnv(nil)
	env.LookPath = func(string) (string, error) { return "", errors.New("missing") }
	none := New(context.Background(), Settings{}, Cache{}, env)
	if _, err := none.Start(context.Background(), prReq()); err == nil || !strings.Contains(err.Error(), "no AI provider") {
		t.Errorf("err = %v", err)
	}
	if l, err := none.Lookup(context.Background(), prReq()); err != nil || l.State != model.AIStateNone {
		t.Errorf("lookup without providers must be a plain 'none': %+v %v", l, err)
	}
	r := prReq()
	r.Provider = Codex
	if _, err := none.Start(context.Background(), r); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("err = %v", err)
	}
}

func TestNodeScope(t *testing.T) {
	run := newFakeRunner(claudeLines(goodAnswer)...)
	s, _ := newService(t, run, Settings{})
	r := prReq()
	r.Scope, r.NodeID = model.AIScopeNode, "n_orders"
	job, err := s.Start(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	j := waitState(t, s, job.JobID, model.AIStateDone)
	if j.Result.Scope != "node" || j.Result.NodeID != "n_orders" || j.NodeID != "n_orders" {
		t.Errorf("%+v", j)
	}
	if !strings.Contains(run.invocation().Stdin, "Downstream assets (direct)") {
		t.Error("node prompt expected")
	}
	// the PR-level job for the same PR is separate
	if l, _ := s.Lookup(context.Background(), prReq()); l.State != model.AIStateNone {
		t.Errorf("%+v", l)
	}
}

func TestTooManyRunning(t *testing.T) {
	run := newFakeRunner()
	run.block = make(chan struct{})
	defer close(run.block)
	s, _ := newService(t, run, Settings{})
	for i := 0; i < maxRunning; i++ {
		r := prReq()
		r.Number = 100 + i
		if _, err := s.Start(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	r := prReq()
	r.Number = 999
	_, err := s.Start(context.Background(), r)
	var e *Error
	if !errors.As(err, &e) || e.Code != 429 {
		t.Errorf("err = %v", err)
	}
}

func TestCacheKeysAreSafe(t *testing.T) {
	c := Cache{Dir: t.TempDir()}
	bad := jobKey{repo: "../../etc", number: 1, head: "a", scope: "pr", provider: "claude"}
	if err := c.Store(bad, model.AISummary{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Load(bad); ok {
		t.Error("an unsafe key must not be stored")
	}
	if _, ok := c.Load(jobKey{repo: "a/b", number: 1, head: "../x", scope: "pr", provider: "claude"}); ok {
		t.Error("unsafe head")
	}
}
