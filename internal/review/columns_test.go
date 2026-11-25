package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

func loadPipeline(t *testing.T, name string) *bruin.Pipeline {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "columns", name))
	require.NoError(t, err)
	var p bruin.Pipeline
	require.NoError(t, json.Unmarshal(raw, &p))
	return &p
}

func result(p *bruin.Pipeline) []bruin.Result {
	return []bruin.Result{{Dir: "p", DefFile: "p/pipeline.yml", Pipeline: p}}
}

// capturedReview runs Compute on real `bruin internal parse-pipeline [-c]`
// output captured for a base and a head version of a small DuckDB pipeline.
func capturedReview(t *testing.T) model.Review {
	t.Helper()
	return Compute(Input{
		Base: result(loadPipeline(t, "base.plain.json")), Head: result(loadPipeline(t, "head.plain.json")),
		ColBase: result(loadPipeline(t, "base.col.json")), ColHead: result(loadPipeline(t, "head.col.json")),
		Files: []model.FileDiff{{Path: "p/assets/raw.src.sql", Status: "modified"}},
	})
}

func colNodeOf(rev model.Review, name string) model.Node {
	for _, n := range rev.Nodes {
		if n.Name == name {
			return n
		}
	}
	panic("no node " + name)
}

func colStatuses(n model.Node) map[string]string {
	out := map[string]string{}
	for _, c := range n.Columns {
		out[c.Name] = c.Status
	}
	return out
}

func TestCapturedLineageColumnDiff(t *testing.T) {
	rev := capturedReview(t)
	require.NotNil(t, rev.ColumnLineage)
	assert.True(t, rev.ColumnLineage.Available)
	src := colNodeOf(rev, "raw.src")
	assert.Equal(t, "known", src.ColumnLineage)
	assert.Equal(t, map[string]string{
		"id": "modified", "amount": "removed", "status": "removed", "extra": "unchanged",
		"state": "added", "fresh": "added",
	}, colStatuses(src))
	for _, c := range src.Columns {
		if c.Name == "id" {
			assert.Equal(t, []model.ColumnFieldChange{{Field: "type", Before: "integer", After: "varchar"}}, c.Changes)
		}
		if c.Name == "extra" {
			// produced by the query, never declared; the type is bruin's guess
			assert.False(t, c.Declared)
			assert.Equal(t, "VARCHAR", c.InferredType)
			assert.Empty(t, c.Type)
		}
	}
}

func affectedMap(imp model.ColumnImpact) map[string]model.ColumnAffected {
	out := map[string]model.ColumnAffected{}
	for _, a := range imp.Affected {
		out[strings.TrimPrefix(a.NodeID, "p::")] = a
	}
	return out
}

func TestCapturedLineageImpacts(t *testing.T) {
	rev := capturedReview(t)
	byCol := map[string]model.ColumnImpact{}
	for _, i := range rev.ColumnImpacts {
		assert.Equal(t, "p::raw.src", i.NodeID)
		byCol[i.Column] = i
	}
	require.Len(t, byCol, 3, "amount, status removed; id type-changed")

	amount := affectedMap(byCol["amount"])
	assert.Equal(t, "removed", byCol["amount"].Change)
	// Head lineage of the consumers is empty (their queries no longer resolve),
	// so the base side of unchanged consumers supplies the chain.
	assert.Equal(t, model.ColumnAffected{NodeID: "p::mart.renamed", Columns: []string{"total"}, Direct: true}, amount["mart.renamed"])
	assert.Equal(t, model.ColumnAffected{NodeID: "p::mart.deep", Columns: []string{"t2", "total"}, Direct: false}, amount["mart.deep"])
	assert.Equal(t, []string{"val"}, amount["mart.jinja"].Columns)
	assert.Equal(t, []string{"amount"}, amount["mart.star"].Columns)
	assert.Equal(t, []string{"amount", "double_amount"}, amount["mart.star_except"].Columns)

	status := affectedMap(byCol["status"])
	assert.Contains(t, status, "mart.renamed")
	assert.NotContains(t, status, "mart.jinja", "does not use status")

	assert.Equal(t, "type-changed", byCol["id"].Change)
	assert.Equal(t, "integer", byCol["id"].Before)
	assert.Equal(t, "varchar", byCol["id"].After)
	assert.Contains(t, affectedMap(byCol["id"]), "mart.deep")

	deep := colNodeOf(rev, "mart.deep")
	assert.Equal(t, model.ImpactColumn, deep.ImpactLevel)
	require.NotNil(t, deep.Breaking)
	assert.NotEmpty(t, deep.Breaking.Reasons)
}

