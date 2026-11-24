package review

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

// asset builds a parsed asset from a JSON snippet; path is its definition file.
func asset(t *testing.T, path, raw string) bruin.Asset {
	t.Helper()
	var a bruin.Asset
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatalf("bad asset json: %v", err)
	}
	a.DefinitionFile.Path, a.ExecutableFile.Path = path, path
	return a
}

func pipe(dir, name string, assets ...bruin.Asset) bruin.Result {
	return bruin.Result{
		Dir: dir, DefFile: dir + "/pipeline.yml",
		Pipeline: &bruin.Pipeline{Name: name, Assets: assets},
	}
}

func nodes(r model.Review) map[string]model.Node {
	m := map[string]model.Node{}
	for _, n := range r.Nodes {
		m[n.ID] = n
	}
	return m
}

func edges(r model.Review) map[string]model.Status {
	m := map[string]model.Status{}
	for _, e := range r.Edges {
		m[e.ID] = e.Status
	}
	return m
}

func TestComputeStatusesAndImpact(t *testing.T) {
	const p = "pipes/a"
	base := []bruin.Result{pipe(p, "a",
		asset(t, p+"/assets/raw.sql", `{"name":"raw","type":"bq.sql"}`),
		asset(t, p+"/assets/stg.sql", `{"name":"stg","type":"bq.sql","upstreams":[{"type":"asset","value":"raw"}]}`),
		asset(t, p+"/assets/mart.sql", `{"name":"mart","type":"bq.sql","upstreams":[{"type":"asset","value":"stg"}]}`),
		asset(t, p+"/assets/old.sql", `{"name":"old","type":"bq.sql","upstreams":[{"type":"asset","value":"raw"}]}`),
		asset(t, p+"/assets/other.sql", `{"name":"other","type":"bq.sql"}`),
	)}
	head := []bruin.Result{pipe(p, "a",
		asset(t, p+"/assets/raw.sql", `{"name":"raw","type":"bq.sql"}`),
		asset(t, p+"/assets/stg.sql", `{"name":"stg","type":"bq.sql","upstreams":[{"type":"asset","value":"raw"}]}`),
		asset(t, p+"/assets/mart.sql", `{"name":"mart","type":"bq.sql","upstreams":[{"type":"asset","value":"stg"},{"type":"uri","value":"s3://x"}]}`),
		asset(t, p+"/assets/new.sql", `{"name":"new","type":"bq.sql","upstreams":[{"type":"asset","value":"mart"}]}`),
		asset(t, p+"/assets/other.sql", `{"name":"other","type":"bq.sql"}`),
	)}
	files := []model.FileDiff{
		{Path: p + "/assets/stg.sql", Status: "modified", Patch: "diff --git"},
		{Path: p + "/assets/new.sql", Status: "added"},
		{Path: p + "/assets/old.sql", Status: "removed"},
		{Path: "README.md", Status: "modified"},
	}
	r := Compute(Input{Base: base, Head: head, Files: files})

	n := nodes(r)
	wantStatus := map[string]model.Status{
		"raw": model.Unchanged, "stg": model.Modified, "mart": model.Modified,
		"new": model.Added, "old": model.Removed, "other": model.Unchanged,
	}
	for name, st := range wantStatus {
		got := n[p+"::"+name]
		if got.Status != st {
			t.Errorf("%s: status = %s, want %s", name, got.Status, st)
		}
	}
	// raw feeds changed assets but is upstream of them, so not impacted; other is isolated.
	if n[p+"::raw"].Impacted || n[p+"::other"].Impacted {
		t.Error("raw/other must not be impacted")
	}
	if len(n[p+"::stg"].Files) != 1 || n[p+"::stg"].Changes == nil {
		t.Error("stg should carry its file diff and changes")
	}
	if got := n[p+"::mart"].Changes.Upstreams.Added; !reflect.DeepEqual(got, []string{"s3://x"}) {
		t.Errorf("mart upstream added = %v", got)
	}
	ext := n["external::s3://x"]
	if !ext.External || ext.PipelineID != nil || ext.Type != "" {
		t.Errorf("bad external node: %+v", ext)
	}

	e := edges(r)
	wantEdges := map[string]model.Status{
		p + "::raw -> " + p + "::old":         model.Removed,
		p + "::mart -> " + p + "::new":        model.Added,
		"external::s3://x -> " + p + "::mart": model.Added,
		p + "::stg -> " + p + "::mart":        model.Unchanged,
		p + "::raw -> " + p + "::stg":         model.Unchanged,
	}
	for id, st := range wantEdges {
		if e[id] != st {
			t.Errorf("edge %q = %q, want %q", id, e[id], st)
		}
	}

	if r.Summary.Assets != (model.AssetCounts{Added: 1, Removed: 1, Modified: 2}) || r.Summary.FilesChanged != 4 {
		t.Errorf("summary = %+v", r.Summary)
	}
	if len(r.OtherFiles) != 1 || r.OtherFiles[0].Path != "README.md" {
		t.Errorf("otherFiles = %+v", r.OtherFiles)
	}
	if len(r.Pipelines) != 1 || r.Pipelines[0].Status != model.Modified {
		t.Errorf("pipelines = %+v", r.Pipelines)
	}
}

