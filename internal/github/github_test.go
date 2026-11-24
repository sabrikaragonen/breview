package github

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
)

func TestParseRef(t *testing.T) {
	tests := []struct {
		in      string
		want    PRRef
		wantErr bool
	}{
		{"https://github.com/bruin-data/bruin/pull/123", PRRef{"bruin-data/bruin", 123}, false},
		{"https://github.com/bruin-data/bruin/pull/123/files", PRRef{"bruin-data/bruin", 123}, false},
		{"bruin-data/bruin#7", PRRef{"bruin-data/bruin", 7}, false},
		{"42", PRRef{"", 42}, false},
		{"#42", PRRef{"", 42}, false},
		{"https://github.com/bruin-data/bruin/issues/1", PRRef{}, true},
		{"nonsense", PRRef{}, true},
	}
	for _, tt := range tests {
		got, err := ParseRef(tt.in)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseRef(%q) = %+v, %v", tt.in, got, err)
		}
	}
}

func TestDecodePR(t *testing.T) {
	ref := PRRef{Repo: "o/r", Number: 5}
	mk := func(state string, merged bool) []byte {
		m := "false"
		if merged {
			m = "true"
		}
		return []byte(`{"number":5,"title":"T","html_url":"u","body":"b","state":"` + state + `","merged":` + m +
			`,"merge_commit_sha":"mc","user":{"login":"me"},"head":{"ref":"h","sha":"hs"},"base":{"ref":"main","sha":"bs"}}`)
	}
	for _, tt := range []struct {
		state       string
		merged      bool
		want, merge string
	}{
		{"open", false, "OPEN", ""}, {"closed", false, "CLOSED", ""}, {"closed", true, "MERGED", "mc"},
	} {
		got, err := decodePR(ref, mk(tt.state, tt.merged))
		if err != nil {
			t.Fatal(err)
		}
		if got.State != tt.want || got.MergeCommit != tt.merge || got.HeadSha != "hs" || got.BaseSha != "bs" ||
			got.Author != "me" || got.BaseRef != "main" || got.HeadRef != "h" || got.URL != "u" {
			t.Errorf("%s/%v: %+v", tt.state, tt.merged, got)
		}
	}
	if _, err := decodePR(ref, []byte(`{"number":5}`)); err == nil {
		t.Error("expected error for missing shas")
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestAdjustMerged(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	commit := func(name string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", name)
		return gitIn(t, dir, "rev-parse", "HEAD")
	}
	base := commit("a")
	gitIn(t, dir, "checkout", "-q", "-b", "feature")
	head := commit("b")
	gitIn(t, dir, "checkout", "-q", "main")
	other := commit("c") // main moved on, so the merge is a real merge commit
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "feature")
	merge := gitIn(t, dir, "rev-parse", "HEAD")
	repo := gitx.Repo{Dir: dir}
	ctx := context.Background()
	logf := func(string, ...any) {}

	// GitHub's recorded base is the pre-merge tip: the merge base is already right.
	pr := adjustMerged(ctx, repo, model.PR{State: "MERGED", BaseSha: other, HeadSha: head}, merge, logf)
	if pr.BaseSha != other || pr.HeadSha != head {
		t.Errorf("unexpected adjustment %+v", pr)
	}
	// Base resolved to a commit that already contains the head: use the parents.
	pr = adjustMerged(ctx, repo, model.PR{State: "MERGED", BaseSha: merge, HeadSha: head}, merge, logf)
	if pr.BaseSha != other || pr.HeadSha != head {
		t.Errorf("merged adjustment = %+v, want base %s head %s", pr, other, head)
	}
	// Open PRs and PRs without a merge commit are left alone.
	for _, in := range []model.PR{{State: "OPEN", BaseSha: merge, HeadSha: head}, {State: "MERGED", BaseSha: merge, HeadSha: head}} {
		mc := merge
		if in.State == "MERGED" {
			mc = ""
		}
		if got := adjustMerged(ctx, repo, in, mc, logf); got != in {
			t.Errorf("adjusted %+v -> %+v", in, got)
		}
	}
	_ = base
}