func TestNoColumnUseDetectedAndUnknown(t *testing.T) {
	base, head := loadPipeline(t, "base.plain.json"), loadPipeline(t, "head.plain.json")
	cb, ch := loadPipeline(t, "base.col.json"), loadPipeline(t, "head.col.json")
	// Only `extra` is dropped from raw.src: nothing consumes it. Drop mart.jinja's
	// lineage on both sides to make it "unknown".
	for _, p := range []*bruin.Pipeline{base, head, cb, ch} {
		for i := range p.Assets {
			if p.Assets[i].Name == "mart.jinja" {
				p.Assets[i].Raw["columns"] = nil
				p.Assets[i].Raw["upstreams"] = []any{map[string]any{"type": "asset", "value": "raw.src"}}
			}
		}
	}
	rev := Compute(Input{
		Base: result(base), Head: result(head), ColBase: result(cb), ColHead: result(ch),
		Files: []model.FileDiff{{Path: "p/assets/raw.src.sql", Status: "modified"}},
	})
	assert.Equal(t, model.ImpactUnknown, colNodeOf(rev, "mart.jinja").ImpactLevel)
	for _, imp := range rev.ColumnImpacts {
		assert.Contains(t, imp.Unverified, "p::mart.jinja")
	}
	assert.Equal(t, model.ImpactColumn, colNodeOf(rev, "mart.star").ImpactLevel)
}

func TestLineageUnavailableDegradesToDeclared(t *testing.T) {
	rev := Compute(Input{
		Base: result(loadPipeline(t, "base.plain.json")), Head: result(loadPipeline(t, "head.plain.json")),
		ColumnErr: "bruin too old",
		Files:     []model.FileDiff{{Path: "p/assets/raw.src.sql", Status: "modified"}},
	})
	assert.False(t, rev.ColumnLineage.Available)
	assert.Equal(t, "bruin too old", rev.ColumnLineage.Reason)
	src := colNodeOf(rev, "raw.src")
	assert.Equal(t, "unknown", src.ColumnLineage)
	// Only declared columns are compared; `extra` (lineage-only) does not appear.
	assert.Equal(t, map[string]string{"id": "modified", "amount": "removed", "status": "removed", "state": "added", "fresh": "added"}, colStatuses(src))
	require.Len(t, rev.ColumnImpacts, 3)
	for _, imp := range rev.ColumnImpacts {
		assert.Empty(t, imp.Affected, "no lineage, no downstream usage claims")
		assert.Contains(t, imp.Unverified, "p::mart.deep")
	}
	assert.Equal(t, model.ImpactUnknown, colNodeOf(rev, "mart.deep").ImpactLevel)
	assert.Nil(t, colNodeOf(rev, "mart.deep").Breaking)
}

func TestDuckDBLineageFixtureDecodes(t *testing.T) {
	// Captured from templates/duckdb-lineage of the public bruin repo.
	p := loadPipeline(t, "duckdb-lineage.col.json")
	var people *bruin.Asset
	for i := range p.Assets {
		if p.Assets[i].Name == "people" {
			people = &p.Assets[i]
		}
	}
	require.NotNil(t, people)
	cols := people.ColumnLineage()
	require.Len(t, cols, 4)
	byName := map[string]bruin.LineageColumn{}
	for _, c := range cols {
		byName[c.Name] = c
	}
	assert.Equal(t, []bruin.ColumnRef{{Table: "users", Column: "last_name"}}, byName["last_name"].Sources)
	// bruin copied the description from the upstream users asset: not people's own.
	assert.Equal(t, "Just a last name", byName["last_name"].Description)
	assert.Equal(t, map[string][]string{"users": {"created_at", "id", "last_name", "name"}}, people.UsedColumns())

	side := buildSide(&bruin.Asset{Name: "people", Type: "duckdb.sql", Raw: map[string]any{}}, people)
	assert.True(t, side.known)
	for _, r := range side.cols {
		assert.False(t, r.declared)
		assert.True(t, r.produced)
		assert.Empty(t, r.desc, "inherited descriptions must not count as declared")
	}
}

