package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type logSink struct {
	mu    sync.Mutex
	lines []string
}

func (l *logSink) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, strings.TrimSpace(fmt.Sprintf(f, a...)))
}

func (l *logSink) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// linuxApply makes Apply pick the linux/amd64 archive the fake source holds.
func linuxApply(ctx context.Context, o ApplyOptions) (Result, error) {
	o.GOOS, o.GOARCH = "linux", "amd64"
	return Apply(ctx, o)
}

func autoService(t *testing.T, exe string, src Source, current string) (*Service, *logSink, *clock) {
	t.Helper()
	svc, ck, _ := newService(src, current)
	sink := &logSink{}
	svc.Logf = sink.logf
	svc.Dir = t.TempDir()
	svc.ExecPath = exe
	svc.ApplyFunc = linuxApply
	return svc, sink, ck
}

func TestAutoUpdateInstalls(t *testing.T) {
	exe := install(t, "0.3.0")
	src := goodSource(t, "0.3.1")
	svc, sink, ck := autoService(t, exe, src, "0.3.0")

	out, res := svc.AutoUpdate(context.Background())
	if out != AutoUpdated || res.To != "0.3.1" || res.Path == "" {
		t.Fatalf("outcome %v %+v", out, res)
	}
	if !strings.Contains(runExe(t, exe), "breview 0.3.1") || !strings.Contains(runExe(t, exe+".old"), "breview 0.3.0") {
		t.Error("binary not replaced or previous one not kept")
	}
	want := []string{"0.3.0 → 0.3.1: downloading…", "updated to 0.3.1, restarting"}
	if got := sink.all(); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("progress lines %q, want %q", got, want)
	}
	// the caller re-execs once; a second call in the hour is a no-op and never asks the source
	if out, _ := svc.AutoUpdate(context.Background()); out != AutoSkipped || src.count("latest") != 1 {
		t.Errorf("second call: %v, lookups %d", out, src.count("latest"))
	}
	// the cache now says we are current, so the chip stays quiet after the restart
	svc2, _, _ := newService(src, "0.3.1")
	svc2.Dir, svc2.UpdatedFrom, svc2.Now = svc.Dir, "0.3.0", ck.now
	info := svc2.Info()
	if info == nil || info.Available || info.JustUpdatedFrom != "0.3.0" || info.Latest != "0.3.1" {
		t.Errorf("info after restart: %+v", info)
	}
}

func TestAutoUpdateOncePerHour(t *testing.T) {
	exe := install(t, "0.3.0")
	src := goodSource(t, "0.3.0") // nothing newer
	svc, sink, ck := autoService(t, exe, src, "0.3.0")
	for i := 0; i < 3; i++ {
		if out, _ := svc.AutoUpdate(context.Background()); out != AutoSkipped {
			t.Fatal(out)
		}
	}
	if src.count("latest") != 1 || len(sink.all()) != 0 {
		t.Errorf("lookups %d, logs %v", src.count("latest"), sink.all())
	}
	// a new process shares the cache file
	svc2, _, _ := autoService(t, exe, src, "0.3.0")
	svc2.Dir, svc2.Now = svc.Dir, ck.now
	svc2.AutoUpdate(context.Background())
	if src.count("latest") != 1 {
		t.Errorf("a second launch within the hour hit the source: %d", src.count("latest"))
	}
	ck.t = ck.t.Add(59 * time.Minute)
	svc.AutoUpdate(context.Background())
	if src.count("latest") != 1 {
		t.Error("59 minutes is still within the hour")
	}
	ck.t = ck.t.Add(2 * time.Minute)
	svc.AutoUpdate(context.Background())
	if src.count("latest") != 2 {
		t.Errorf("after an hour the source is asked again: %d", src.count("latest"))
	}
}

type slowSource struct {
	*fakeSource
	gate chan struct{}
}

func (s *slowSource) Latest(ctx context.Context) (Release, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return Release{}, ctx.Err()
	}
	return s.fakeSource.Latest(ctx)
}

