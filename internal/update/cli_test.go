package update

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func runCLI(t *testing.T, src Source, exe string, mut func(*CLIOptions)) (string, error) {
	t.Helper()
	var out bytes.Buffer
	o := CLIOptions{ApplyOptions: ApplyOptions{Source: src, Current: "0.2.0", ExecPath: exe, GOOS: "linux", GOARCH: "amd64"}, Out: &out, Now: time.Now}
	if mut != nil {
		mut(&o)
	}
	err := RunCLI(context.Background(), o)
	return out.String(), err
}

func TestCLICheck(t *testing.T) {
	exe := install(t, "0.2.0")
	src := goodSource(t, "0.3.0")
	out, err := runCLI(t, src, exe, func(o *CLIOptions) { o.CheckOnly = true; o.CacheDir = t.TempDir() })
	if err != nil || !strings.Contains(out, "0.2.0 -> 0.3.0") || !strings.Contains(out, "Notes line one") || !strings.Contains(out, "2026-05-01") || !strings.Contains(out, "breview update") {
		t.Errorf("%v\n%s", err, out)
	}
	if got := runExe(t, exe); !strings.Contains(got, "0.2.0") || src.count("download") != 0 {
		t.Error("--check must not install or download")
	}
}

func TestCLIUpToDateAndDev(t *testing.T) {
	exe := install(t, "0.3.0")
	out, err := runCLI(t, goodSource(t, "0.3.0"), exe, func(o *CLIOptions) { o.Current = "0.3.0" })
	if err != nil || !strings.Contains(out, "up to date") {
		t.Errorf("%v %s", err, out)
	}
	out, err = runCLI(t, goodSource(t, "0.3.0"), exe, func(o *CLIOptions) { o.Current = "0.4.0" })
	if err != nil || !strings.Contains(out, "up to date") {
		t.Errorf("newer than latest: %v %s", err, out)
	}
	src := goodSource(t, "0.3.0")
	out, err = runCLI(t, src, exe, func(o *CLIOptions) { o.Current = "dev" })
	if err != nil || !strings.Contains(out, "development build") || len(src.calls) != 0 {
		t.Errorf("dev: %v %s %v", err, out, src.calls)
	}
}

func TestCLIConfirmation(t *testing.T) {
	exe := install(t, "0.2.0")
	// not a terminal and no --yes
	if _, err := runCLI(t, goodSource(t, "0.3.0"), exe, nil); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("want a --yes hint, got %v", err)
	}
	// terminal, answer no
	out, err := runCLI(t, goodSource(t, "0.3.0"), exe, func(o *CLIOptions) { o.TTY = true; o.In = strings.NewReader("n\n") })
	if err != nil || !strings.Contains(out, "Update now?") || !strings.Contains(out, "Cancelled") || !strings.Contains(runExe(t, exe), "0.2.0") {
		t.Errorf("%v %s", err, out)
	}
	// terminal, answer yes
	cache := t.TempDir()
	out, err = runCLI(t, goodSource(t, "0.3.0"), exe, func(o *CLIOptions) { o.TTY = true; o.In = strings.NewReader("y\n"); o.CacheDir = cache })
	if err != nil || !strings.Contains(out, "Updated breview 0.2.0 -> 0.3.0") || !strings.Contains(runExe(t, exe), "0.3.0") {
		t.Errorf("%v %s", err, out)
	}
	if c := loadCache(cache); c.Latest != "0.3.0" {
		t.Errorf("the update should be recorded for a running server: %+v", c)
	}
}

func TestCLIYesAndPin(t *testing.T) {
	exe := install(t, "0.4.0")
	src := goodSource(t, "0.3.0")
	out, err := runCLI(t, src, exe, func(o *CLIOptions) { o.Current = "0.4.0"; o.Yes = true; o.Pin = "v0.3.0" })
	if err != nil || !strings.Contains(out, "downgrade") || !strings.Contains(runExe(t, exe), "0.3.0") {
		t.Errorf("%v\n%s", err, out)
	}
	// the release that was shown is the one installed: no second "latest" lookup
	if src.count("latest") != 0 || src.count("get") != 1 {
		t.Errorf("calls %v", src.calls)
	}
	if _, err := runCLI(t, src, exe, func(o *CLIOptions) { o.Pin = "latest" }); err == nil {
		t.Error("a non-version pin must be refused")
	}
	if out, err := runCLI(t, src, exe, func(o *CLIOptions) { o.Pin = "v0.3.0"; o.Current = "0.3.0" }); err != nil || !strings.Contains(out, "already installed") {
		t.Errorf("%v %s", err, out)
	}
}

func TestCLIErrorsExplained(t *testing.T) {
	exe := install(t, "0.2.0")
	src := newFakeSource("0.3.0")
	src.latestErr = ErrNotAuthenticated
	if _, err := runCLI(t, src, exe, nil); err == nil || !strings.Contains(err.Error(), "gh auth login") {
		t.Errorf("auth: %v", err)
	}
	src.latestErr = ErrNoNetwork
	if _, err := runCLI(t, src, exe, nil); err == nil || !strings.Contains(err.Error(), "internet connection") {
		t.Errorf("network: %v", err)
	}
	src.latestErr = nil
	src.getErr = ErrNotFound
	if _, err := runCLI(t, src, exe, func(o *CLIOptions) { o.Pin = "v9.9.9" }); !errors.Is(err, ErrNotFound) {
		t.Errorf("pinned missing release: %v", err)
	}
}
