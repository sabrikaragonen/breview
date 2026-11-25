package update

import (
	"archive/tar"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func apply(t *testing.T, exe string, src Source, mut func(*ApplyOptions)) (Result, error) {
	t.Helper()
	o := ApplyOptions{Source: src, Current: "0.2.0", ExecPath: exe, GOOS: "linux", GOARCH: "amd64"}
	if mut != nil {
		mut(&o)
	}
	return Apply(context.Background(), o)
}

func TestApplySuccess(t *testing.T) {
	exe := install(t, "0.2.0")
	var stages []Stage
	res, err := apply(t, exe, goodSource(t, "0.3.0"), func(o *ApplyOptions) { o.Progress = func(s Stage) { stages = append(stages, s) } })
	if err != nil {
		t.Fatal(err)
	}
	if res.From != "0.2.0" || res.To != "0.3.0" {
		t.Errorf("result %+v", res)
	}
	if got := runExe(t, exe); !strings.Contains(got, "breview 0.3.0") {
		t.Errorf("executable reports %q", got)
	}
	if got := runExe(t, exe+".old"); !strings.Contains(got, "breview 0.2.0") {
		t.Errorf(".old reports %q", got)
	}
	if got := listDir(t, filepath.Dir(exe)); len(got) != 2 {
		t.Errorf("leftover files in the install dir: %v", got)
	}
	if st, _ := os.Stat(exe); st.Mode().Perm()&0o111 == 0 {
		t.Error("new binary is not executable")
	}
	if len(stages) != 3 || stages[0] != StageDownloading || stages[1] != StageVerifying || stages[2] != StageInstalling {
		t.Errorf("stages %v", stages)
	}
	CleanupOld(exe)
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Error("CleanupOld left .old behind")
	}
}

func TestApplyThroughSymlink(t *testing.T) {
	exe := install(t, "0.2.0")
	link := filepath.Join(t.TempDir(), "breview-link")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(t, link, goodSource(t, "0.3.0"), nil); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink must be left alone")
	}
	if got := runExe(t, exe); !strings.Contains(got, "0.3.0") {
		t.Errorf("target not replaced: %q", got)
	}
}

func TestApplyPinnedTag(t *testing.T) {
	exe := install(t, "0.4.0")
	src := goodSource(t, "0.3.0")
	if _, err := apply(t, exe, src, func(o *ApplyOptions) { o.Tag = "v0.3.0"; o.Current = "0.4.0" }); err != nil {
		t.Fatal(err)
	}
	if src.count("get v0.3.0") != 1 || src.count("latest") != 0 {
		t.Errorf("calls %v", src.calls)
	}
	if _, err := apply(t, exe, src, func(o *ApplyOptions) { o.Tag = "../../etc"; o.Current = "0.3.0" }); err == nil {
		t.Error("a non-version tag must be refused")
	}
}

func TestApplyRefusals(t *testing.T) {
	tests := map[string]struct {
		mut     func(*fakeSource, *testing.T)
		opts    func(*ApplyOptions)
		wantErr string
		is      error
	}{
		"dev build":            {opts: func(o *ApplyOptions) { o.Current = "dev" }, is: ErrDevBuild},
		"dirty build":          {opts: func(o *ApplyOptions) { o.Current = "v0.2.0-4-gabc1234-dirty" }, is: ErrDevBuild},
		"unsupported platform": {opts: func(o *ApplyOptions) { o.GOOS = "plan9" }, is: ErrUnsupported},
		"checksum mismatch": {mut: func(f *fakeSource, t *testing.T) {
			f.files[ArchiveName(f.rel.Tag, "linux", "amd64")] = []byte("tampered")
		}, wantErr: "checksum mismatch"},
		"archive not listed": {mut: func(f *fakeSource, t *testing.T) {
			f.files[ChecksumsName] = []byte(strings.Repeat("0", 64) + "  breview_0.3.0_darwin_arm64.tar.gz\n")
		}, wantErr: "not listed"},
		"no checksums asset": {mut: func(f *fakeSource, t *testing.T) {
			f.rel.Assets = f.rel.Assets[:1]
		}, wantErr: "unverifiable"},
		"download error": {mut: func(f *fakeSource, t *testing.T) { f.dlErr = ErrNoNetwork }, is: ErrNoNetwork},
		"binary reports another version": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "breview", body: script("0.9.9")}))
		}, wantErr: "reports version"},
		"binary does not run": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "breview", body: []byte("not an executable")}))
		}, wantErr: "does not run"},
		"traversal": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "../breview", body: script("0.3.0")}))
		}, wantErr: "unsafe archive entry"},
		"absolute path": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "/tmp/breview", body: script("0.3.0")}))
		}, wantErr: "unsafe archive entry"},
		"symlink entry": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "breview", typ: tar.TypeSymlink, link: "/bin/sh"}))
		}, wantErr: "only regular files"},
		"symlink next to the binary": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "breview", body: script("0.3.0")}, entry{name: "evil", typ: tar.TypeSymlink, link: "/etc/passwd"}))
		}, wantErr: "only regular files"},
		"hardlink entry": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "breview", typ: tar.TypeLink, link: "/bin/sh"}))
		}, wantErr: "only regular files"},
		"no binary in archive": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "README.md", body: []byte("x")}))
		}, wantErr: "not found"},
		"binary twice": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "breview", body: script("0.3.0")}, entry{name: "./breview", body: script("0.3.0")}))
		}, wantErr: "twice"},
		"nested binary is not the binary": {mut: func(f *fakeSource, t *testing.T) {
			f.addArchive(t, "linux", "amd64", tarGz(t, entry{name: "sub/breview", body: script("0.3.0")}))
		}, wantErr: "not found"},
		"not a gzip": {mut: func(f *fakeSource, t *testing.T) { f.addArchive(t, "linux", "amd64", []byte("garbage")) }, wantErr: "read"},
	}
	for name, c := range tests {
		t.Run(name, func(t *testing.T) {
			exe := install(t, "0.2.0")
			src := goodSource(t, "0.3.0")
			if c.mut != nil {
				c.mut(src, t)
			}
			_, err := apply(t, exe, src, c.opts)
			switch {
			case err == nil:
				t.Fatal("expected an error")
			case c.is != nil && !errors.Is(err, c.is):
				t.Errorf("error %v, want %v", err, c.is)
			case c.wantErr != "" && !strings.Contains(err.Error(), c.wantErr):
				t.Errorf("error %q, want it to contain %q", err, c.wantErr)
			}
			// a refused update changes nothing
			if got := runExe(t, exe); !strings.Contains(got, "breview 0.2.0") {
				t.Errorf("executable was modified: %q", got)
			}
			if got := listDir(t, filepath.Dir(exe)); len(got) != 1 {
				t.Errorf("leftover files after a refused update: %v", got)
			}
		})
	}
}