func TestAutoUpdateCheckTimeoutStartsNormally(t *testing.T) {
	exe := install(t, "0.3.0")
	src := &slowSource{fakeSource: goodSource(t, "0.3.1"), gate: make(chan struct{})}
	svc, sink, _ := autoService(t, exe, src, "0.3.0")
	svc.CheckBudget = 50 * time.Millisecond

	start := time.Now()
	out, _ := svc.AutoUpdate(context.Background())
	if out != AutoTimedOut || time.Since(start) > time.Second {
		t.Fatalf("outcome %v after %v", out, time.Since(start))
	}
	if !strings.Contains(runExe(t, exe), "0.3.0") || src.count("download") != 0 {
		t.Error("nothing may be installed after a timeout")
	}
	// the background check keeps going: no duplicate lookup, and it ends up in the cache
	svc.CheckIfDue(context.Background())
	close(src.gate)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (svc.Info() == nil) {
		time.Sleep(5 * time.Millisecond)
	}
	if info := svc.Info(); info == nil || !info.Available || src.count("latest") != 1 {
		t.Errorf("info %+v, lookups %d", info, src.count("latest"))
	}
	for i := 0; i < 200 && len(sink.all()) == 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if got := sink.all(); len(got) != 1 || !strings.Contains(got[0], "update available") {
		t.Errorf("the late result should produce the notice line: %v", got)
	}
}

func TestAutoUpdateFailuresLeaveBinaryAlone(t *testing.T) {
	t.Run("download failure", func(t *testing.T) {
		exe := install(t, "0.3.0")
		src := goodSource(t, "0.3.1")
		src.dlErr = ErrNoNetwork
		svc, sink, _ := autoService(t, exe, src, "0.3.0")
		out, _ := svc.AutoUpdate(context.Background())
		got := sink.all()
		if out != AutoFailed || len(got) != 2 || !strings.Contains(got[1], "starting 0.3.0") {
			t.Fatalf("%v %q", out, got)
		}
		if !strings.Contains(runExe(t, exe), "0.3.0") || len(listDir(t, filepath.Dir(exe))) != 1 {
			t.Errorf("binary touched: %v", listDir(t, filepath.Dir(exe)))
		}
	})
	t.Run("checksum mismatch", func(t *testing.T) {
		exe := install(t, "0.3.0")
		src := goodSource(t, "0.3.1")
		src.files[ArchiveName("v0.3.1", "linux", "amd64")] = []byte("tampered")
		svc, _, _ := autoService(t, exe, src, "0.3.0")
		if out, _ := svc.AutoUpdate(context.Background()); out != AutoFailed || !strings.Contains(runExe(t, exe), "0.3.0") {
			t.Errorf("%v", out)
		}
	})
	t.Run("install budget exceeded", func(t *testing.T) {
		exe := install(t, "0.3.0")
		svc, sink, _ := autoService(t, exe, goodSource(t, "0.3.1"), "0.3.0")
		svc.ApplyBudget = 50 * time.Millisecond
		svc.ApplyFunc = func(ctx context.Context, _ ApplyOptions) (Result, error) {
			<-ctx.Done()
			return Result{}, ctx.Err()
		}
		if out, _ := svc.AutoUpdate(context.Background()); out != AutoFailed || len(sink.all()) != 2 {
			t.Errorf("%v %v", out, sink.all())
		}
	})
	t.Run("lookup fails quietly", func(t *testing.T) {
		exe := install(t, "0.3.0")
		src := goodSource(t, "0.3.1")
		src.latestErr = ErrNotAuthenticated
		svc, sink, _ := autoService(t, exe, src, "0.3.0")
		if out, _ := svc.AutoUpdate(context.Background()); out != AutoSkipped || len(sink.all()) != 0 {
			t.Errorf("%v %v", out, sink.all())
		}
	})
}

func TestAutoUpdateWrongVersionRolledBack(t *testing.T) {
	exe := install(t, "0.3.0")
	svc, sink, _ := autoService(t, exe, goodSource(t, "0.3.1"), "0.3.0")
	svc.PostVerify = func(context.Context, string) (string, error) { return "9.9.9", nil }
	out, _ := svc.AutoUpdate(context.Background())
	if out != AutoRolledBack {
		t.Fatal(out)
	}
	if !strings.Contains(runExe(t, exe), "breview 0.3.0") {
		t.Error("the previous binary was not restored")
	}
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Error(".old should be consumed by the rollback")
	}
	if got := sink.all(); !strings.Contains(got[len(got)-1], "restoring 0.3.0") {
		t.Errorf("%v", got)
	}
	// and a binary that does not start at all is rolled back too
	exe2 := install(t, "0.3.0")
	svc2, _, _ := autoService(t, exe2, goodSource(t, "0.3.1"), "0.3.0")
	svc2.PostVerify = func(context.Context, string) (string, error) { return "", os.ErrPermission }
	if out, _ := svc2.AutoUpdate(context.Background()); out != AutoRolledBack || !strings.Contains(runExe(t, exe2), "0.3.0") {
		t.Errorf("start failure not rolled back: %v", out)
	}
}

