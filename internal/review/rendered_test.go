package review

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/render"
)

func TestRenderCausesRule(t *testing.T) {
	asset := func(name, file string) bruin.Asset {
		return bruin.Asset{Name: name, Type: "bq.sql", DefinitionFile: struct {
			Path string `json:"path"`
		}{file}, ExecutableFile: struct {
			Path string `json:"path"`
		}{file}}
	}
	a := asset("a", "p/assets/a.sql")
	res := &bruin.Result{Dir: "p", Pipeline: &bruin.Pipeline{Assets: []bruin.Asset{a}}}
	p := pair{id: "p", base: res, head: res}
	aps := pairAssets(res, res)

	files := func(paths ...string) (out []model.FileDiff) {
		for _, f := range paths {
			out = append(out, model.FileDiff{Path: f, Status: "modified"})
		}
		return out
	}
	tests := []struct {
		name  string
		files []model.FileDiff
		want  []string
	}{
		{"asset file only", files("p/assets/a.sql"), nil},
		{"macro", files("p/macros/dates.sql", "p/assets/a.sql"), []string{"p/macros/dates.sql"}},
		{"pipeline.yml and readme", files("p/pipeline.yml", "p/README.md"), []string{"p/pipeline.yml"}},
		{"other pipeline", files("q/macros/x.sql", "q/pipeline.yml"), nil},
		{"root config", files(".bruin.yml", "glossary.yml"), []string{".bruin.yml", "glossary.yml"}},
		{"included sql", files("p/assets/shared/cols.sql"), []string{"p/assets/shared/cols.sql"}},
	}
	for _, tt := range tests {
		if got := renderCauses(tt.files, p, aps); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestIsRenderedOnly(t *testing.T) {
	tests := []struct {
		name   string
		status model.Status
		r      *model.Rendered
		want   bool
	}{
		{"nil", model.Unchanged, nil, false},
		{"unchanged, rendered changed", model.Unchanged, &model.Rendered{Status: model.RenderedChanged}, true},
		{"modified, rendered changed", model.Modified, &model.Rendered{Status: model.RenderedChanged, SourceChanged: true}, false},
		{"unchanged, same", model.Unchanged, &model.Rendered{Status: model.RenderedSame}, false},
		{"unchanged, newly broken", model.Unchanged, &model.Rendered{Status: model.RenderedError, Error: &model.RenderError{Head: "boom"}}, true},
		{"unchanged, broken both sides alike", model.Unchanged, &model.Rendered{Status: model.RenderedError, Error: &model.RenderError{Base: "x", Head: "x"}}, false},
		{"unchanged, skipped", model.Unchanged, &model.Rendered{Status: model.RenderedSkipped}, false},
	}
	for _, tt := range tests {
		if got := IsRenderedOnly(tt.status, tt.r); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

func TestApplyRenderedIntegratesWithImpacted(t *testing.T) {
	pid := "p"
	mk := func(id string, st model.Status) model.Node {
		return model.Node{ID: id, Name: id, PipelineID: &pid, Status: st, Files: []model.FileDiff{}}
	}
	// a (unchanged, rendered changed) -> b -> c, and d (modified) -> c; e is unrelated.
	rev := model.Review{
		Nodes: []model.Node{mk("a", model.Unchanged), mk("b", model.Unchanged), mk("c", model.Unchanged), mk("d", model.Modified), mk("e", model.Unchanged)},
		Edges: []model.Edge{{Source: "a", Target: "b"}, {Source: "b", Target: "c"}, {Source: "d", Target: "c"}},
	}
	rev.Nodes[2].Impacted = true // c was impacted by d already
	rev.Summary.Assets = model.AssetCounts{Modified: 1, Impacted: 1}

	ApplyRendered(&rev, map[string]*model.Rendered{
		"a": {Status: model.RenderedChanged, Patch: "x"},
		"d": {Status: model.RenderedChanged, SourceChanged: true},
	})
	byID := map[string]model.Node{}
	for _, n := range rev.Nodes {
		byID[n.ID] = n
	}
	if !byID["a"].RenderedOnly || byID["a"].Impacted || byID["a"].Status != model.Unchanged {
		t.Errorf("a = %+v", byID["a"])
	}
	if byID["d"].RenderedOnly || byID["d"].Rendered == nil {
		t.Errorf("d = %+v", byID["d"])
	}
	if !byID["b"].Impacted || !byID["c"].Impacted || byID["e"].Impacted {
		t.Errorf("impacted: b=%v c=%v e=%v", byID["b"].Impacted, byID["c"].Impacted, byID["e"].Impacted)
	}
	if got := rev.Summary.Assets; got.RenderedOnly != 1 || got.Impacted != 2 || got.Modified != 1 {
		t.Errorf("summary = %+v", got)
	}
}

func TestAssembleRendered(t *testing.T) {
	node := func(id string, st model.Status) *model.Node { return &model.Node{ID: id, Status: st} }
	nr := func(id string, st model.Status, sides [2]bool) *nodeRender {
		return &nodeRender{node: node(id, st), path: id + ".sql", sourceChanged: st != model.Unchanged, hasSide: sides}
	}
	ok := func(s string) renderOut { return renderOut{text: s} }
	key := jobKey
	pl := planned{nodes: []*nodeRender{
		nr("same", model.Unchanged, [2]bool{true, true}),
		nr("diff", model.Unchanged, [2]bool{true, true}),
		nr("added", model.Added, [2]bool{false, true}),
		nr("broken", model.Modified, [2]bool{true, true}),
		nr("alike", model.Unchanged, [2]bool{true, true}),
		nr("modsame", model.Modified, [2]bool{true, true}),
	}}
	res := map[string]renderOut{
		key("same", 0, render.Query): ok("select 1"), key("same", 1, render.Query): ok("select 1"),
		key("diff", 0, render.Query): ok("select 1"), key("diff", 1, render.Query): ok("select 2"),
		key("diff", 0, render.Statement): ok("CREATE select 1"), key("diff", 1, render.Statement): ok("CREATE select 2"),
		key("added", 1, render.Query):  ok("select 9"),
		key("broken", 0, render.Query): ok("select 1"), key("broken", 1, render.Query): {err: errors.New("bad jinja")},
		key("alike", 0, render.Query): {err: errors.New("x")}, key("alike", 1, render.Query): {err: errors.New("x")},
		key("modsame", 0, render.Query): ok("select 1"), key("modsame", 1, render.Query): ok("select 1"),
	}
	out := assembleRendered(pl, res)
	if _, has := out["same"]; has {
		t.Error("unchanged + same should be left out")
	}
	if _, has := out["alike"]; has {
		t.Error("unchanged asset failing identically should be left out")
	}
	if d := out["diff"]; d == nil || d.Status != model.RenderedChanged || d.Additions != 1 || d.Statement == nil || d.Statement.Status != model.RenderedChanged || d.StartDate != render.StartDate {
		t.Errorf("diff = %+v", d)
	}
	if a := out["added"]; a == nil || a.Status != model.RenderedChanged || a.Deletions != 0 || a.Additions != 1 {
		t.Errorf("added = %+v", a)
	}
	if b := out["broken"]; b == nil || b.Status != model.RenderedError || b.Error.Head != "bad jinja" || b.Error.Base != "" {
		t.Errorf("broken = %+v", b)
	}
	if m := out["modsame"]; m == nil || m.Status != model.RenderedSame || m.Patch != "" {
		t.Errorf("modsame = %+v", m)
	}
}

func TestPlanRenderLimitsStatementForManyUnchangedAssets(t *testing.T) {
	mkAsset := func(i int) bruin.Asset {
		name := "a" + string(rune('A'+i/26)) + string(rune('a'+i%26))
		var a bruin.Asset
		a.Name, a.Type = name, "bq.sql"
		a.DefinitionFile.Path = "p/assets/" + name + ".sql"
		a.ExecutableFile.Path = a.DefinitionFile.Path
		return a
	}
	build := func(n int) planned {
		var assets []bruin.Asset
		var nodes []model.Node
		pid := "p"
		for i := 0; i < n; i++ {
			a := mkAsset(i)
			assets = append(assets, a)
			nodes = append(nodes, model.Node{ID: "p::" + a.Name, Name: a.Name, PipelineID: &pid, Status: model.Unchanged, Path: a.DefinitionFile.Path})
		}
		res := []bruin.Result{{Dir: "p", DefFile: "p/pipeline.yml", Pipeline: &bruin.Pipeline{Assets: assets}}}
		files := []model.FileDiff{{Path: "p/macros/m.sql", Status: "modified"}}
		return planRender(model.Review{Nodes: nodes}, res, res, files, [2]string{"/b", "/h"}, RenderOptions{Statement: true})
	}
	count := func(pl planned, m render.Mode) (n int) {
		for _, j := range pl.jobs {
			if j.mode == m {
				n++
			}
		}
		return n
	}
	small := build(maxUnchangedStatement)
	if len(small.nodes) != maxUnchangedStatement || count(small, render.Query) != 2*maxUnchangedStatement || count(small, render.Statement) != 2*maxUnchangedStatement {
		t.Errorf("small pipeline: %d nodes, %d query jobs, %d statement jobs", len(small.nodes), count(small, render.Query), count(small, render.Statement))
	}
	big := build(maxUnchangedStatement + 1)
	if count(big, render.Query) != 2*(maxUnchangedStatement+1) || count(big, render.Statement) != 0 {
		t.Errorf("big pipeline: %d query jobs, %d statement jobs", count(big, render.Query), count(big, render.Statement))
	}
}

func TestRenderedFingerprints(t *testing.T) {
	pid := "p"
	build := func(patch string) model.Review {
		rev := model.Review{
			Nodes: []model.Node{
				{ID: "a", Name: "a", PipelineID: &pid, Status: model.Unchanged, Files: []model.FileDiff{}},
				{ID: "b", Name: "b", PipelineID: &pid, Status: model.Unchanged, Files: []model.FileDiff{}},
			},
			Edges: []model.Edge{{Source: "a", Target: "b"}},
		}
		ApplyRendered(&rev, map[string]*model.Rendered{"a": {Status: model.RenderedChanged, Patch: patch}})
		return rev
	}
	p1 := "diff --git a/a.sql b/a.sql\n--- a/a.sql\n+++ b/a.sql\n@@ -1 +1 @@\n-select 1\n+select 2\n"
	r1, r1b, r2 := build(p1), build(p1), build(p1+"@@ -9 +9 @@\n-x\n+y\n")
	if r1.Nodes[0].Fingerprint == "" || r1.Nodes[1].Fingerprint == "" {
		t.Fatalf("rendered-only and impacted nodes need fingerprints: %q %q", r1.Nodes[0].Fingerprint, r1.Nodes[1].Fingerprint)
	}
	if r1.Nodes[0].Fingerprint != r1b.Nodes[0].Fingerprint {
		t.Error("fingerprint must be deterministic")
	}
	if r1.Nodes[0].Fingerprint == r2.Nodes[0].Fingerprint {
		t.Error("a different rendered patch must change the fingerprint of the rendered-only node")
	}
}
