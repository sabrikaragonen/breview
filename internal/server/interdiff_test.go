package server

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

type gitFixture struct {
	t   *testing.T
	dir string
}

func (g gitFixture) git(args ...string) string {
	g.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", g.dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
	out, err := cmd.CombinedOutput()
	if err != nil {
		g.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (g gitFixture) commit(msg string, files map[string]string) string {
	g.t.Helper()
	for p, c := range files {
		full := filepath.Join(g.dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			g.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			g.t.Fatal(err)
		}
	}
	g.git("add", "-A")
	g.git("commit", "-q", "-m", msg)
	return g.git("rev-parse", "HEAD")
}

func TestInterdiffAndCommits(t *testing.T) {
	g := gitFixture{t: t, dir: t.TempDir()}
	g.git("init", "-q", "-b", "main")
	asset := "/* @bruin\nname: a\n@bruin */\nselect 1\n"
	c1 := g.commit("one", map[string]string{"p/a.sql": asset, "p/b.sql": "b\n", "x y.sql": "q\n"})
	c2 := g.commit("two", map[string]string{"p/a.sql": strings.Replace(asset, "select 1", "select 2", 1)})
	c3 := g.commit("three", map[string]string{"p/b.sql": "b2\n", "x y.sql": "q2\n"})
	// a commit that is not an ancestor of c3, as left behind by a rebase
	g.git("checkout", "-q", "-b", "old", c1)
	orphan := g.commit("pre-rebase", map[string]string{"p/b.sql": "b-old\n"})
	g.git("checkout", "-q", "main")

	repo := gitx.Repo{Dir: g.dir}
	h := New(Options{
		Config: Config{Local: true},
		Local:  &session.Entry{Review: model.Review{PR: model.PR{HeadSha: c3}}, Git: &repo},
	})
	api := func(q string) (*http.Response, map[string]any) {
		rec := get(h, "/api/"+q, "")
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Result(), body
	}

	cases := []struct {
		name, url string
		status    int
		code      string
	}{
		{"ok", "interdiff?path=p/a.sql&from=" + c1 + "&to=" + c3, 200, ""},
		{"ok abbreviated shas, default to", "interdiff?path=p/a.sql&from=" + c1[:10], 200, ""},
		{"path with a space", "interdiff?path=x%20y.sql&from=" + c1, 200, ""},
		{"traversal", "interdiff?path=../etc/passwd&from=" + c1, 400, ""},
		{"absolute path", "interdiff?path=/etc/passwd&from=" + c1, 400, ""},
		{"backslash", "interdiff?path=p%5Ca.sql&from=" + c1, 400, ""},
		{"missing path", "interdiff?from=" + c1, 400, ""},
		{"from not hex", "interdiff?path=p/a.sql&from=HEAD", 400, ""},
		{"from is an option", "interdiff?path=p/a.sql&from=--output%3D/tmp/x", 400, ""},
		{"from too short", "interdiff?path=p/a.sql&from=abc", 400, ""},
		{"to is not the head", "interdiff?path=p/a.sql&from=" + c1 + "&to=" + c2, 400, ""},
		{"to not hex", "interdiff?path=p/a.sql&from=" + c1 + "&to=main", 400, ""},
		{"unknown commit", "interdiff?path=p/a.sql&from=deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", 404, codeCommitNotFound},
		{"rewritten history", "interdiff?path=p/b.sql&from=" + orphan, 409, codeHistoryRewritten},
		{"commits ok", "commits?from=" + c1, 200, ""},
		{"commits unknown", "commits?from=deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", 404, codeCommitNotFound},
		{"commits rewritten", "commits?from=" + orphan, 409, codeHistoryRewritten},
		{"commits bad from", "commits?from=zzz", 400, ""},
	}
	for _, tc := range cases {
		res, body := api(tc.url)
		if res.StatusCode != tc.status {
			t.Errorf("%s: status %d, want %d (%v)", tc.name, res.StatusCode, tc.status, body)
			continue
		}
		if tc.code != "" && body["code"] != tc.code {
			t.Errorf("%s: code %v, want %s", tc.name, body["code"], tc.code)
		}
	}

	_, body := api("interdiff?path=p/a.sql&from=" + c1)
	patch, _ := body["patch"].(string)
	if body["path"] != "p/a.sql" || !strings.Contains(patch, "+select 2") || body["status"] != "modified" {
		t.Errorf("interdiff body: %v", body)
	}
	if secs, _ := body["sections"].([]any); len(secs) != 1 {
		t.Errorf("the @bruin file should be split into sections: %v", body["sections"])
	}
	// only the requested file, and nothing about the rest of the range
	if strings.Contains(patch, "b2") {
		t.Error("interdiff leaked another file")
	}
	// a file that did not change since the old head has an empty patch
	_, body = api("interdiff?path=p/a.sql&from=" + c2)
	if body["patch"] != "" {
		t.Errorf("unchanged since c2: %v", body)
	}

	rec := get(h, "/api/commits?from="+c1, "")
	var list []model.CommitInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 || list[0].Sha != c2 || list[1].Message != "three" {
		t.Errorf("commits: %v %s", err, rec.Body)
	}
}

func TestInterdiffNeedsGit(t *testing.T) {
	h := New(Options{Config: Config{Local: true}, Local: &session.Entry{Review: model.Review{PR: model.PR{HeadSha: "abc1234"}}}})
	rec := get(h, "/api/commits?from=abc1234", "")
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("status %d: %s", rec.Code, rec.Body)
	}
}
