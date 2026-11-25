package main

import (
	"archive/tar"
	"compress/gzip"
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
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/update"
)

// buildVersion compiles this program with an injected version.
func buildVersion(t *testing.T, dir, ver string) string {
	t.Helper()
	out := filepath.Join(dir, "breview-"+ver)
	ldflags := "-X github.com/sabrikaragonen/breview/internal/version.Version=" + ver
	if b, err := exec.Command("go", "build", "-ldflags", ldflags, "-o", out, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	return out
}

// releaseArchive packages a binary exactly like scripts/release.sh: a tar.gz of "./breview" and the README.
func releaseArchive(t *testing.T, bin string) []byte {
	t.Helper()
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		name string
		body []byte
		mode int64
	}{{"./breview", data, 0o755}, {"./README.md", []byte("readme"), 0o644}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return []byte(buf.String())
}

// TestSelfUpdateEndToEnd builds two real binaries with different versions and
// updates the older one through `breview update` against a fake GitHub API.
func TestSelfUpdateEndToEnd(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds two binaries")
	}
	work := t.TempDir()
	oldBin, newBin := buildVersion(t, work, "0.8.0"), buildVersion(t, work, "0.9.0")

	archiveName := update.ArchiveName("0.9.0", runtime.GOOS, runtime.GOARCH)
	archive := releaseArchive(t, newBin)
	sum := sha256.Sum256(archive)
	files := map[string][]byte{archiveName: archive, update.ChecksumsName: []byte(hex.EncodeToString(sum[:]) + "  " + archiveName + "\n")}

	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+update.Repo+"/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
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

	installDir := t.TempDir()
	exe := filepath.Join(installDir, "breview")
	data, _ := os.ReadFile(oldBin)
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), update.EnvAPI+"="+srv.URL, "BREVIEW_CONFIG_DIR="+t.TempDir())
		done := make(chan struct{})
		var out []byte
		var err error
		go func() { out, err = cmd.CombinedOutput(); close(done) }()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatalf("breview %v timed out", args)
		}
		if err != nil {
			t.Fatalf("breview %v: %v\n%s", args, err, out)
		}
		return string(out)
	}

	if out := run("update", "--check"); !strings.Contains(out, "0.8.0 -> 0.9.0") {
		t.Fatalf("--check output:\n%s", out)
	}
	if out := run("--version"); !strings.HasPrefix(out, "breview 0.8.0 ") {
		t.Fatalf("--check must not change the binary: %s", out)
	}
	if out := run("update", "--yes"); !strings.Contains(out, "Updated breview 0.8.0 -> 0.9.0") {
		t.Fatalf("update output:\n%s", out)
	}
	if out := run("--version"); !strings.HasPrefix(out, "breview 0.9.0 ") {
		t.Fatalf("binary was not replaced: %s", out)
	}
	prev, err := exec.Command(exe+".old", "--version").Output()
	if err != nil || !strings.HasPrefix(string(prev), "breview 0.8.0 ") {
		t.Fatalf("previous binary not kept as .old: %v %s", err, prev)
	}
	if out := run("update", "--yes"); !strings.Contains(out, "up to date") {
		t.Fatalf("second update:\n%s", out)
	}
}
