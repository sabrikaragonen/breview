package session

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

var k1 = Key{Repo: "o/r", Number: 1}

func TestValidRepo(t *testing.T) {
	for s, want := range map[string]bool{
		"o/r": true, "bruin-data/bruin": true, "a.b/c_d": true,
		"": false, "o": false, "o/r/x": false, "../x": false, "o/..": false,
		"o r/x": false, "o/r;rm": false, "-o/r": false, "o/r\n": false, "o/$(x)": false,
	} {
		if ValidRepo(s) != want {
			t.Errorf("ValidRepo(%q) != %v", s, want)
		}
	}
	if _, err := NewManager(context.Background(), nil, nil).Review(context.Background(), Key{Repo: "bad", Number: 1}, false); err == nil {
		t.Error("expected error for bad repo")
	}
	if _, err := NewManager(context.Background(), nil, nil).Review(context.Background(), Key{Repo: "o/r"}, false); err == nil {
		t.Error("expected error for bad number")
	}
}

func fixed(sha string) HeadFunc {
	return func(context.Context, Key) (string, any, error) { return sha, nil, nil }
}

func TestConcurrentShareOneComputation(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	m := NewManager(context.Background(), func(_ context.Context, key Key, _ any, logf func(string, ...any)) (Entry, error) {
		calls.Add(1)
		logf("step %d", 1)
		<-release
		return Entry{Review: model.Review{PR: model.PR{Number: key.Number}}}, nil
	}, fixed("h1"))

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := m.Review(context.Background(), k1, false)
			if err != nil || e.Review.PR.Number != 1 {
				t.Errorf("got %v %v", e.Review.PR.Number, err)
			}
		}()
	}
	waitFor(t, func() bool { s := m.Status(k1); return s.State == StateRunning && s.Message == "step 1" })
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("computations = %d", calls.Load())
	}
	if s := m.Status(k1); s.State != StateDone || len(s.Log) != 1 {
		t.Fatalf("status %+v", s)
	}
	// cached now
	if _, err := m.Review(context.Background(), k1, false); err != nil || calls.Load() != 1 {
		t.Fatalf("cache miss: %v %d", err, calls.Load())
	}
}

func TestDisconnectDoesNotCancel(t *testing.T) {
	release := make(chan struct{})
	var cctx context.Context
	m := NewManager(context.Background(), func(ctx context.Context, _ Key, _ any, _ func(string, ...any)) (Entry, error) {
		cctx = ctx
		<-release
		return Entry{}, ctx.Err()
	}, fixed("h"))
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { _, err := m.Review(ctx, k1, false); errc <- err }()
	waitFor(t, func() bool { return m.Status(k1).State == StateRunning })
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	close(release)
	waitFor(t, func() bool { return m.Status(k1).State == StateDone })
	if cctx.Err() != nil {
		t.Fatal("compute context was cancelled")
	}
}

func TestErrorNotCached(t *testing.T) {
	var calls atomic.Int32
	m := NewManager(context.Background(), func(_ context.Context, _ Key, _ any, logf func(string, ...any)) (Entry, error) {
		logf("trying")
		if calls.Add(1) == 1 {
			return Entry{}, errors.New("boom")
		}
		return Entry{}, nil
	}, fixed("h"))
	if _, err := m.Review(context.Background(), k1, false); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
	if s := m.Status(k1); s.State != StateError || s.Message != "boom" || len(s.Log) != 1 {
		t.Fatalf("status %+v", s)
	}
	if _, err := m.Review(context.Background(), k1, false); err != nil {
		t.Fatal(err)
	}
	if s := m.Status(k1); s.State != StateDone || len(s.Log) != 1 {
		t.Fatalf("status %+v", s)
	}
}

func TestRefreshAndNewHead(t *testing.T) {
	var calls atomic.Int32
	var sha atomic.Value
	sha.Store("a")
	m := NewManager(context.Background(), func(context.Context, Key, any, func(string, ...any)) (Entry, error) {
		calls.Add(1)
		return Entry{}, nil
	}, func(context.Context, Key) (string, any, error) { return sha.Load().(string), nil, nil })
	get := func(refresh bool) {
		t.Helper()
		if _, err := m.Review(context.Background(), k1, refresh); err != nil {
			t.Fatal(err)
		}
	}
	get(false)
	get(false)
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
	get(true)
	if calls.Load() != 2 {
		t.Fatalf("refresh calls = %d", calls.Load())
	}
	sha.Store("b")
	get(false)
	if calls.Load() != 3 {
		t.Fatalf("new head calls = %d", calls.Load())
	}
}

func TestHeadErrorServesStale(t *testing.T) {
	var fail atomic.Bool
	m := NewManager(context.Background(), func(context.Context, Key, any, func(string, ...any)) (Entry, error) {
		return Entry{Review: model.Review{PR: model.PR{Title: "t"}}}, nil
	}, func(context.Context, Key) (string, any, error) {
		if fail.Load() {
			return "", nil, errors.New("offline")
		}
		return "a", "meta", nil
	})
	if _, err := m.Review(context.Background(), k1, false); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if e, err := m.Review(context.Background(), k1, false); err != nil || e.Review.PR.Title != "t" {
		t.Fatalf("stale: %v %v", e, err)
	}
	if _, err := m.Review(context.Background(), Key{Repo: "o/r", Number: 2}, false); err == nil {
		t.Fatal("expected error for uncached PR")
	}
}

func TestKeyedMutexSerialises(t *testing.T) {
	var km KeyedMutex
	var cur, max atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer km.Lock("a")()
			n := cur.Add(1)
			if n > max.Load() {
				max.Store(n)
			}
			time.Sleep(2 * time.Millisecond)
			cur.Add(-1)
		}()
	}
	wg.Wait()
	if max.Load() != 1 {
		t.Fatalf("max concurrency %d", max.Load())
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestMetaAndRefreshReachCompute(t *testing.T) {
	var gotMeta atomic.Value
	var gotRefresh atomic.Bool
	m := NewManager(context.Background(), func(ctx context.Context, _ Key, meta any, _ func(string, ...any)) (Entry, error) {
		gotMeta.Store(meta)
		gotRefresh.Store(Refreshing(ctx))
		return Entry{}, nil
	}, func(context.Context, Key) (string, any, error) { return "h", "info", nil })
	if _, err := m.Review(context.Background(), k1, false); err != nil {
		t.Fatal(err)
	}
	if gotMeta.Load() != "info" || gotRefresh.Load() {
		t.Fatalf("meta=%v refresh=%v", gotMeta.Load(), gotRefresh.Load())
	}
	if _, err := m.Review(context.Background(), k1, true); err != nil {
		t.Fatal(err)
	}
	if !gotRefresh.Load() {
		t.Fatal("refresh flag not passed")
	}
}
