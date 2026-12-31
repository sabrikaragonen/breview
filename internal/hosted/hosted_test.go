package hosted

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path string, size int, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	for _, p := range []string{path, filepath.Dir(path)} {
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestSweepEvictsOldestButNotBusy(t *testing.T) {
	c := &Cache{Dir: t.TempDir(), MaxBytes: 250}
	busy := filepath.Join(c.Dir, "repos", "o", "busy")
	old := filepath.Join(c.Dir, "repos", "o", "old")
	recent := filepath.Join(c.Dir, "repos", "o", "new")
	write(t, filepath.Join(busy, "f"), 100, 3*time.Hour)
	write(t, filepath.Join(old, "f"), 100, 2*time.Hour)
	write(t, filepath.Join(recent, "f"), 100, time.Hour)
	done := c.Use("O/Busy")
	defer done()
	c.Sweep()
	if !exists(busy) || exists(old) || !exists(recent) {
		t.Errorf("busy %v old %v new %v", exists(busy), exists(old), exists(recent))
	}
}

func TestIdentifyPurgesAReplacedRepository(t *testing.T) {
	c := &Cache{Dir: t.TempDir()}
	clone := filepath.Join(c.Dir, "repos", "o", "r")
	rev := filepath.Join(c.Dir, "reviews", "o", "r", "1-a-b.json")
	if err := c.Identify("o/r", "1"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(clone, "f"), 1, 0)
	write(t, rev, 1, 0)
	if err := c.Identify("o/r", "1"); err != nil || !exists(clone) || !exists(rev) {
		t.Fatal("same repository: keep", err)
	}
	done := c.Use("o/r")
	if err := c.Identify("o/r", "2"); err == nil {
		t.Error("must refuse while the old cache is in use")
	}
	done()
	if err := c.Identify("o/r", "2"); err != nil || exists(clone) || exists(rev) {
		t.Error("another repository: purge", err)
	}
}

func TestSlots(t *testing.T) {
	s := NewSlots(2, 1)
	bg := context.Background()
	short := func() context.Context {
		ctx, cancel := context.WithTimeout(bg, 20*time.Millisecond)
		t.Cleanup(cancel)
		return ctx
	}
	a, err := s.Acquire(bg, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	waited := false
	if _, err := s.Acquire(short(), "a", func() { waited = true }); err == nil || !waited {
		t.Error("one user must not exceed its limit")
	}
	b, err := s.Acquire(bg, "b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Acquire(short(), "c", nil); err == nil {
		t.Error("the global limit holds")
	}
	a()
	b()
	for range 5 { // the queue of one user is bounded
		go func() { _, _ = s.Acquire(short(), "d", nil) }()
	}
	hold, _ := s.Acquire(bg, "d", nil)
	if hold != nil {
		hold()
	}
}
