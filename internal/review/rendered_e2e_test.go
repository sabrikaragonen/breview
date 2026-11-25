package review_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/review"
)

func node(t *testing.T, rev model.Review, id string) model.Node {
	t.Helper()
	for _, n := range rev.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("node %q not found", id)
	return model.Node{}
}

// A macro-only change must surface in the untouched assets that use it, with
// the right patch, and date-driven output must not differ.
func TestRunRenderedOnlyMacroChange(t *testing.T) {
	if _, err := exec.LookPath("bruin"); err != nil {
		t.Skip("bruin not on PATH")
	}
	repoDir := t.TempDir()
	git(t, repoDir, "init", "-q", "-b", "main")
	write(t, repoDir, "demo/pipeline.yml", "name: demo\nstart_date: \"2024-01-01\"\n")
	write(t, repoDir, "demo/macros/dates.sql", "{% macro since(col) %}{{ col }} >= '{{ start_date }}'{% endmacro %}\n")
	write(t, repoDir, "demo/assets/a.sql", sqlAsset("a", "", "select * from src where {{ since('ts') }}"))
	write(t, repoDir, "demo/assets/b.sql", sqlAsset("b", "a", "select * from a where {{ since('created') }} -- {{ end_datetime }}"))
	write(t, repoDir, "demo/assets/c.sql", sqlAsset("c", "", "select 1"))
	write(t, repoDir, "demo/assets/p.py", "\"\"\" @bruin\nname: p\ntype: python\n@bruin \"\"\"\nprint(1)\n")
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")
	baseSha := strings.TrimSpace(git(t, repoDir, "rev-parse", "HEAD"))

	write(t, repoDir, "demo/macros/dates.sql", "{% macro since(col) %}{{ col }} > '{{ start_date }}'{% endmacro %}\n")
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "macro")
	headSha := strings.TrimSpace(git(t, repoDir, "rev-parse", "HEAD"))

	rev, err := review.Run(context.Background(), gitx.Repo{Dir: repoDir},
		model.PR{Repo: "x/y", Number: 1, BaseSha: baseSha, HeadSha: headSha}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rev.Summary.Assets.Modified != 0 || rev.Summary.Assets.RenderedOnly != 2 {
		t.Fatalf("summary = %+v, want 0 modified and 2 rendered-only", rev.Summary.Assets)
	}

	a := node(t, rev, "demo::a")
	if !a.RenderedOnly || a.Status != model.Unchanged || a.Rendered == nil || a.Rendered.Status != model.RenderedChanged {
		t.Fatalf("a = %+v rendered %+v", a, a.Rendered)
	}
	want := "diff --git a/demo/assets/a.sql b/demo/assets/a.sql\n--- a/demo/assets/a.sql\n+++ b/demo/assets/a.sql\n" +
		"@@ -1 +1 @@\n-select * from src where ts >= '2024-01-01'\n+select * from src where ts > '2024-01-01'\n"
	if a.Rendered.Patch != want {
		t.Errorf("patch:\n%s\nwant:\n%s", a.Rendered.Patch, want)
	}
	if a.Rendered.Additions != 1 || a.Rendered.Deletions != 1 || a.Rendered.SourceChanged {
		t.Errorf("rendered = %+v", a.Rendered)
	}
	if got := a.Rendered.Causes; len(got) != 1 || got[0] != "demo/macros/dates.sql" {
		t.Errorf("causes = %v", got)
	}
	if st := a.Rendered.Statement; st == nil || st.Status != model.RenderedChanged {
		t.Errorf("statement = %+v", st)
	}
	// {{ end_datetime }} is the fixed render date, not today's.
	b := node(t, rev, "demo::b")
	if !b.RenderedOnly || strings.Contains(b.Rendered.Patch, "-- 20") && !strings.Contains(b.Rendered.Patch, "2024-01-01") {
		t.Errorf("b = %+v", b.Rendered)
	}
	if !strings.Contains(b.Rendered.Patch, "-- 2024-01-01T23:59:59") {
		t.Errorf("fixed end date missing from patch:\n%s", b.Rendered.Patch)
	}
	// c does not use the macro; the Python asset is not touched at all.
	if c := node(t, rev, "demo::c"); c.Rendered != nil || c.RenderedOnly {
		t.Errorf("c should have no rendered diff: %+v", c.Rendered)
	}
	if p := node(t, rev, "demo::p"); p.Rendered != nil {
		t.Errorf("unchanged python asset: %+v", p.Rendered)
	}
	// b is downstream of a: a renders-only changed, so b is not "impacted" (it is itself changed).
	if rev.Summary.Assets.Impacted != 0 {
		t.Errorf("impacted = %d", rev.Summary.Assets.Impacted)
	}
}

// A modified asset gets a rendered diff, a render error is recorded per side,
// and a Python asset change is "skipped".
func TestRunRenderedModifiedErrorSkipped(t *testing.T) {
	if _, err := exec.LookPath("bruin"); err != nil {
		t.Skip("bruin not on PATH")
	}
	repoDir := t.TempDir()
	git(t, repoDir, "init", "-q", "-b", "main")
	write(t, repoDir, "demo/pipeline.yml", "name: demo\nstart_date: \"2024-01-01\"\n")
	write(t, repoDir, "demo/macros/m.sql", "{% macro cols() %}id, name{% endmacro %}\n")
	write(t, repoDir, "demo/assets/a.sql", sqlAsset("a", "", "select {{ cols() }} from t"))
	write(t, repoDir, "demo/assets/p.py", "\"\"\" @bruin\nname: p\ntype: python\n@bruin \"\"\"\nprint(1)\n")
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")
	baseSha := strings.TrimSpace(git(t, repoDir, "rev-parse", "HEAD"))

	write(t, repoDir, "demo/assets/a.sql", sqlAsset("a", "", "select {{ missing_macro() }} from t"))
	write(t, repoDir, "demo/assets/p.py", "\"\"\" @bruin\nname: p\ntype: python\n@bruin \"\"\"\nprint(2)\n")
	git(t, repoDir, "add", "-A")
	git(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "head")
	headSha := strings.TrimSpace(git(t, repoDir, "rev-parse", "HEAD"))

	rev, err := review.Run(context.Background(), gitx.Repo{Dir: repoDir},
		model.PR{Repo: "x/y", Number: 1, BaseSha: baseSha, HeadSha: headSha}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := node(t, rev, "demo::a")
	if a.Status != model.Modified || a.RenderedOnly || a.Rendered == nil || a.Rendered.Status != model.RenderedError {
		t.Fatalf("a = %+v / %+v", a.Status, a.Rendered)
	}
	if a.Rendered.Error.Base != "" || !strings.Contains(a.Rendered.Error.Head, "missing_macro") || !a.Rendered.SourceChanged {
		t.Errorf("error = %+v", a.Rendered.Error)
	}
	p := node(t, rev, "demo::p")
	if p.Rendered == nil || p.Rendered.Status != model.RenderedSkipped || p.RenderedOnly {
		t.Errorf("p = %+v", p.Rendered)
	}
}
