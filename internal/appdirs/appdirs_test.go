package appdirs

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func capture() (func(string, ...any), *[]string) {
	var lines []string
	return func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }, &lines
}

func TestEnvOverrides(t *testing.T) {
	c, f := t.TempDir(), t.TempDir()
	t.Setenv(EnvCacheDir, c)
	t.Setenv(EnvConfigDir, f)
	if got, _ := Cache(); got != filepath.Join(c, "breview") {
		t.Errorf("Cache = %q", got)
	}
	if got, _ := Config(); got != filepath.Join(f, "breview") {
		t.Errorf("Config = %q", got)
	}
}

func TestMigrateLegacy(t *testing.T) {
	c, f := t.TempDir(), t.TempDir()
	t.Setenv(EnvCacheDir, c)
	t.Setenv(EnvConfigDir, f)
	for _, d := range []string{c, f} {
		if err := os.MkdirAll(filepath.Join(d, "review-machine", "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "review-machine", "sub", "x"), []byte("hi"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logf, lines := capture()
	MigrateLegacy(logf)
	for _, d := range []string{c, f} {
		if b, err := os.ReadFile(filepath.Join(d, "breview", "sub", "x")); err != nil || string(b) != "hi" {
			t.Errorf("not migrated in %s: %v %q", d, err, b)
		}
		if _, err := os.Stat(filepath.Join(d, "review-machine")); !os.IsNotExist(err) {
			t.Errorf("old dir still there in %s", d)
		}
	}
	if len(*lines) != 2 {
		t.Errorf("want one log line per directory, got %v", *lines)
	}
	// second run is a no-op
	logf2, lines2 := capture()
	MigrateLegacy(logf2)
	if len(*lines2) != 0 {
		t.Errorf("second run logged %v", *lines2)
	}
}

func TestMigrateKeepsExistingNewDir(t *testing.T) {
	c := t.TempDir()
	t.Setenv(EnvCacheDir, c)
	t.Setenv(EnvConfigDir, t.TempDir())
	for _, n := range []string{"review-machine", "breview"} {
		if err := os.MkdirAll(filepath.Join(c, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	logf, lines := capture()
	MigrateLegacy(logf)
	if _, err := os.Stat(filepath.Join(c, "review-machine")); err != nil {
		t.Error("old dir must be left alone when the new one exists")
	}
	if len(*lines) != 0 {
		t.Errorf("unexpected log %v", *lines)
	}
}

func TestMigrateNothingToDo(t *testing.T) {
	t.Setenv(EnvCacheDir, t.TempDir())
	t.Setenv(EnvConfigDir, t.TempDir())
	logf, lines := capture()
	MigrateLegacy(logf)
	MigrateLegacy(nil)
	if len(*lines) != 0 {
		t.Errorf("unexpected log %v", *lines)
	}
}

func TestMigrateFailureDoesNotPanic(t *testing.T) {
	c := t.TempDir()
	t.Setenv(EnvCacheDir, c)
	t.Setenv(EnvConfigDir, t.TempDir())
	// old is a directory, new is a dangling symlink: Stat(new) says not-exist
	// but rename onto a symlink name fails or succeeds; either way must not panic.
	if err := os.MkdirAll(filepath.Join(c, "review-machine"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(c, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(c, 0o755) }()
	logf, lines := capture()
	MigrateLegacy(logf)
	if os.Getuid() != 0 && len(*lines) != 1 {
		t.Errorf("want one failure line, got %v", *lines)
	}
}
