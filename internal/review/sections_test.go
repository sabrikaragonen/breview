package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func sqlFile(def, code string) string {
	return "/* @bruin\n" + def + "@bruin */\n\n" + code
}

func pyFile(def, code string) string {
	return "\"\"\" @bruin\n" + def + "@bruin \"\"\"\n\n" + code
}

func TestDefinitionRange(t *testing.T) {
	for name, tt := range map[string]struct {
		in   string
		want lineRange
	}{
		"sql":        {"/* @bruin\nname: a\n@bruin */\nselect 1\n", lineRange{1, 3}},
		"python":     {"\"\"\" @bruin\nname: a\n@bruin \"\"\"\nimport os\n", lineRange{1, 3}},
		"after text": {"-- hi\n/* @bruin\nx: 1\n@bruin */\n", lineRange{2, 4}},
		"crlf":       {"/* @bruin\r\nname: a\r\n@bruin */\r\nselect 1\r\n", lineRange{1, 3}},
		"no block":   {"select 1\n", lineRange{}},
		"mention":    {"select '@bruin'\n", lineRange{}},
		"unclosed":   {"/* @bruin\nname: a\n", lineRange{}},
		"empty":      {"", lineRange{}},
	} {
		if got := definitionRange(tt.in); got != tt.want {
			t.Errorf("%s: got %+v want %+v", name, got, tt.want)
		}
	}
}

func TestSplitSectionsExact(t *testing.T) {
	base := sqlFile("name: a\ntype: duckdb.sql\n", "select 1\nfrom t\n")
	head := sqlFile("name: a\ntype: duckdb.sql\nowner: me\n", "select 1\nfrom t\nwhere x\n")
	patch := "diff --git a/a.sql b/a.sql\nindex 1..2 100644\n--- a/a.sql\n+++ b/a.sql\n" +
		"@@ -1,7 +1,9 @@\n /* @bruin\n name: a\n type: duckdb.sql\n+owner: me\n @bruin */\n \n select 1\n from t\n+where x\n"
	secs := SplitSections(patch, base, head)
	want := []model.DiffSection{
		{Kind: "code", Additions: 1, Patch: "diff --git a/a.sql b/a.sql\nindex 1..2 100644\n--- a/a.sql\n+++ b/a.sql\n" +
			"@@ -5,3 +5,4 @@\n @bruin */\n \n select 1\n from t\n+where x\n"},
		{Kind: "definition", Additions: 1, Patch: "diff --git a/a.sql b/a.sql\nindex 1..2 100644\n--- a/a.sql\n+++ b/a.sql\n" +
			"@@ -1,7 +1,8 @@\n /* @bruin\n name: a\n type: duckdb.sql\n+owner: me\n @bruin */\n \n select 1\n"},
	}
	if len(secs) != 2 {
		t.Fatalf("sections = %+v", secs)
	}
	for i := range want {
		if secs[i].Kind != want[i].Kind || secs[i].Additions != want[i].Additions || secs[i].Deletions != want[i].Deletions {
			t.Errorf("section %d = %+v, want %+v", i, secs[i], want[i])
		}
	}
	if !strings.Contains(secs[0].Patch, "@@ -5,3 +6,4 @@\n \n select 1\n from t\n+where x\n") {
		t.Errorf("code patch unexpected:\n%s", secs[0].Patch)
	}
	if !strings.Contains(secs[1].Patch, "@@ -1,6 +1,7 @@\n /* @bruin\n name: a\n type: duckdb.sql\n+owner: me\n @bruin */\n \n select 1\n") {
		t.Errorf("definition patch unexpected:\n%s", secs[1].Patch)
	}
}

type splitCase struct {
	name       string
	base, head string // "" with the flag below means the side does not exist
	noBase     bool
	noHead     bool
	wantKinds  []string
	wantAdd    map[string]int
	wantDel    map[string]int
	noApply    bool // skip the git apply checks (partial new/deleted files)
}