func TestComputeImpactedDownstream(t *testing.T) {
	const p = "p"
	mk := func(extra string) []bruin.Result {
		return []bruin.Result{pipe(p, "p",
			asset(t, p+"/a.sql", `{"name":"a","type":"sql"`+extra+`}`),
			asset(t, p+"/b.sql", `{"name":"b","type":"sql","upstreams":[{"type":"asset","value":"a"}]}`),
			asset(t, p+"/c.sql", `{"name":"c","type":"sql","upstreams":[{"type":"asset","value":"b"}]}`),
		)}
	}
	r := Compute(Input{Base: mk(""), Head: mk(`,"description":"new"`)})
	n := nodes(r)
	if n["p::a"].Status != model.Modified {
		t.Fatalf("a should be modified via metadata: %+v", n["p::a"])
	}
	if !n["p::b"].Impacted || !n["p::c"].Impacted || r.Summary.Assets.Impacted != 2 {
		t.Errorf("b and c should be impacted: %+v", r.Summary)
	}
}

func TestComputeCrossPipelineAndRename(t *testing.T) {
	base := []bruin.Result{
		pipe("old/dir", "shared", asset(t, "old/dir/x.sql", `{"name":"x","type":"sql"}`)),
		pipe("b", "b", asset(t, "b/y.sql", `{"name":"y","type":"sql","upstreams":[{"type":"asset","value":"x"}]}`)),
	}
	head := []bruin.Result{
		pipe("new/dir", "shared", asset(t, "new/dir/x.sql", `{"name":"x","type":"sql"}`)),
		pipe("b", "b", asset(t, "b/y.sql", `{"name":"y","type":"sql","upstreams":[{"type":"asset","value":"x"}]}`)),
	}
	files := []model.FileDiff{{Path: "new/dir/x.sql", OldPath: "old/dir/x.sql", Status: "renamed"}}
	r := Compute(Input{Base: base, Head: head, Files: files})
	n := nodes(r)
	if len(r.Pipelines) != 2 {
		t.Fatalf("renamed pipeline should be matched by name: %+v", r.Pipelines)
	}
	if n["new/dir::x"].Status != model.Modified {
		t.Errorf("x should be modified (renamed file): %+v", n["new/dir::x"])
	}
	if edges(r)["new/dir::x -> b::y"] != model.Unchanged {
		t.Errorf("cross-pipeline edge missing: %+v", r.Edges)
	}
	if !n["b::y"].Impacted {
		t.Error("y should be impacted through cross-pipeline edge")
	}
	if len(r.OtherFiles) != 0 {
		t.Errorf("renamed asset file leaked into otherFiles: %+v", r.OtherFiles)
	}
}

func TestComputePipelineAddedRemovedAndParseErrors(t *testing.T) {
	base := []bruin.Result{
		pipe("gone", "gone", asset(t, "gone/a.sql", `{"name":"a","type":"sql"}`)),
		pipe("bad", "bad", asset(t, "bad/a.sql", `{"name":"a","type":"sql"}`)),
	}
	head := []bruin.Result{
		pipe("fresh", "fresh", asset(t, "fresh/a.sql", `{"name":"a","type":"sql"}`)),
		{Dir: "bad", DefFile: "bad/pipeline.yml", Err: "boom"},
	}
	r := Compute(Input{Base: base, Head: head})
	st := map[string]model.Pipeline{}
	for _, p := range r.Pipelines {
		st[p.ID] = p
	}
	if st["gone"].Status != model.Removed || st["fresh"].Status != model.Added {
		t.Errorf("statuses: %+v", st)
	}
	if st["bad"].ParseErrors == nil || st["bad"].ParseErrors.Head != "boom" || st["bad"].Status != model.Modified {
		t.Errorf("bad pipeline: %+v", st["bad"])
	}
	if nodes(r)["bad::a"].Status != model.Unchanged {
		t.Error("assets of a pipeline that fails to parse on one side must not show as removed")
	}
}

