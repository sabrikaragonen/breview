package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/update"
)

// TestAutoUpdateAtStartupEndToEnd launches real binaries (v0.8.0 and v0.9.0,
// ldflags-injected) against a fake GitHub API. The launch uses bad local-mode
// arguments so the server never starts: what is under test is the update that
// happens first, the single re-exec, and every way of switching it off.
func TestAutoUpdateAtStartupEndToEnd(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds two binaries")
	}
	work := t.TempDir()
	oldBin, newBin := buildVersion(t, work, "0.8.0"), buildVersion(t, work, "0.9.0")
	archiveName := update.ArchiveName("0.9.0", runtime.GOOS, runtime.GOARCH)
	archive := releaseArchive(t, newBin)
	sum := sha256.Sum256(archive)
	files := map[string][]byte{archiveName: archive, update.ChecksumsName: []byte(hex.EncodeToString(sum[:]) + "  " + archiveName + "\n")}

	var hits atomic.Int32
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+update.Repo+"/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		var assets []string
		for n := range files {
			assets = append(assets, fmt.Sprintf(`{"name":%q,"size":1,"browser_download_url":"%s/dl/%s"}`, n, srv.URL, n))
		}
		fmt.Fprintf(w, `{"tag_name":"v0.9.0","body":"notes","html_url":"%s/r","published_at":"2026-06-01T00:00:00Z","assets":[%s]}`, srv.URL, strings.Join(assets, ","))
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		if data, ok := files[filepath.Base(r.URL.Path)]; ok {
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	oldData, _ := os.ReadFile(oldBin)
	newData, _ := os.ReadFile(newBin)
	// fresh installs a launch can modify
	newInstall := func(data []byte) string {
		exe := filepath.Join(t.TempDir(), "breview")
		if err := os.WriteFile(exe, data, 0o755); err != nil {
			t.Fatal(err)
		}
		return exe
	}
	version := func(exe string) string {
		out, err := exec.Command(exe, "--version").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(out))[1]
	}
	// launch runs the binary with a clean environment; it fails on purpose (bad local-mode args).
	launch := func(exe, configDir string, env []string, args ...string) string {
		cmd := exec.Command(exe, append(args, "--repo", filepath.Join(t.TempDir(), "missing"), "--base", "a", "--head", "b")...)
		cmd.Env = append(os.Environ(), append([]string{update.EnvAPI + "=" + srv.URL, "BREVIEW_CONFIG_DIR=" + configDir, "BREVIEW_CACHE_DIR=" + t.TempDir(), update.EnvNoCheck + "=", update.EnvNoAuto + "=", update.EnvUpdatedFrom + "="}, env...)...)
		type result struct{ out []byte }
		done := make(chan result, 1)
		go func() { out, _ := cmd.CombinedOutput(); done <- result{out} }()
		select {
		case r := <-done:
			return string(r.out)
		case <-time.After(90 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatal("launch timed out")
			return ""
		}
	}

	t.Run("updates once and re-execs the new binary", func(t *testing.T) {
		hits.Store(0)
		exe := newInstall(oldData)
		out := launch(exe, t.TempDir(), nil)
		if n := strings.Count(out, "0.8.0 → 0.9.0: downloading…"); n != 1 {
			t.Errorf("download line count %d:\n%s", n, out)
		}
		if n := strings.Count(out, "updated to 0.9.0, restarting"); n != 1 {
			t.Errorf("restart line count %d:\n%s", n, out)
		}
		if version(exe) != "0.9.0" {
			t.Errorf("binary is %s", version(exe))
		}
		if prev, err := exec.Command(exe+".old", "--version").Output(); err != nil || !strings.Contains(string(prev), "0.8.0") {
			t.Errorf("previous binary not kept: %v", err)
		}
		if hits.Load() != 1 {
			t.Errorf("the source was asked %d times; the re-exec'd process must not look again", hits.Load())
		}
	})

	t.Run("at most one check per hour across launches", func(t *testing.T) {
		hits.Store(0)
		exe, cfg := newInstall(newData), t.TempDir() // already current
		launch(exe, cfg, nil)
		launch(exe, cfg, nil)
		launch(exe, cfg, nil)
		if hits.Load() != 1 {
			t.Errorf("three launches hit the source %d times", hits.Load())
		}
	})

	for name, c := range map[string]struct {
		env  []string
		args []string
		cfg  string
	}{
		"--no-update":         {args: []string{"--no-update"}},
		"BREVIEW_NO_AUTO":     {env: []string{update.EnvNoAuto + "=1"}},
		"BREVIEW_NO_CHECK":    {env: []string{update.EnvNoCheck + "=1"}},
		"autoUpdate false":    {cfg: `{"autoUpdate": false}`},
		"updateCheck false":   {cfg: `{"updateCheck": false}`},
		"loop guard variable": {env: []string{update.EnvUpdatedFrom + "=0.7.0"}},
		"--json":              {args: []string{"--json", "o/r#1"}},
	} {
		t.Run("opt-out "+name, func(t *testing.T) {
			hits.Store(0)
			exe, cfg := newInstall(oldData), t.TempDir()
			if c.cfg != "" {
				if err := os.MkdirAll(filepath.Join(cfg, "breview"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(cfg, "breview", "config.json"), []byte(c.cfg), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out := launch(exe, cfg, c.env, c.args...)
			if version(exe) != "0.8.0" || strings.Contains(out, "downloading") {
				t.Errorf("must not update; version %s\n%s", version(exe), out)
			}
			if name != "--no-update" && name != "BREVIEW_NO_AUTO" && name != "autoUpdate false" && name != "loop guard variable" && hits.Load() != 0 {
				t.Errorf("%d requests despite the opt-out", hits.Load())
			}
		})
	}

	t.Run("--version and update never auto-update", func(t *testing.T) {
		hits.Store(0)
		exe := newInstall(oldData)
		if out, _ := exec.Command(exe, "--version").Output(); !strings.Contains(string(out), "0.8.0") {
			t.Error(string(out))
		}
		if hits.Load() != 0 {
			t.Errorf("--version made %d requests", hits.Load())
		}
		cmd := exec.Command(exe, "update", "--check")
		cmd.Env = append(os.Environ(), update.EnvAPI+"="+srv.URL, "BREVIEW_CONFIG_DIR="+t.TempDir())
		out, _ := cmd.CombinedOutput()
		if version(exe) != "0.8.0" || !strings.Contains(string(out), "0.8.0 -> 0.9.0") || strings.Contains(string(out), "downloading") {
			t.Errorf("update --check:\n%s", out)
		}
	})
}
