package review

import (
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

const basePatch = "diff --git a/x.sql b/x.sql\nindex 1111111..2222222 100644\n--- a/x.sql\n+++ b/x.sql\n@@ -10,4 +10,4 @@ func ctx\n keep\n-select 1\n+select 2\n keep2\n"

func TestFileFingerprintStability(t *testing.T) {
	mod := func(f func(*model.FileDiff)) model.FileDiff {
		d := model.FileDiff{Path: "x.sql", Status: "modified", Patch: basePatch}
		f(&d)
		return d
	}
	base := FileFingerprint(mod(func(*model.FileDiff) {}))
	if len(base) != fingerprintLen {
		t.Fatalf("length %d", len(base))
	}
	same := map[string]func(*model.FileDiff){
		"hunk offsets moved": func(f *model.FileDiff) {
			f.Patch = strings.Replace(f.Patch, "@@ -10,4 +10,4 @@ func ctx", "@@ -42,4 +57,4 @@ other ctx", 1)
		},
		"blob ids changed":     func(f *model.FileDiff) { f.Patch = strings.Replace(f.Patch, "1111111..2222222", "aaaaaaa..bbbbbbb", 1) },
		"context changed":      func(f *model.FileDiff) { f.Patch = strings.ReplaceAll(f.Patch, " keep", " other context") },
		"counters (not input)": func(f *model.FileDiff) { f.Additions, f.Deletions = 9, 9 },
		"sections (derived)":   func(f *model.FileDiff) { f.Sections = []model.DiffSection{{Kind: "code"}} },
	}
	for name, f := range same {
		if got := FileFingerprint(mod(f)); got != base {
			t.Errorf("%s: fingerprint changed", name)
		}
	}
	diff := map[string]func(*model.FileDiff){
		"added line changed":   func(f *model.FileDiff) { f.Patch = strings.Replace(f.Patch, "+select 2", "+select 3", 1) },
		"removed line changed": func(f *model.FileDiff) { f.Patch = strings.Replace(f.Patch, "-select 1", "-select 0", 1) },
		"extra change":         func(f *model.FileDiff) { f.Patch += "@@ -50,1 +50,1 @@\n-a\n+b\n" },
		"whitespace only":      func(f *model.FileDiff) { f.Patch = strings.Replace(f.Patch, "+select 2", "+select  2", 1) },
		"path":                 func(f *model.FileDiff) { f.Path = "y.sql" },
		"status":               func(f *model.FileDiff) { f.Status = "added" },
		"rename source":        func(f *model.FileDiff) { f.OldPath = "z.sql" },
		"mode change": func(f *model.FileDiff) {
			f.Patch = strings.Replace(f.Patch, "index ", "old mode 100644\nnew mode 100755\nindex ", 1)
		},
		"no newline marker": func(f *model.FileDiff) { f.Patch += "\\ No newline at end of file\n" },
	}
	seen := map[string]string{base: "base"}
	for name, f := range diff {
		got := FileFingerprint(mod(f))
		if prev, dup := seen[got]; dup {
			t.Errorf("%s collides with %s", name, prev)
		}
		seen[got] = name
	}
}

func TestFileFingerprintBinary(t *testing.T) {
	a := model.FileDiff{Path: "i.png", Status: "modified", Binary: true, BlobIDs: "aaa..bbb 100644"}
	b := a
	b.BlobIDs = "aaa..ccc 100644"
	if FileFingerprint(a) == FileFingerprint(b) {
		t.Error("binary content change not reflected")
	}
	if FileFingerprint(a) != FileFingerprint(a) {
		t.Error("not deterministic")
	}
}

func byID(r model.Review) map[string]model.Node {
	m := map[string]model.Node{}
	for _, n := range r.Nodes {
		m[n.ID] = n
	}
	return m
}

func hunk(offset, line string) string {
	return "diff --git a/s b/s\nindex 1..2 100644\n--- a/s\n+++ b/s\n@@ -" + offset + ",1 +" + offset + ",1 @@\n-old\n+" + line + "\n"
}

func TestNodeFingerprints(t *testing.T) {
	const p = "pipes/a"
	// raw -> stg (changed) -> mart (impacted); raw -> other (unaffected)
	mk := func(stgPatch, desc string, extra ...model.FileDiff) model.Review {
		bs := pipe(p, "a",
			asset(t, p+"/assets/raw.sql", `{"name":"raw","type":"bq.sql"}`),
			asset(t, p+"/assets/stg.sql", `{"name":"stg","type":"bq.sql","upstreams":[{"type":"asset","value":"raw"}]}`),
			asset(t, p+"/assets/mart.sql", `{"name":"mart","type":"bq.sql","upstreams":[{"type":"asset","value":"stg"}]}`),
			asset(t, p+"/assets/other.sql", `{"name":"other","type":"bq.sql","upstreams":[{"type":"asset","value":"raw"}]}`),
		)
		hs := pipe(p, "a",
			asset(t, p+"/assets/raw.sql", `{"name":"raw","type":"bq.sql"}`),
			asset(t, p+"/assets/stg.sql", `{"name":"stg","type":"bq.sql","description":"`+desc+`","upstreams":[{"type":"asset","value":"raw"}]}`),
			asset(t, p+"/assets/mart.sql", `{"name":"mart","type":"bq.sql","upstreams":[{"type":"asset","value":"stg"}]}`),
			asset(t, p+"/assets/other.sql", `{"name":"other","type":"bq.sql","upstreams":[{"type":"asset","value":"raw"}]}`),
		)
		files := append([]model.FileDiff{{Path: p + "/assets/stg.sql", Status: "modified", Patch: stgPatch}}, extra...)
		return Compute(Input{Base: []bruin.Result{bs}, Head: []bruin.Result{hs}, Files: files})
	}
	r1 := byID(mk(hunk("1", "new"), "d"))
	// same content at other hunk offsets (a later PR head) plus an unrelated extra file
	r2 := byID(mk(hunk("77", "new"), "d", model.FileDiff{Path: "README.md", Status: "modified", Patch: "x"}))
	r3 := byID(mk(hunk("1", "newer"), "d")) // the item's diff changes
	r4 := byID(mk(hunk("1", "new"), "d2"))  // only structured metadata changes

	stg, mart, raw, other := p+"::stg", p+"::mart", p+"::raw", p+"::other"
	if r1[stg].Fingerprint == "" || r1[mart].Fingerprint == "" {
		t.Fatalf("missing fingerprints: %+v", r1)
	}
	if r1[raw].Fingerprint != "" || r1[other].Fingerprint != "" {
		t.Error("unaffected assets must have no fingerprint")
	}
	if r1[stg].Fingerprint != r2[stg].Fingerprint || r1[mart].Fingerprint != r2[mart].Fingerprint {
		t.Error("fingerprints must survive moved hunks and unrelated files")
	}
	if r1[stg].Fingerprint == r3[stg].Fingerprint {
		t.Error("a diff change must change the asset fingerprint")
	}
	if r1[mart].Fingerprint != r3[mart].Fingerprint {
		t.Error("an impacted node depends on the set of changed ancestors only")
	}
	if r1[stg].Fingerprint == r4[stg].Fingerprint {
		t.Error("a metadata change must change the asset fingerprint")
	}
	if f := r1[stg].Files; len(f) != 1 || f[0].Fingerprint == "" {
		t.Errorf("asset files carry fingerprints: %+v", f)
	}
}

func TestImpactedFingerprintTracksAncestorSet(t *testing.T) {
	const p = "pipes/a"
	mk := func(changeB bool) model.Node {
		bdesc := "b"
		files := []model.FileDiff{{Path: p + "/assets/a.sql", Status: "modified", Patch: hunk("1", "x")}}
		if changeB {
			bdesc = "b2"
		}
		bs := pipe(p, "a",
			asset(t, p+"/assets/a.sql", `{"name":"a","type":"bq.sql"}`),
			asset(t, p+"/assets/b.sql", `{"name":"b","type":"bq.sql","description":"b"}`),
			asset(t, p+"/assets/c.sql", `{"name":"c","type":"bq.sql","upstreams":[{"type":"asset","value":"a"},{"type":"asset","value":"b"}]}`),
		)
		hs := pipe(p, "a",
			asset(t, p+"/assets/a.sql", `{"name":"a","type":"bq.sql"}`),
			asset(t, p+"/assets/b.sql", `{"name":"b","type":"bq.sql","description":"`+bdesc+`"}`),
			asset(t, p+"/assets/c.sql", `{"name":"c","type":"bq.sql","upstreams":[{"type":"asset","value":"a"},{"type":"asset","value":"b"}]}`),
		)
		return byID(Compute(Input{Base: []bruin.Result{bs}, Head: []bruin.Result{hs}, Files: files}))[p+"::c"]
	}
	one, two := mk(false), mk(true)
	if !one.Impacted || !two.Impacted {
		t.Fatal("c should be impacted")
	}
	if one.Fingerprint == "" || one.Fingerprint == two.Fingerprint {
		t.Errorf("a new changed ancestor must change the fingerprint: %q vs %q", one.Fingerprint, two.Fingerprint)
	}
}
