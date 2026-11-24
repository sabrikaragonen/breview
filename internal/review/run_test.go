package review_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/review"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sqlAsset(name, deps, body string) string {
	d := ""
	if deps != "" {
		d = "depends:\n  - " + deps + "\n"
	}
	return "/* @bruin\nname: " + name + "\ntype: duckdb.sql\n" + d + "@bruin */\n\n" + body + "\n"
}

func TestRunLocalEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("bruin"); err != nil {
		t.Skip("bruin not on PATH")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	repoDir := t.TempDir()
	git(t, repoDir, "init", "-q", "-b", "main")

	write(t, repoDir, "demo/pipeline.yml", "name: demo\nstart_date: \"2024-01-01\"\n")
	write(t, repoDir, "demo/assets/raw.sql", sqlAsset("raw", "", "select 1 as id"))
	write(t, repoDir, "demo/assets/stg.sql", sqlAsset("stg", "raw", "select id from raw"))
	write(t, repoDir, "demo/assets/mart.sql", sqlAsset("mart", "stg", "select id from stg"))
	write(t, repoDir, "demo/assets/old.sql", sqlAsset("old", "raw", "select id from raw"))
	write(t, repoDir, "NOTES.md", "one\n")
	write(t, repoDir, "untouched/pipeline.yml", "name: untouched\nstart_date: \"2024-01-01\"\n")
	write(t, repoDir, "untouched/assets/u.sql", sqlAsset("u", "", "select 1"))
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")

	// head: modify stg, change mart's upstream, remove old, add fresh.
	write(t, repoDir, "demo/assets/stg.sql", sqlAsset("stg", "raw", "select id, 2 as x from raw"))
	write(t, repoDir, "demo/assets/mart.sql", sqlAsset("mart", "raw", "select id from raw"))
	write(t, repoDir, "demo/assets/fresh.sql", sqlAsset("fresh", "mart", "select id from mart"))
	write(t, repoDir, "NOTES.md", "two\n")
	if err := os.Remove(filepath.Join(repoDir, "demo/assets/old.sql")); err != nil {
		t.Fatal(err)
	}
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "head")

	ctx := context.Background()
	repo := gitx.Repo{Dir: repoDir}
	base, _ := repo.Rev(ctx, "HEAD~1")
	head, _ := repo.Rev(ctx, "HEAD")
	rev, err := review.Run(ctx, repo, model.PR{BaseSha: base, HeadSha: head}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if rev.PR.MergeBaseSha != base {
		t.Errorf("merge base = %s, want %s", rev.PR.MergeBaseSha, base)
	}
	status := map[string]model.Status{}
	for _, n := range rev.Nodes {
		status[n.Name] = n.Status
	}
	want := map[string]model.Status{
		"raw": model.Unchanged, "stg": model.Modified, "mart": model.Modified,
		"old": model.Removed, "fresh": model.Added,
	}
	for name, st := range want {
		if status[name] != st {
			t.Errorf("%s = %q, want %q", name, status[name], st)
		}
	}
	edge := map[string]model.Status{}
	for _, e := range rev.Edges {
		edge[e.ID] = e.Status
	}
	if edge["demo::stg -> demo::mart"] != model.Removed || edge["demo::raw -> demo::mart"] != model.Added {
		t.Errorf("mart upstream change not reflected in edges: %v", edge)
	}
	if len(rev.OtherFiles) != 1 || rev.OtherFiles[0].Path != "NOTES.md" {
		t.Errorf("otherFiles = %+v", rev.OtherFiles)
	}
	for _, n := range rev.Nodes {
		if n.Name == "stg" && (len(n.Files) != 1 || n.Files[0].Additions == 0 || n.Path != "demo/assets/stg.sql") {
			t.Errorf("stg node = %+v", n)
		}
	}
	if len(rev.Pipelines) != 1 || rev.Pipelines[0].ID != "demo" {
		t.Errorf("only the touched pipeline should be in the review: %+v", rev.Pipelines)
	}
	for _, n := range rev.Nodes {
		if n.Name == "u" {
			t.Errorf("untouched pipeline asset leaked into the review: %+v", n)
		}
	}
	var stgFile model.FileDiff
	for _, n := range rev.Nodes {
		if n.Name == "stg" {
			stgFile = n.Files[0]
		}
	}
	if len(stgFile.Sections) != 1 || stgFile.Sections[0].Kind != "code" ||
		stgFile.Sections[0].Additions != stgFile.Additions || stgFile.Sections[0].Deletions != stgFile.Deletions {
		t.Errorf("stg sections = %+v (file +%d -%d)", stgFile.Sections, stgFile.Additions, stgFile.Deletions)
	}
	if rev.Summary.Assets.Added != 1 || rev.Summary.Assets.Removed != 1 || rev.Summary.Assets.Modified != 2 {
		t.Errorf("summary = %+v", rev.Summary)
	}
	if out := git(t, repoDir, "worktree", "list"); len(out) == 0 || countLines(out) != 1 {
		t.Errorf("temporary worktrees were not cleaned up:\n%s", out)
	}
}

func countLines(s string) int {
	n := 0
	for _, c := range s {
		if c == '\n' {
			n++
		}
	}
	return n
}

func TestRunNoPipelineTouched(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	repoDir := t.TempDir()
	git(t, repoDir, "init", "-q", "-b", "main")
	write(t, repoDir, "demo/pipeline.yml", "name: demo\n")
	write(t, repoDir, "demo/assets/raw.sql", sqlAsset("raw", "", "select 1"))
	write(t, repoDir, "NOTES.md", "one\n")
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")
	write(t, repoDir, "NOTES.md", "two\n")
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "head")

	ctx := context.Background()
	repo := gitx.Repo{Dir: repoDir}
	base, _ := repo.Rev(ctx, "HEAD~1")
	head, _ := repo.Rev(ctx, "HEAD")
	var log []string
	rev, err := review.Run(ctx, repo, model.PR{BaseSha: base, HeadSha: head}, func(f string, a ...any) { log = append(log, fmt.Sprintf(f, a...)) })
	if err != nil {
		t.Fatal(err)
	}
	if len(rev.Pipelines) != 0 || len(rev.Nodes) != 0 || len(rev.OtherFiles) != 1 {
		t.Errorf("review = %+v", rev)
	}
	for _, l := range log {
		if strings.Contains(l, "checked out") {
			t.Errorf("a checkout happened without touched pipelines: %v", log)
		}
	}
}