func TestAutoEligible(t *testing.T) {
	exe := install(t, "0.3.0")
	cfg := func(body string) string {
		d := t.TempDir()
		if body != "" {
			_ = os.WriteFile(filepath.Join(d, "config.json"), []byte(body), 0o644)
		}
		return d
	}
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			for i := 0; i+1 < len(kv); i += 2 {
				if kv[i] == k {
					return kv[i+1]
				}
			}
			return ""
		}
	}
	base := AutoGate{Getenv: env(), ConfigDir: cfg(""), Current: "0.3.0", ExecPath: exe}
	if ok, why := AutoEligible(base); !ok {
		t.Fatalf("a release build with a writable install must be eligible: %s", why)
	}
	for name, mut := range map[string]func(*AutoGate){
		"flag":               func(g *AutoGate) { g.NoUpdateFlag = true },
		"loop guard":         func(g *AutoGate) { g.Getenv = env(EnvUpdatedFrom, "0.3.0") },
		"no auto env":        func(g *AutoGate) { g.Getenv = env(EnvNoAuto, "1") },
		"no check env":       func(g *AutoGate) { g.Getenv = env(EnvNoCheck, "1") },
		"autoUpdate false":   func(g *AutoGate) { g.ConfigDir = cfg(`{"autoUpdate": false}`) },
		"updateCheck false":  func(g *AutoGate) { g.ConfigDir = cfg(`{"updateCheck": false}`) },
		"dev build":          func(g *AutoGate) { g.Current = "dev" },
		"dirty build":        func(g *AutoGate) { g.Current = "v0.3.0-2-gabc1234-dirty" },
		"missing executable": func(g *AutoGate) { g.ExecPath = filepath.Join(t.TempDir(), "nope") },
	} {
		g := base
		mut(&g)
		if ok, _ := AutoEligible(g); ok {
			t.Errorf("%s: must not auto-update", name)
		}
	}
	// env "0" / config true do not opt out
	g := base
	g.Getenv, g.ConfigDir = env(EnvNoAuto, "0"), cfg(`{"autoUpdate": true, "updateCheck": true}`)
	if ok, why := AutoEligible(g); !ok {
		t.Errorf("explicit opt-in: %s", why)
	}
	// unwritable install directory
	ro := install(t, "0.3.0")
	_ = os.Chmod(filepath.Dir(ro), 0o555)
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(ro), 0o755) })
	if f, err := os.CreateTemp(filepath.Dir(ro), "p"); err == nil {
		_ = f.Close()
		t.Log("directory writable despite chmod (root?); skipping the unwritable case")
	} else {
		g := base
		g.ExecPath = ro
		if ok, why := AutoEligible(g); ok || !strings.Contains(why, "writable") {
			t.Errorf("unwritable: %v %q", ok, why)
		}
	}
}

func TestPeriodicOnlyRefreshesTheNotice(t *testing.T) {
	exe := install(t, "0.3.0")
	src := goodSource(t, "0.3.1")
	svc, sink, _ := autoService(t, exe, src, "0.3.0")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Periodic(ctx, 10*time.Millisecond); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && src.count("latest") < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if src.count("latest") < 2 || src.count("download") != 0 {
		t.Errorf("calls %v", src.calls)
	}
	if !strings.Contains(runExe(t, exe), "0.3.0") {
		t.Error("a running server must never update itself")
	}
	if info := svc.Info(); info == nil || !info.Available {
		t.Errorf("%+v", info)
	}
	if n := len(sink.all()); n != 1 {
		t.Errorf("the notice is announced once, got %v", sink.all())
	}
}