func TestApplyZip(t *testing.T) {
	// zip archives are what Windows releases use; extraction is platform independent
	for name, c := range map[string]struct {
		entries []entry
		wantErr string
	}{
		"ok":        {entries: []entry{{name: "README.md", body: []byte("x")}, {name: "breview.exe", body: []byte("MZ")}}},
		"traversal": {entries: []entry{{name: "..\\x"}}, wantErr: "unsafe"},
		"dotdot":    {entries: []entry{{name: "a/../../breview.exe", body: []byte("MZ")}}, wantErr: "unsafe"},
		"symlink":   {entries: []entry{{name: "breview.exe", body: []byte("/bin/sh"), isLink: true}}, wantErr: "only regular files"},
		"missing":   {entries: []entry{{name: "README.md", body: []byte("x")}}, wantErr: "not found"},
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "a.zip")
			if err := os.WriteFile(p, zipOf(t, c.entries...), 0o644); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			err := extractBinary(p, &out, "breview.exe")
			if c.wantErr == "" {
				if err != nil || out.String() != "MZ" {
					t.Errorf("%v %q", err, out.String())
				}
			} else if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestApplyNotWritable(t *testing.T) {
	exe := install(t, "0.2.0")
	dir := filepath.Dir(exe)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if f, err := os.CreateTemp(dir, "probe"); err == nil { // running as root: permissions do not apply
		_ = f.Close()
		t.Skip("directory is writable despite chmod 555 (root?)")
	}
	_, err := apply(t, exe, goodSource(t, "0.3.0"), nil)
	var nw *NotWritableError
	if !errors.As(err, &nw) {
		t.Fatalf("error %v, want NotWritableError", err)
	}
	if !strings.Contains(err.Error(), "install.sh") || !strings.Contains(err.Error(), "BREVIEW_INSTALL_DIR") {
		t.Errorf("message should suggest the install command: %v", err)
	}
}

func TestManagedBy(t *testing.T) {
	for p, want := range map[string]string{
		"/opt/homebrew/Cellar/breview/0.2.0/bin/breview":     "Homebrew",
		"/usr/local/Cellar/breview/0.2.0/bin/breview":        "Homebrew",
		"/nix/store/abc-breview/bin/breview":                 "Nix",
		"/usr/bin/breview":                                   "your system package manager",
		"/Users/me/.local/bin/breview":                       "",
		"/usr/local/bin/breview":                             "",
		"C:/Users/me/scoop/apps/breview/current/breview.exe": "Scoop",
	} {
		got, _, ok := managedBy(p)
		if got != want || ok != (want != "") {
			t.Errorf("managedBy(%q) = %q, %v", p, got, ok)
		}
	}
}

func TestReplaceRenameAway(t *testing.T) {
	exe := install(t, "0.2.0")
	staged := filepath.Join(filepath.Dir(exe), ".new")
	if err := os.WriteFile(staged, script("0.3.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutable(exe, staged, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runExe(t, exe), "0.3.0") || !strings.Contains(runExe(t, exe+".old"), "0.2.0") {
		t.Error("rename-away strategy did not swap the files")
	}
	// the new file missing: the current binary must be restored
	exe2 := install(t, "0.2.0")
	if err := replaceExecutable(exe2, filepath.Join(filepath.Dir(exe2), "missing"), true); err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(runExe(t, exe2), "0.2.0") {
		t.Error("the original binary was not restored")
	}
}

func TestReplaceReplacesStaleOld(t *testing.T) {
	exe := install(t, "0.2.0")
	if err := os.WriteFile(exe+".old", []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(t, exe, goodSource(t, "0.3.0"), nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runExe(t, exe+".old"), "0.2.0") {
		t.Error("stale .old not replaced by the previous binary")
	}
}
