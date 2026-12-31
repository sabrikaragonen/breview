package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/auth"
)

// A hosted clone and its worktrees hold no credential and no symlinks.
func TestHostedCloneWritesNoTokenAndNoSymlinks(t *testing.T) {
	src := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", src, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	if err := os.Symlink("/etc/hosts", filepath.Join(src, "link.sql")); err != nil {
		t.Skip("no symlinks:", err)
	}
	git("add", ".")
	git("commit", "-q", "-m", "link")

	const token = "ghp_caller000000000000"
	defer auth.EnableHosted(auth.Hosted{Home: t.TempDir(), GitProtocols: "https:file"})()
	ctx := auth.WithCaller(context.Background(), token, "alice")
	dir := filepath.Join(t.TempDir(), "clone")
	if err := Clone(ctx, src, dir); err != nil {
		t.Fatal(err)
	}
	repo := Repo{Dir: dir}
	wt := filepath.Join(t.TempDir(), "wt")
	sha, err := repo.Rev(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.AddWorktree(ctx, wt, sha, nil); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, wt} {
		st, err := os.Lstat(filepath.Join(d, "link.sql"))
		if err != nil || !st.Mode().IsRegular() {
			t.Errorf("%s: the symlink was materialised: %v %v", d, st, err)
		}
	}
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil || strings.Contains(string(config), "extraheader") || strings.Contains(string(config), token) {
		t.Errorf("credential in .git/config: %v\n%s", err, config)
	}
}
