package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func TestParseNameStatus(t *testing.T) {
	got := parseNameStatus("M\x00a.sql\x00A\x00b.sql\x00D\x00c.sql\x00R087\x00old.sql\x00new.sql\x00")
	want := []model.FileDiff{
		{Path: "a.sql", Status: "modified"},
		{Path: "b.sql", Status: "added"},
		{Path: "c.sql", Status: "removed"},
		{Path: "new.sql", OldPath: "old.sql", Status: "renamed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestSplitPatchAndFill(t *testing.T) {
	p := "diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1,2 @@\n-a\n+b\n+c\ndiff --git a/y b/y\nBinary files a/y and b/y differ\n"
	parts := splitPatch(p)
	if len(parts) != 2 {
		t.Fatalf("parts = %d", len(parts))
	}
	var x, y model.FileDiff
	fillPatch(&x, parts[0])
	fillPatch(&y, parts[1])
	if x.Additions != 2 || x.Deletions != 1 || x.Binary || x.Patch != parts[0] {
		t.Errorf("x = %+v", x)
	}
	if !y.Binary || y.Patch != "" {
		t.Errorf("y = %+v", y)
	}
}

func TestSparseWorktree(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "-q", "-b", "main")
	for p, c := range map[string]string{
		".bruin.yml": "x", "root.txt": "r",
		"p1/pipeline.yml": "n", "p1/assets/a.sql": "a", "p2/pipeline.yaml": "n", "p2/assets/b.sql": "b",
		"vendor/deep/pipeline.yml": "n", "docs/readme.md": "d",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-A")
	run("commit", "-q", "-m", "c")
	sha := strings.TrimSpace(run("rev-parse", "HEAD"))
	repo := Repo{Dir: dir}
	ctx := context.Background()

	defs, err := repo.PipelineFiles(ctx, sha)
	sort.Strings(defs)
	if err != nil || !reflect.DeepEqual(defs, []string{"p1/pipeline.yml", "p2/pipeline.yaml", "vendor/deep/pipeline.yml"}) {
		t.Fatalf("PipelineFiles = %v, %v", defs, err)
	}
	if !repo.HasCommit(ctx, sha) || repo.HasCommit(ctx, "0000000000000000000000000000000000000000") {
		t.Error("HasCommit wrong")
	}

	wt := filepath.Join(t.TempDir(), "wt")
	if err := repo.AddWorktree(ctx, wt, sha, []string{"p1"}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		".bruin.yml": true, "root.txt": true, "p1/assets/a.sql": true,
		"p2/assets/b.sql": false, "docs/readme.md": false, "vendor/deep/pipeline.yml": false,
	} {
		_, err := os.Stat(filepath.Join(wt, p))
		if (err == nil) != want {
			t.Errorf("%s present = %v, want %v", p, err == nil, want)
		}
	}
	if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
		t.Error("sparse worktree has no .git")
	}
	// The main clone stays fully checked out.
	if _, err := os.Stat(filepath.Join(dir, "p2/assets/b.sql")); err != nil {
		t.Error("main clone lost files")
	}
	// `config --get` exits 1 when the key is unset, which is what we want.
	if out, _ := exec.Command("git", "-C", dir, "config", "--get", "core.sparseCheckout").Output(); strings.TrimSpace(string(out)) == "true" {
		t.Error("main clone became sparse")
	}
	if err := repo.RemoveWorktree(ctx, wt); err != nil {
		t.Fatal(err)
	}
	if out := run("worktree", "list"); strings.Count(out, "\n") != 1 {
		t.Errorf("worktree left behind:\n%s", out)
	}
}