func TestSplitSections(t *testing.T) {
	code1 := "select 1 as a\nfrom t\nwhere x\n"
	code2 := "select 1 as a\nfrom t2\nwhere x\n"
	long := func(n int, mark string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString("line" + mark + "\n")
		}
		return b.String()
	}
	def1 := "name: a\ntype: duckdb.sql\n"
	def2 := "name: a\ntype: duckdb.sql\nowner: me\n"
	cases := []splitCase{
		{
			name: "only code", base: sqlFile(def1, code1), head: sqlFile(def1, code2),
			wantKinds: []string{"code"}, wantAdd: map[string]int{"code": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "only definition", base: sqlFile(def1, code1), head: sqlFile(def2, code1),
			wantKinds: []string{"definition"}, wantAdd: map[string]int{"definition": 1},
		},
		{
			name: "both", base: sqlFile(def1, code1), head: sqlFile(def2, code2),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 1, "definition": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "straddling hunk with long code", base: sqlFile(def1, long(10, "x")+"tail\n"), head: sqlFile(def2, long(10, "x")+"TAIL\n"),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 1, "definition": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "definition grows and shrinks", base: sqlFile("a: 1\nb: 2\nc: 3\n", code1), head: sqlFile("a: 1\nc: 4\nd: 5\n", code1),
			wantKinds: []string{"definition"}, wantAdd: map[string]int{"definition": 2}, wantDel: map[string]int{"definition": 2},
		},
		{
			name: "block added", base: code1, head: sqlFile(def1, code1),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 1, "definition": 4},
		},
		{
			name: "block removed", base: sqlFile(def1, code1), head: code1,
			wantKinds: []string{"code", "definition"}, wantDel: map[string]int{"code": 1, "definition": 4},
		},
		{
			name: "block added and code changed", base: code1, head: sqlFile(def1, code2),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 2, "definition": 4}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "new file", head: sqlFile(def1, code1), noBase: true, noApply: true,
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 4, "definition": 4},
		},
		{
			name: "deleted file", base: sqlFile(def1, code1), noHead: true, noApply: true,
			wantKinds: []string{"code", "definition"}, wantDel: map[string]int{"code": 4, "definition": 4},
		},
		{
			name: "python docstring", base: pyFile(def1, "import os\nprint(1)\n"), head: pyFile(def2, "import os\nprint(2)\n"),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 1, "definition": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "crlf", base: strings.ReplaceAll(sqlFile(def1, code1), "\n", "\r\n"), head: strings.ReplaceAll(sqlFile(def2, code2), "\n", "\r\n"),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 1, "definition": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "no newline at end, code changed", base: sqlFile(def1, "select 1"), head: sqlFile(def1, "select 2"),
			wantKinds: []string{"code"}, wantAdd: map[string]int{"code": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "no newline at end, both changed", base: sqlFile(def1, "select 1"), head: sqlFile(def2, "select 1\nunion all select 2"),
			wantKinds: []string{"code", "definition"}, wantAdd: map[string]int{"code": 2, "definition": 1}, wantDel: map[string]int{"code": 1},
		},
		{
			name: "no newline at end, definition changed", base: sqlFile(def1, "select 1"), head: sqlFile(def2, "select 1"),
			wantKinds: []string{"definition"}, wantAdd: map[string]int{"definition": 1},
		},
		{name: "no block at all", base: code1, head: code2, wantKinds: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
				cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return string(out)
			}
			git("init", "-q", "-b", "main")
			file := filepath.Join(dir, "a.sql")
			if tc.noBase {
				if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(file, []byte(tc.base), 0o644); err != nil {
				t.Fatal(err)
			}
			git("add", "-A")
			git("commit", "-q", "-m", "base")
			if tc.noHead {
				_ = os.Remove(file)
			} else if err := os.WriteFile(file, []byte(tc.head), 0o644); err != nil {
				t.Fatal(err)
			}
			git("add", "-A")
			git("commit", "-q", "-m", "head")
			patch := git("diff", "--no-color", "HEAD~1", "HEAD", "--", "a.sql")

			secs := SplitSections(patch, tc.base, tc.head)
			var kinds []string
			add, del := 0, 0
			for _, s := range secs {
				kinds = append(kinds, s.Kind)
				add += s.Additions
				del += s.Deletions
				if s.Additions != tc.wantAdd[s.Kind] || s.Deletions != tc.wantDel[s.Kind] {
					t.Errorf("%s: +%d -%d, want +%d -%d\n%s", s.Kind, s.Additions, s.Deletions, tc.wantAdd[s.Kind], tc.wantDel[s.Kind], s.Patch)
				}
				if !strings.HasPrefix(s.Patch, patch[:strings.Index(patch, "@@")]) {
					t.Errorf("%s: headers differ:\n%s", s.Kind, s.Patch)
				}
			}
			if strings.Join(kinds, ",") != strings.Join(tc.wantKinds, ",") {
				t.Fatalf("kinds = %v, want %v\n%s", kinds, tc.wantKinds, patch)
			}
			if len(secs) == 0 {
				return
			}
			var total model.FileDiff
			countPatch(&total, patch)
			if add != total.Additions || del != total.Deletions {
				t.Errorf("sections sum +%d -%d, file has +%d -%d", add, del, total.Additions, total.Deletions)
			}
			// Every row of a section is a row of the whole-file diff with the same
			// old and new line numbers.
			type row struct {
				kind     byte
				text     string
				old, new int
			}
			whole := map[row]bool{}
			_, hunks := parsePatch(patch)
			for _, h := range hunks {
				for _, e := range h {
					whole[row{e.kind, e.text, e.oldPos, e.newPos}] = true
				}
			}
			for _, s := range secs {
				_, sh := parsePatch(s.Patch)
				for _, h := range sh {
					for _, e := range h {
						if !whole[row{e.kind, e.text, e.oldPos, e.newPos}] {
							t.Errorf("%s: row %c%q (old %d, new %d) is not in the file diff\n%s", s.Kind, e.kind, e.text, e.oldPos, e.newPos, s.Patch)
						}
					}
				}
			}
		})
	}
}

func countPatch(f *model.FileDiff, patch string) {
	in := false
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			in = true
		case !in:
		case strings.HasPrefix(l, "+"):
			f.Additions++
		case strings.HasPrefix(l, "-"):
			f.Deletions++
		}
	}
}
