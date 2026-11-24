package review

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func TestDiskCache(t *testing.T) {
	c := DiskCache{Dir: t.TempDir()}
	rev := model.Review{PR: model.PR{Number: 7, Title: "t"}}
	if _, ok := c.Load("o/r", 7, "h1", "m1"); ok {
		t.Fatal("unexpected hit")
	}
	if err := c.Store("o/r", 7, "h1", "m1", rev); err != nil {
		t.Fatal(err)
	}
	got, ok := c.Load("o/r", 7, "h1", "m1")
	if !ok || got.PR.Title != "t" {
		t.Fatalf("load = %+v %v", got, ok)
	}
	if _, ok := c.Load("o/r", 7, "h1", "other"); ok {
		t.Error("merge base must be part of the key")
	}
	// Another PR whose number shares a prefix, and a newer head of the same PR.
	if err := c.Store("o/r", 70, "h9", "m1", rev); err != nil {
		t.Fatal(err)
	}
	if err := c.Store("o/r", 7, "h2", "m1", rev); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Load("o/r", 7, "h1", "m1"); ok {
		t.Error("older head of the same PR should have been pruned")
	}
	if _, ok := c.Load("o/r", 7, "h2", "m1"); !ok {
		t.Error("new entry missing")
	}
	if _, ok := c.Load("o/r", 70, "h9", "m1"); !ok {
		t.Error("another PR must not be pruned")
	}
	// A different schema version is ignored.
	p := c.path("o/r", 7, "h2", "m1")
	if err := os.WriteFile(p, []byte(`{"schema":0,"review":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Load("o/r", 7, "h2", "m1"); ok {
		t.Error("stale schema accepted")
	}
	if err := os.WriteFile(p, []byte(`garbage`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Load("o/r", 7, "h2", "m1"); ok {
		t.Error("corrupt entry accepted")
	}
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".tmp-*")); len(m) != 0 {
		t.Errorf("temp files left: %v", m)
	}
}