func rec(name, typ, desc string, srcs ...bruin.ColumnRef) *colRec {
	return &colRec{name: name, typ: typ, desc: desc, declared: true, produced: len(srcs) > 0, sources: srcs, checks: []string{}}
}

func side(known bool, recs ...*colRec) *colSide {
	s := &colSide{idx: map[string]*colRec{}, used: map[string]map[string]bool{}, known: known}
	for _, r := range recs {
		s.cols = append(s.cols, r)
		s.idx[lower(r.name)] = r
	}
	return s
}

func ref(t, c string) bruin.ColumnRef { return bruin.ColumnRef{Table: t, Column: c} }

func TestDiffSides(t *testing.T) {
	cases := []struct {
		name       string
		base, head *colSide
		want       map[string]string
	}{
		{"added asset", nil, side(false, rec("a", "int", "")), map[string]string{"a": "added"}},
		{"removed asset", side(false, rec("a", "int", "")), nil, map[string]string{"a": "removed"}},
		{"type change", side(false, rec("a", "int", "")), side(false, rec("a", "text", "")), map[string]string{"a": "modified"}},
		{"case-insensitive match", side(false, rec("sku", "int", "d")), side(false, rec("SKU", "INT", "d")), map[string]string{"SKU": "unchanged"}},
		{
			"lineage on one side only compares declared columns",
			side(true, rec("a", "", ""), &colRec{name: "p", produced: true}),
			side(false, rec("a", "", "")),
			map[string]string{"a": "unchanged"},
		},
		{
			"sources change is a modification when both sides know lineage",
			side(true, rec("a", "", "", ref("t", "x"))), side(true, rec("a", "", "", ref("t", "y"))),
			map[string]string{"a": "modified"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := map[string]string{}
			for _, v := range diffColumnSides(c.base, c.head) {
				got[v.Name] = v.Status
			}
			assert.Equal(t, c.want, got)
		})
	}
}

func TestDetectRenames(t *testing.T) {
	mk := func(name, status, typ, desc string, srcs ...model.ColumnSource) model.ColumnView {
		return model.ColumnView{Name: name, Status: status, Type: typ, Description: desc, Sources: srcs}
	}
	src := func(a, c string) model.ColumnSource { return model.ColumnSource{Asset: a, Column: c} }
	cases := []struct {
		name  string
		views []model.ColumnView
		want  []renamePair
	}{
		{"same sources", []model.ColumnView{mk("amount", "removed", "", "", src("t", "amount")), mk("revenue", "added", "", "", src("T", "Amount"))}, []renamePair{{"amount", "revenue"}}},
		{"different sources", []model.ColumnView{mk("a", "removed", "", "", src("t", "a")), mk("b", "added", "", "", src("t", "b"))}, nil},
		{"incompatible types", []model.ColumnView{mk("a", "removed", "int", "", src("t", "a")), mk("b", "added", "text", "", src("t", "a"))}, nil},
		{"ambiguous: two added with same sources", []model.ColumnView{mk("a", "removed", "", "", src("t", "a")), mk("b", "added", "", "", src("t", "a")), mk("c", "added", "", "", src("t", "a"))}, nil},
		{"declared only: same type and description", []model.ColumnView{mk("a", "removed", "int", "the count"), mk("b", "added", "int", "the count")}, []renamePair{{"a", "b"}}},
		{"declared only: no description is not enough", []model.ColumnView{mk("a", "removed", "int", ""), mk("b", "added", "int", "")}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, detectRenames(c.views))
		})
	}
}

func TestRenameImpactIsProbable(t *testing.T) {
	g := &colGraph{nodes: map[string]*colNode{}, down: map[string]map[string]bool{}, uses: map[string]map[string]bool{}, name: map[string]string{}}
	g.addDown(ckey("a", "amount"), ckey("b", "amount"))
	g.name[ckey("b", "amount")] = "amount"
	b := &builder{}
	n := &model.Node{ID: "a", Columns: []model.ColumnView{
		{Name: "amount", Status: "removed", Sources: []model.ColumnSource{{Asset: "raw", Column: "amount"}}},
		{Name: "revenue", Status: "added", Sources: []model.ColumnSource{{Asset: "raw", Column: "amount"}}},
	}}
	got := b.columnImpacts(g, n)
	require.Len(t, got, 1)
	assert.Equal(t, "renamed", got[0].Change)
	assert.True(t, got[0].Probable)
	assert.Equal(t, "revenue", got[0].After)
	assert.Equal(t, "b", got[0].Affected[0].NodeID)
}