func TestDiffAssets(t *testing.T) {
	before := asset(t, "p/a.sql", `{
	  "id":"1","name":"a","type":"bq.sql","description":"old","tags":["x"],"owner":"",
	  "materialization":{"type":"table","strategy":""},
	  "columns":[
	    {"id":"c1","name":"id","type":"int","checks":[{"id":"k1","name":"not_null","blocking":true}]},
	    {"id":"c2","name":"gone","type":"text","checks":[]},
	    {"id":"c3","name":"same","type":"text","checks":[]}],
	  "custom_checks":[{"id":"q1","name":"rows","query":"select 1","value":1},{"id":"q2","name":"drop","query":"select 2"}],
	  "upstreams":[{"type":"asset","value":"u1"}]}`)
	after := asset(t, "p/a.sql", `{
	  "id":"999","name":"a","type":"bq.sql","description":"new","tags":["x","y"],"owner":null,
	  "materialization":{"type":"table","strategy":"merge"},
	  "columns":[
	    {"id":"z1","name":"id","type":"bigint","checks":[{"id":"z","name":"not_null","blocking":true},{"id":"zz","name":"unique","blocking":true}]},
	    {"id":"z3","name":"same","type":"text","checks":[]},
	    {"id":"z4","name":"fresh","type":"text","description":"d","checks":[{"name":"positive","blocking":false}]}],
	  "custom_checks":[{"id":"w1","name":"rows","query":"select 1","value":2},{"id":"w3","name":"add","query":"select 3"}],
	  "upstreams":[{"type":"asset","value":"u2"}]}`)

	got := diffAssets(before, after)

	wantFields := []model.FieldChange{
		{Field: "description", Before: "old", After: "new"},
		{Field: "materialization.strategy", Before: "", After: "merge"},
		{Field: "tags", Before: []any{"x"}, After: []any{"x", "y"}},
	}
	if !reflect.DeepEqual(got.Fields, wantFields) {
		t.Errorf("fields = %#v", got.Fields)
	}
	wantMod := []model.ColumnChange{{Name: "id", Fields: []model.FieldChange{
		{Field: "type", Before: "int", After: "bigint"},
		{Field: "checks", Before: []string{"not_null"}, After: []string{"not_null", "unique"}},
	}}}
	if !reflect.DeepEqual(got.Columns.Modified, wantMod) {
		t.Errorf("modified columns = %#v", got.Columns.Modified)
	}
	if len(got.Columns.Added) != 1 || got.Columns.Added[0].Name != "fresh" ||
		!reflect.DeepEqual(got.Columns.Added[0].Checks, []string{"positive [non-blocking]"}) {
		t.Errorf("added columns = %#v", got.Columns.Added)
	}
	if len(got.Columns.Removed) != 1 || got.Columns.Removed[0].Name != "gone" {
		t.Errorf("removed columns = %#v", got.Columns.Removed)
	}
	cc := got.CustomChecks
	if !reflect.DeepEqual(cc, model.CheckChanges{Added: []string{"add"}, Removed: []string{"drop"}, Modified: []string{"rows"}}) {
		t.Errorf("custom checks = %#v", cc)
	}
	if !reflect.DeepEqual(got.Upstreams, model.UpstreamChanges{Added: []string{"u2"}, Removed: []string{"u1"}}) {
		t.Errorf("upstreams = %#v", got.Upstreams)
	}
}

func TestDiffAssetsIgnoresNoise(t *testing.T) {
	a := asset(t, "p/a.sql", `{"id":"1","name":"a","owner":"","tags":null,"definition_file":{"path":"/abs/1"}}`)
	b := asset(t, "p/a.sql", `{"id":"2","name":"a","owner":null,"tags":[],"definition_file":{"path":"/abs/2"}}`)
	if hasChanges(diffAssets(a, b)) {
		t.Errorf("expected no changes: %+v", diffAssets(a, b))
	}
}

func TestEmptyArraysNeverNull(t *testing.T) {
	r := Compute(Input{})
	raw, _ := json.Marshal(r)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	for _, k := range []string{"pipelines", "nodes", "edges", "otherFiles"} {
		if _, ok := m[k].([]any); !ok {
			t.Errorf("%s should be [], got %v", k, m[k])
		}
	}
}
