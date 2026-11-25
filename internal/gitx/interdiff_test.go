package gitx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// testRepo is a throwaway repository with a commit helper.
type testRepo struct {
	t   *testing.T
	dir string
}

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	r := &testRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *testRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Tess Ter", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=Tess Ter", "GIT_COMMITTER_EMAIL=t@x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes files (path -> content) and commits them, returning the SHA.
func (r *testRepo) commit(msg string, files map[string]string) string {
	r.t.Helper()
	for p, c := range files {
		full := filepath.Join(r.dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func TestDiffPathAndCommits(t *testing.T) {
	r := newTestRepo(t)
	repo := Repo{Dir: r.dir}
	ctx := context.Background()
	c1 := r.commit("one", map[string]string{"a.sql": "select 1\n", "b.sql": "b\n"})
	c2 := r.commit("two: touch b only", map[string]string{"b.sql": "b2\n"})
	c3 := r.commit("three", map[string]string{"a.sql": "select 2\n", "c.sql": "c\n"})

	f, err := repo.DiffPath(ctx, c1, c3, "a.sql")
	if err != nil {
		t.Fatal(err)
	}
	if f.Status != "modified" || f.Additions != 1 || f.Deletions != 1 || !strings.Contains(f.Patch, "+select 2") {
		t.Errorf("a.sql: %+v", f)
	}
	if f, _ = repo.DiffPath(ctx, c1, c3, "c.sql"); f.Status != "added" {
		t.Errorf("c.sql status %q", f.Status)
	}
	if f, _ = repo.DiffPath(ctx, c3, c1, "c.sql"); f.Status != "removed" {
		t.Errorf("c.sql reverse status %q", f.Status)
	}
	// untouched between c2 and c3: empty patch, only the asked file is returned
	if f, _ = repo.DiffPath(ctx, c2, c3, "b.sql"); f.Patch != "" || f.Additions != 0 {
		t.Errorf("b.sql should be unchanged: %+v", f)
	}
	// the path is literal: a glob matches nothing
	if f, _ = repo.DiffPath(ctx, c1, c3, "*.sql"); f.Patch != "" {
		t.Errorf("glob must not expand: %q", f.Patch)
	}

	list, err := repo.Commits(ctx, c1, c3)
	if err != nil || len(list) != 2 {
		t.Fatalf("commits: %v %+v", err, list)
	}
	if list[0].Sha != c2 || list[0].Message != "two: touch b only" || list[1].Sha != c3 || list[0].Author != "Tess Ter" ||
		list[0].ShortSha == "" || !strings.HasPrefix(c2, list[0].ShortSha) || list[0].CommittedAt == "" {
		t.Errorf("commits = %+v", list)
	}
	if list, _ = repo.Commits(ctx, c3, c3); len(list) != 0 || list == nil {
		t.Errorf("empty range must be a non-nil empty slice: %#v", list)
	}
}

func TestIsAncestor(t *testing.T) {
	r := newTestRepo(t)
	repo := Repo{Dir: r.dir}
	ctx := context.Background()
	c1 := r.commit("one", map[string]string{"a": "1"})
	c2 := r.commit("two", map[string]string{"a": "2"})
	r.git("checkout", "-q", "-b", "other", c1)
	c3 := r.commit("other", map[string]string{"b": "3"})
	for _, tc := range []struct {
		a, b string
		want bool
	}{{c1, c2, true}, {c2, c2, true}, {c2, c1, false}, {c2, c3, false}, {c1, c3, true}} {
		got, err := repo.IsAncestor(ctx, tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Errorf("IsAncestor(%s,%s) = %v, %v; want %v", tc.a[:7], tc.b[:7], got, err, tc.want)
		}
	}
	if _, err := repo.IsAncestor(ctx, "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", c1); err == nil {
		t.Error("an unknown commit must be an error, not 'false'")
	}
}
