package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// script is a fake breview executable that reports ver.
func script(ver string) []byte {
	return []byte(fmt.Sprintf("#!/bin/sh\necho 'breview %s (commit abc, built now)'\n", ver))
}

type entry struct {
	name   string
	body   []byte
	typ    byte // tar type flag; 0 means regular file
	link   string
	mode   int64
	isLink bool
}

func tarGz(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o755
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: mode, Linkname: e.link}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(0o755)
		if e.isLink {
			h.SetMode(0o777 | os.ModeSymlink)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// release builds an in-memory release for version ver with the given asset files.
type fakeSource struct {
	mu        sync.Mutex
	rel       Release
	files     map[string][]byte
	latestErr error
	getErr    error
	dlErr     error
	calls     []string
}

func newFakeSource(version string) *fakeSource {
	return &fakeSource{rel: Release{Tag: "v" + version, Notes: "Notes line one\n\nsecond line", URL: "https://example.test/rel", PublishedAt: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)}, files: map[string][]byte{}}
}

func (f *fakeSource) addAsset(name string, data []byte) {
	f.files[name] = data
	f.rel.Assets = append(f.rel.Assets, Asset{Name: name, Size: int64(len(data))})
}

// addArchive adds the archive for this platform plus a correct checksums.txt.
func (f *fakeSource) addArchive(t *testing.T, goos, goarch string, archive []byte) {
	t.Helper()
	name := ArchiveName(f.rel.Tag, goos, goarch)
	f.addAsset(name, archive)
	sum := sha256.Sum256(archive)
	f.addAsset(ChecksumsName, []byte(hex.EncodeToString(sum[:])+"  "+name+"\n"))
}

func (f *fakeSource) rec(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeSource) Latest(context.Context) (Release, error) {
	f.rec("latest")
	return f.rel, f.latestErr
}

func (f *fakeSource) Get(_ context.Context, tag string) (Release, error) {
	f.rec("get " + tag)
	if f.getErr != nil {
		return Release{}, f.getErr
	}
	if tag != f.rel.Tag {
		return Release{}, fmt.Errorf("%w: %s", ErrNotFound, tag)
	}
	return f.rel, nil
}

func (f *fakeSource) Download(_ context.Context, _ Release, asset, dir string) (string, error) {
	f.rec("download " + asset)
	if f.dlErr != nil {
		return "", f.dlErr
	}
	data, ok := f.files[asset]
	if !ok {
		return "", ErrNotFound
	}
	p := filepath.Join(dir, asset)
	return p, os.WriteFile(p, data, 0o644)
}

func (f *fakeSource) count(prefix string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return
}

// install creates a fake current executable reporting ver in a fresh dir.
func install(t *testing.T, ver string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake binaries need a POSIX shell")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "breview")
	if err := os.WriteFile(exe, script(ver), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func runExe(t *testing.T, exe string) string {
	t.Helper()
	out, err := exec.Command(exe, "--version").Output()
	if err != nil {
		t.Fatalf("run %s: %v", exe, err)
	}
	return strings.TrimSpace(string(out))
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// goodSource is a fake source with a valid linux/amd64 archive of version ver.
func goodSource(t *testing.T, ver string) *fakeSource {
	t.Helper()
	f := newFakeSource(ver)
	f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "./", typ: tar.TypeDir}, entry{name: "./breview", body: script(ver)}, entry{name: "./README.md", body: []byte("hi"), mode: 0o644}))
	return f
}