func TestAffectedGuardsCyclesAndSkipsSelf(t *testing.T) {
	g := &colGraph{down: map[string]map[string]bool{}, uses: map[string]map[string]bool{}, name: map[string]string{}}
	link := func(from, fc, to, tc string) {
		g.addDown(ckey(from, fc), ckey(to, tc))
		g.name[ckey(to, tc)] = tc
	}
	link("a", "x", "b", "y")
	link("b", "y", "c", "z")
	link("c", "z", "b", "y") // cycle b <-> c
	link("c", "z", "a", "x") // back to the changed asset
	g.addUse(ckey("b", "y"), "d")
	got := g.affected("a", "x")
	ids := []string{}
	for _, a := range got {
		ids = append(ids, a.NodeID)
	}
	sort.Strings(ids)
	assert.Equal(t, []string{"b", "c", "d"}, ids)
	assert.True(t, got[0].Direct)
	assert.Equal(t, "b", got[0].NodeID)
	for _, a := range got {
		if a.NodeID == "d" {
			assert.False(t, a.Direct, "d only reads b.y, which is itself downstream")
			assert.Empty(t, a.Columns)
		}
	}
}

func TestDirectUsageWithoutOutputColumn(t *testing.T) {
	g := &colGraph{down: map[string]map[string]bool{}, uses: map[string]map[string]bool{}, name: map[string]string{}}
	g.addUse(ckey("a", "status"), "b") // `where status = 'x'`
	got := g.affected("a", "status")
	require.Len(t, got, 1)
	assert.Equal(t, model.ColumnAffected{NodeID: "b", Columns: []string{}, Direct: true}, got[0])
}

func fingerprintOf(rev model.Review, name string) string { return colNodeOf(rev, name).Fingerprint }

// An impacted asset that nothing in the PR touches becomes "breaking" when an
// upstream column disappears: its fingerprint must change, so it reads as updated.
func TestImpactedNodeFingerprintChangesWhenItBecomesBreaking(t *testing.T) {
	// same source SQL on both sides: raw.src keeps `amount`, consumers are untouched
	base, head := loadPipeline(t, "base.plain.json"), loadPipeline(t, "base.plain.json")
	cb, ch := loadPipeline(t, "base.col.json"), loadPipeline(t, "base.col.json")
	// the "before" review: raw.src changed (a description), nothing removed
	for i := range head.Assets {
		if head.Assets[i].Name == "raw.src" {
			head.Assets[i].Description = "touched"
			head.Assets[i].Raw["description"] = "touched"
		}
	}
	files := []model.FileDiff{{Path: "p/assets/raw.src.sql", Status: "modified", Patch: "@@\n-a\n+b\n"}}
	r1 := Compute(Input{Base: result(base), Head: result(head), ColBase: result(cb), ColHead: result(ch), Files: files})
	// the "after" review: the real head, where raw.src lost `amount`
	r2 := capturedReview(t)
	for _, name := range []string{"mart.deep", "mart.star"} {
		colNodeOf(r1, name) // exists
		if colNodeOf(r1, name).Breaking != nil {
			t.Fatalf("%s must not be breaking before", name)
		}
		if colNodeOf(r2, name).Breaking == nil {
			t.Fatalf("%s must be breaking after", name)
		}
		if fingerprintOf(r1, name) == "" || fingerprintOf(r1, name) == fingerprintOf(r2, name) {
			t.Errorf("%s: fingerprint unchanged though it became breaking", name)
		}
	}
	// and it is deterministic
	if fingerprintOf(capturedReview(t), "mart.deep") != fingerprintOf(r2, "mart.deep") {
		t.Error("fingerprint is not deterministic")
	}
}

func TestFingerprintUnchangedWithoutColumnData(t *testing.T) {
	rev := model.Review{}
	n := &model.Node{ID: "x"}
	if parts := columnFingerprintParts(&rev, n); parts != nil {
		t.Errorf("no column data must add nothing, got %v", parts)
	}
}
