package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDue(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		at   time.Time
		want bool
	}{
		"never":            {time.Time{}, true},
		"just now":         {now.Add(-time.Minute), false},
		"59m":              {now.Add(-time.Hour + time.Minute), false},
		"exactly 1h":       {now.Add(-time.Hour), true},
		"3 days":           {now.Add(-72 * time.Hour), true},
		"slightly future":  {now.Add(10 * time.Minute), false},
		"far future clock": {now.Add(48 * time.Hour), true},
	} {
		if got := Due(c.at, now); got != c.want {
			t.Errorf("%s: Due = %v, want %v", name, got, c.want)
		}
	}
}

func TestEnabled(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == EnvNoCheck {
				return v
			}
			return ""
		}
	}
	cfg := func(body string) string {
		d := t.TempDir()
		if body != "" {
			if err := os.WriteFile(filepath.Join(d, "config.json"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	for name, c := range map[string]struct {
		env  string
		dir  string
		want bool
	}{
		"default":               {"", cfg(""), true},
		"env 1":                 {"1", cfg(""), false},
		"env true":              {"true", cfg(""), false},
		"env 0":                 {"0", cfg(""), true},
		"env false":             {"false", cfg(""), true},
		"config false":          {"", cfg(`{"updateCheck": false}`), false},
		"config true":           {"", cfg(`{"updateCheck": true}`), true},
		"config unrelated":      {"", cfg(`{"defaultRepo": "o/r"}`), true},
		"config malformed":      {"", cfg(`{nope`), true},
		"env beats config true": {"1", cfg(`{"updateCheck": true}`), false},
		"no dir":                {"", "", true},
	} {
		if got := Enabled(env(c.env), c.dir); got != c.want {
			t.Errorf("%s: Enabled = %v, want %v", name, got, c.want)
		}
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newService(src Source, current string) (*Service, *clock, *[]string) {
	ck := &clock{t: time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)}
	var logs []string
	var mu sync.Mutex
	return &Service{
		Source: src, Current: current, CheckEnabled: true, Now: ck.now,
		Logf: func(f string, a ...any) {
			mu.Lock()
			logs = append(logs, strings.TrimSpace(strings.ReplaceAll(f, "%s", "_")))
			mu.Unlock()
		},
	}, ck, &logs
}

func TestCheckIfDueCachesForAnHour(t *testing.T) {
	dir := t.TempDir()
	src := newFakeSource("0.3.0")
	svc, ck, logs := newService(src, "0.2.0")
	svc.Dir = dir

	if svc.Info() != nil {
		t.Error("nothing is known before the first check")
	}
	svc.CheckIfDue(context.Background())
	info := svc.Info()
	if info == nil || !info.Available || info.Latest != "0.3.0" || info.Current != "0.2.0" || info.NotesURL == "" || info.PublishedAt != "2026-05-01T00:00:00Z" {
		t.Fatalf("info %+v", info)
	}
	if len(*logs) != 1 || !strings.Contains((*logs)[0], "update available") {
		t.Errorf("exactly one log line expected: %v", *logs)
	}

	ck.t = ck.t.Add(59 * time.Minute)
	svc.CheckIfDue(context.Background())
	if src.count("latest") != 1 {
		t.Errorf("checked again within the hour: %v", src.calls)
	}

	// a new process (fresh Service) shares the cache through the config dir
	svc2, _, logs2 := newService(src, "0.2.0")
	svc2.Dir, svc2.Now = dir, ck.now
	svc2.CheckIfDue(context.Background())
	if src.count("latest") != 1 || svc2.Info() == nil || !svc2.Info().Available {
		t.Errorf("a restart must reuse the cached result: %v %+v", src.calls, svc2.Info())
	}
	if len(*logs2) != 1 {
		t.Errorf("the cached notice should still be logged: %v", *logs2)
	}

	ck.t = ck.t.Add(2 * time.Minute)
	src.rel.Tag = "v0.4.0"
	svc2.CheckIfDue(context.Background())
	if src.count("latest") != 2 || svc2.Info().Latest != "0.4.0" {
		t.Errorf("after an hour a new check is due: %v", src.calls)
	}
}

func TestCheckFailureCountsAsAttempt(t *testing.T) {
	src := newFakeSource("0.3.0")
	src.latestErr = ErrNoNetwork
	svc, ck, logs := newService(src, "0.2.0")
	svc.Dir = t.TempDir()
	svc.CheckIfDue(context.Background())
	svc.CheckIfDue(context.Background())
	if src.count("latest") != 1 || svc.Info() != nil || len(*logs) != 0 {
		t.Errorf("offline: %v %v %v", src.calls, svc.Info(), *logs)
	}
	ck.t = ck.t.Add(61 * time.Minute)
	src.latestErr = nil
	svc.CheckIfDue(context.Background())
	if svc.Info() == nil {
		t.Error("recovers on the next due check")
	}
}

func TestNoCheckWhenDisabledOrDev(t *testing.T) {
	for name, mut := range map[string]func(*Service){
		"opted out":   func(s *Service) { s.CheckEnabled = false },
		"dev build":   func(s *Service) { s.Current = "dev" },
		"dirty build": func(s *Service) { s.Current = "v0.2.0-5-gabcdef0-dirty" },
		"non-semver":  func(s *Service) { s.Current = "abc1234" },
	} {
		src := newFakeSource("0.3.0")
		svc, _, logs := newService(src, "0.2.0")
		svc.Dir = t.TempDir()
		mut(svc)
		svc.CheckIfDue(context.Background())
		if len(src.calls) != 0 || svc.Info() != nil || len(*logs) != 0 {
			t.Errorf("%s: calls %v info %v logs %v", name, src.calls, svc.Info(), *logs)
		}
	}
}

func TestInfoAvailability(t *testing.T) {
	for _, c := range []struct {
		cur, latest string
		want        bool
	}{{"0.2.0", "0.2.1", true}, {"0.2.1", "0.2.1", false}, {"0.3.0", "0.2.1", false}, {"0.2.0-rc.1", "0.2.0", true}} {
		svc, _, _ := newService(newFakeSource(c.latest), c.cur)
		if _, err := svc.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := svc.Info(); got == nil || got.Available != c.want {
			t.Errorf("%s vs %s: %+v", c.cur, c.latest, got)
		}
	}
}

func waitStatus(t *testing.T, svc *Service, want string) Status {
	t.Helper()
	for i := 0; i < 500; i++ {
		if st := svc.Status(); st.State == want {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("status never became %q (now %+v)", want, svc.Status())
	return Status{}
}

func TestServiceStart(t *testing.T) {
	release := make(chan struct{})
	var opts ApplyOptions
	svc, _, _ := newService(newFakeSource("0.3.0"), "0.2.0")
	svc.Dir = t.TempDir()
	svc.ApplyFunc = func(_ context.Context, o ApplyOptions) (Result, error) {
		opts = o
		o.Progress(StageVerifying)
		<-release
		return Result{From: "0.2.0", To: "0.3.0", Path: "/x/breview"}, nil
	}
	if svc.Status().State != "idle" {
		t.Error("initial status is idle")
	}
	restarted := make(chan string, 1)
	if err := svc.Start(func(exe string) { restarted <- exe }); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, svc, "verifying")
	if err := svc.Start(nil); !errors.Is(err, ErrBusy) {
		t.Errorf("second start while busy: %v", err)
	}
	close(release)
	if got := <-restarted; got != "/x/breview" {
		t.Errorf("restart target %q", got)
	}
	if st := waitStatus(t, svc, "restarting"); st.Version != "0.3.0" {
		t.Errorf("%+v", st)
	}
	if opts.Current != "0.2.0" || opts.Source == nil {
		t.Errorf("apply options %+v", opts)
	}
	if info := svc.Info(); info == nil || info.Latest != "0.3.0" {
		t.Errorf("cache should record the installed version: %+v", info)
	}
}

func TestServiceStartFailureAndWindows(t *testing.T) {
	svc, _, _ := newService(newFakeSource("0.3.0"), "0.2.0")
	svc.ApplyFunc = func(context.Context, ApplyOptions) (Result, error) { return Result{}, errors.New("checksum mismatch") }
	if err := svc.Start(nil); err != nil {
		t.Fatal(err)
	}
	if st := waitStatus(t, svc, "error"); !strings.Contains(st.Error, "checksum mismatch") {
		t.Errorf("%+v", st)
	}
	if err := svc.Start(nil); err != nil { // an error state does not block a retry
		t.Errorf("retry after error: %v", err)
	}

	no := false
	svc2, _, _ := newService(newFakeSource("0.3.0"), "0.2.0")
	svc2.CanRestart = &no
	svc2.ApplyFunc = func(context.Context, ApplyOptions) (Result, error) { return Result{To: "0.3.0"}, nil }
	called := false
	if err := svc2.Start(func(string) { called = true }); err != nil {
		t.Fatal(err)
	}
	st := waitStatus(t, svc2, "idle")
	for i := 0; i < 100 && !st.RestartRequired; i++ {
		time.Sleep(5 * time.Millisecond)
		st = svc2.Status()
	}
	if !st.RestartRequired || !strings.Contains(st.Message, "Restart breview") || called {
		t.Errorf("windows-style outcome: %+v called=%v", st, called)
	}

	dev, _, _ := newService(newFakeSource("0.3.0"), "dev")
	if err := dev.Start(nil); !errors.Is(err, ErrDevBuild) {
		t.Errorf("dev build: %v", err)
	}
}
