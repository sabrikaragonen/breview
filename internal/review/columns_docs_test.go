package review

import (
	"testing"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

// docFixture builds a graph with a documented upstream `up` and a changed
// asset `mart` whose head columns are given.
func docFixture(status model.Status, baseCols, headCols []*colRec) (*builder, *colGraph, *model.Node) {
	b := &builder{
		nodes: map[string]*model.Node{}, names: map[string][]string{}, edges: map[string]*model.Edge{},
	}
	up := &model.Node{ID: "p::up", Name: "up"}
	mart := &model.Node{ID: "p::mart", Name: "mart", Status: status}
	b.nodes["p::up"], b.nodes["p::mart"] = up, mart
	b.names["up"], b.names["mart"] = []string{"p::up"}, []string{"p::mart"}
	g := &colGraph{nodes: map[string]*colNode{}}
	g.nodes["p::up"] = &colNode{
		id: "p::up", pipelineID: "p", head: side(true,
			rec("amount", "double", "Order amount in EUR"), rec("note", "text", ""), rec("created_at", "timestamp", "when")),
	}
	cn := &colNode{id: "p::mart", pipelineID: "p", head: side(true, headCols...)}
	if baseCols != nil {
		cn.base = side(true, baseCols...)
	}
	g.nodes["p::mart"] = cn
	mart.Columns = diffColumnSides(cn.base, cn.head)
	return b, g, mart
}

func issuesByColumn(n *model.Node) map[string]model.DocIssue {
	out := map[string]model.DocIssue{}
	for _, i := range n.DocIssues {
		out[i.Column] = i
	}
	return out
}

func TestDocIssueRules(t *testing.T) {
	head := []*colRec{
		rec("amount", "double", "", ref("up", "amount")),                   // passthrough of documented upstream
		rec("note", "text", "", ref("up", "note")),                         // passthrough of undocumented upstream
		rec("total", "double", "", ref("up", "amount"), ref("up", "note")), // derived, new
		rec("order_id", "int", ""),                                         // new, obvious name
		rec("documented", "int", "has one"),                                // fine
		{name: "undecl", inferred: "VARCHAR", produced: true, checks: []string{}, sources: []bruin.ColumnRef{ref("up", "note")}},
		{name: "undecl_derived", inferred: "BIGINT", produced: true, checks: []string{}},
	}
	b, g, n := docFixture(model.Added, nil, head)
	b.docIssues(g, n)
	got := issuesByColumn(n)

	amount := got["amount"]
	assert.Equal(t, "info", amount.Severity)
	assert.Equal(t, "Order amount in EUR", amount.Suggestion)
	assert.Contains(t, amount.Reason, "inherits from up.amount")

	assert.Equal(t, "info", got["note"].Severity)
	assert.Equal(t, "", got["note"].Suggestion)
	assert.Contains(t, got["note"].Reason, "undocumented")

	assert.Equal(t, "warning", got["total"].Severity)
	assert.Equal(t, "missing-description", got["total"].Kind)
	assert.Contains(t, got["total"].Reason, "Derived")

	assert.Equal(t, "info", got["order_id"].Severity, "self-explanatory names are info")
	assert.NotContains(t, got, "documented")

	assert.Equal(t, "undeclared", got["undecl"].Kind)
	assert.Equal(t, "VARCHAR", got["undecl"].SuggestedType)
	assert.Equal(t, "warning", got["undecl_derived"].Severity)
	for _, i := range n.DocIssues {
		if i.Severity != "warning" && i.Severity != "info" {
			t.Fatalf("severity %q must be warning or info (never an error)", i.Severity)
		}
	}
	// warnings sort before info
	seenInfo := false
	for _, i := range n.DocIssues {
		if i.Severity == "info" {
			seenInfo = true
		} else if seenInfo {
			t.Fatalf("warning after info: %+v", n.DocIssues)
		}
	}
}

func TestOldUndocumentedDebtIsOnlyCounted(t *testing.T) {
	old := func() []*colRec {
		return []*colRec{rec("legacy", "int", ""), rec("changed", "int", ""), {name: "hidden", produced: true, checks: []string{}}}
	}
	head := old()
	head[1] = rec("changed", "bigint", "") // type changed -> touched
	head = append(head, rec("brand_new", "int", ""))
	b, g, n := docFixture(model.Modified, old(), head)
	b.docIssues(g, n)
	got := issuesByColumn(n)
	assert.NotContains(t, got, "legacy")
	assert.NotContains(t, got, "hidden")
	assert.Contains(t, got, "changed")
	assert.Contains(t, got, "brand_new")
	assert.Equal(t, 2, n.PreExistingUndocumented)
}

func TestDocIssuesSkipUnchangedAndRemovedAssets(t *testing.T) {
	for _, st := range []model.Status{model.Unchanged, model.Removed} {
		b, g, n := docFixture(st, nil, []*colRec{rec("x", "int", "")})
		b.docIssues(g, n)
		assert.Empty(t, n.DocIssues)
	}
}

func TestMissingTypeIsAWarningOnlyForNewDerivedColumns(t *testing.T) {
	b, g, n := docFixture(model.Added, nil, []*colRec{
		{name: "score", desc: "d", declared: true, inferred: "DOUBLE", checks: []string{}, sources: []bruin.ColumnRef{ref("up", "a"), ref("up", "b")}},
		{name: "plain", desc: "d", declared: true, checks: []string{}, sources: []bruin.ColumnRef{ref("up", "plain")}},
	})
	b.docIssues(g, n)
	got := issuesByColumn(n)
	assert.Equal(t, "missing-type", got["score"].Kind)
	assert.Equal(t, "warning", got["score"].Severity)
	assert.Equal(t, "DOUBLE", got["score"].SuggestedType)
	assert.Equal(t, "info", got["plain"].Severity)
}

func TestObviousNames(t *testing.T) {
	for name, want := range map[string]bool{
		"id": true, "ID": true, "created_at": true, "updated_at": true, "user_id": true, "shipped_at": true,
		"order_date": true, "amount": false, "identity": false, "date": false, "valid": false, "total_idx": false,
	} {
		if got := obviousName.MatchString(name); got != want {
			t.Errorf("%q: got %v want %v", name, got, want)
		}
	}
}
