package render

import (
	"strings"
	"testing"
)

func TestAffectsRendering(t *testing.T) {
	tests := []struct {
		file, dir string
		want      bool
	}{
		{"p/pipeline.yml", "p", true},
		{"p/pipeline.yaml", "p", true},
		{"q/pipeline.yml", "p", false},
		{"pipeline.yml", ".", true},
		{"p/macros/dates.sql", "p", true},
		{"p/macros/sub/x.txt", "p", true},
		{"p/assets/macros/x.py", "p", true},
		{"macros/dates.sql", "p", false}, // not inside the pipeline
		{"p/assets/include/cols.sql", "p", true},
		{"p/assets/q.jinja", "p", true},
		{"p/assets/q.sql.j2", "p", true},
		{"p/README.md", "p", false},
		{"p/assets/x.py", "p", false},
		{"p/assets/x.yml", "p", false},
		{".bruin.yml", "p", true},
		{"team/.bruin.yml", "team/p", true},
		{"other/.bruin.yml", "team/p", false},
		{"glossary.yml", "team/p", true},
		{"team/p/glossary.yaml", "team/p", true},
		{"p/sub/.bruin.yml", "p", false},
		{"p/macros_old/x.md", "p", false},
	}
	for _, tt := range tests {
		if got := AffectsRendering(tt.file, tt.dir); got != tt.want {
			t.Errorf("AffectsRendering(%q, %q) = %v, want %v", tt.file, tt.dir, got, tt.want)
		}
	}
}

func TestIsSQLAsset(t *testing.T) {
	for typ, want := range map[string]bool{
		"bq.sql": true, "duckdb.sql": true, "sf.sql": true, "BQ.SQL": true,
		"bq.sensor.query": false, "python": false, "ingestr": false, "bq.seed": false, "r": false, "": false,
	} {
		if got := IsSQLAsset(typ); got != want {
			t.Errorf("IsSQLAsset(%q) = %v", typ, got)
		}
	}
}

func TestNormalize(t *testing.T) {
	in := "CREATE TEMP TABLE __bruin_merge_tmp_lxfsgfbd AS x; DECLARE distinct_keys_lxfsgfbd int; DROP __bruin_merge_tmp_lxfsgfbd"
	want := "CREATE TEMP TABLE __bruin_merge_tmp_xxxxxxxx AS x; DECLARE distinct_keys_xxxxxxxx int; DROP __bruin_merge_tmp_xxxxxxxx"
	if got := Normalize(in); got != want {
		t.Errorf("got %q", got)
	}
	if got := Normalize("select 1"); got != "select 1" {
		t.Errorf("got %q", got)
	}
}

func lines(n int, prefix string) string {
	var b []string
	for i := 1; i <= n; i++ {
		b = append(b, prefix+string(rune('a'+i%26)))
	}
	return strings.Join(b, "\n")
}

func TestUnifiedPatch(t *testing.T) {
	hdr := "diff --git a/p/a.sql b/p/a.sql\n--- a/p/a.sql\n+++ b/p/a.sql\n"
	tests := []struct {
		name       string
		base, head string
		hasB, hasH bool
		want       string
		add, del   int
	}{
		{"identical", "select 1\n", "select 1", true, true, "", 0, 0},
		{"one line", "select 1", "select 2", true, true, hdr + "@@ -1 +1 @@\n-select 1\n+select 2\n", 1, 1},
		{"trailing newline ignored", "a\nb\n", "a\nb", true, true, "", 0, 0},
		{"CRLF ignored", "a\r\nb", "a\nb", true, true, "", 0, 0},
		{
			"added file", "", "x\ny", false, true,
			"diff --git a/p/a.sql b/p/a.sql\nnew file mode 100644\n--- /dev/null\n+++ b/p/a.sql\n@@ -0,0 +1,2 @@\n+x\n+y\n", 2, 0,
		},
		{
			"removed file", "x\ny\n", "", true, false,
			"diff --git a/p/a.sql b/p/a.sql\ndeleted file mode 100644\n--- a/p/a.sql\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-x\n-y\n", 0, 2,
		},
		{
			"context and insert", "1\n2\n3\n4\n5\n6\n7\n8", "1\n2\n3\n4\nnew\n5\n6\n7\n8", true, true,
			hdr + "@@ -2,6 +2,7 @@\n 2\n 3\n 4\n+new\n 5\n 6\n 7\n", 1, 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := UnifiedPatch("p/a.sql", tt.base, tt.head, tt.hasB, tt.hasH)
			if p.Text != tt.want || p.Additions != tt.add || p.Deletions != tt.del {
				t.Errorf("got %q (+%d -%d)\nwant %q (+%d -%d)", p.Text, p.Additions, p.Deletions, tt.want, tt.add, tt.del)
			}
		})
	}
}

func TestUnifiedPatchSeparateHunks(t *testing.T) {
	var base, head []string
	for i := 0; i < 30; i++ {
		base = append(base, "line"+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	head = append([]string(nil), base...)
	head[2] = "CHANGED2"
	head[25] = "CHANGED25"
	p := UnifiedPatch("f.sql", strings.Join(base, "\n"), strings.Join(head, "\n"), true, true)
	if n := strings.Count(p.Text, "\n@@ "); n != 2 {
		t.Errorf("want 2 hunks, got %d:\n%s", n, p.Text)
	}
	if p.Additions != 2 || p.Deletions != 2 {
		t.Errorf("counts +%d -%d", p.Additions, p.Deletions)
	}
	// adjacent changes within 2*context share one hunk
	head2 := append([]string(nil), base...)
	head2[2], head2[8] = "X", "Y"
	if n := strings.Count(UnifiedPatch("f.sql", strings.Join(base, "\n"), strings.Join(head2, "\n"), true, true).Text, "\n@@ "); n != 1 {
		t.Errorf("want 1 hunk, got %d", n)
	}
}

func TestUnifiedPatchHunkCountsConsistent(t *testing.T) {
	// every hunk header must agree with its body
	base := lines(40, "x")
	head := strings.Replace(strings.Replace(base, "xb", "NEW", 1), "xk", "NEW2\nNEW3", 1)
	p := UnifiedPatch("f.sql", base, head, true, true)
	var oldN, newN, wantOld, wantNew int
	for _, l := range strings.Split(strings.TrimSuffix(p.Text, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			var a, b, c, d int
			if _, err := sscanHunk(l, &a, &b, &c, &d); err != nil {
				t.Fatal(err)
			}
			wantOld += b
			wantNew += d
		case strings.HasPrefix(l, "diff"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "+++"):
		case l[0] == '-':
			oldN++
		case l[0] == '+':
			newN++
		default:
			oldN++
			newN++
		}
	}
	if oldN != wantOld || newN != wantNew {
		t.Errorf("body %d/%d lines, headers say %d/%d\n%s", oldN, newN, wantOld, wantNew, p.Text)
	}
}

// sscanHunk parses "@@ -a,b +c,d @@" (counts default to 1).
func sscanHunk(l string, a, b, c, d *int) (int, error) {
	f := strings.Fields(l)
	parse := func(s string, start, n *int) {
		s = s[1:]
		parts := strings.SplitN(s, ",", 2)
		*start = atoi(parts[0])
		*n = 1
		if len(parts) == 2 {
			*n = atoi(parts[1])
		}
	}
	parse(f[1], a, b)
	parse(f[2], c, d)
	return 4, nil
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}
