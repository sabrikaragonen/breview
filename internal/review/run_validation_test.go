package review_test

import (
	"context"
	"os/exec"
	"testing"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/review"
)

// TestRunValidatesBothSides runs the real bruin: a pre-existing missing
// dependency on `stg` (base and head) and a new one introduced on `mart`.
func TestRunValidatesBothSides(t *testing.T) {
	for _, bin := range []string{"bruin", "git"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not on PATH")
		}
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "demo/pipeline.yml", "name: demo\nstart_date: \"2024-01-01\"\n")
	write(t, dir, "demo/assets/raw.sql", sqlAsset("raw", "", "select 1 as id"))
	write(t, dir, "demo/assets/stg.sql", sqlAsset("stg", "nowhere", "select 1 as id"))
	write(t, dir, "demo/assets/mart.sql", sqlAsset("mart", "raw", "select 1 as id"))
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")
	write(t, dir, "demo/assets/mart.sql", sqlAsset("mart", "also_missing", "select 2 as id"))
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "head")

	ctx := context.Background()
	repo := gitx.Repo{Dir: dir}
	base, _ := repo.Rev(ctx, "HEAD~1")
	head, _ := repo.Rev(ctx, "HEAD")
	rev, err := review.Run(ctx, repo, model.PR{BaseSha: base, HeadSha: head}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rev.Validation == nil || len(rev.Validation.Pipelines) != 1 {
		t.Fatalf("validation = %+v", rev.Validation)
	}
	pv := rev.Validation.Pipelines[0]
	if pv.Error != "" || pv.BaseError != "" {
		t.Fatalf("validation failed: %+v", pv)
	}
	byNode := map[string]model.Issue{}
	for _, is := range pv.Issues {
		if is.NodeID != nil && is.Rule == "dependency-exists" {
			byNode[*is.NodeID] = is
		}
	}
	if is, ok := byNode["demo::stg"]; !ok || is.IsNew || is.Severity != model.SeverityError {
		t.Errorf("stg: pre-existing error expected, got %+v", is)
	}
	if is, ok := byNode["demo::mart"]; !ok || !is.IsNew || is.Severity != model.SeverityError {
		t.Errorf("mart: new error expected, got %+v", is)
	}
	if s := rev.Summary.Validation; s == nil || s.Errors < 2 || s.NewErrors != 1 {
		t.Errorf("summary = %+v", s)
	}
	for _, n := range rev.Nodes {
		if n.Name == "mart" && (n.Issues == nil || n.Issues.NewErrors != 1) {
			t.Errorf("mart node issues = %+v", n.Issues)
		}
	}
}
