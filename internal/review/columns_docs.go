package review

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/sabrikaragonen/breview/internal/bruin"

	"github.com/sabrikaragonen/breview/internal/model"
)

// obviousName matches column names that explain themselves. Deliberately small:
// id, created_at, updated_at, deleted_at, *_id, *_at, *_date.
var obviousName = regexp.MustCompile(`(?i)^(id|created_at|updated_at|deleted_at|.+_id|.+_at|.+_date)$`)

const maxInheritDepth = 6

func columnLineageInfo(in Input) *model.ColumnLineageInfo {
	parsed := 0
	for _, rs := range [][]bruin.Result{in.ColHead, in.ColBase} {
		for _, r := range rs {
			if r.Pipeline != nil {
				parsed++
			}
		}
	}
	if parsed > 0 {
		return &model.ColumnLineageInfo{Available: true}
	}
	reason := in.ColumnErr
	for _, rs := range [][]bruin.Result{in.ColHead, in.ColBase} {
		for _, r := range rs {
			if reason == "" && r.Err != "" {
				reason = "column lineage failed: " + r.Err
			}
		}
	}
	if reason == "" {
		reason = "bruin returned no column lineage"
	}
	return &model.ColumnLineageInfo{Available: false, Reason: reason}
}

// upstreamDescription follows single-source columns upwards until a documented
// column is found. It returns the description and "asset.column" it came from.
func (b *builder) upstreamDescription(g *colGraph, pipelineID, table, col string, depth int) (desc, ref string) {
	if depth > maxInheritDepth {
		return "", ""
	}
	id, ok := b.lookupNode(pipelineID, table)
	if !ok {
		return "", ""
	}
	cn := g.nodes[id]
	if cn == nil || cn.head == nil {
		return "", ""
	}
	r := cn.head.idx[lower(col)]
	if r == nil {
		return "", ""
	}
	if r.declared && r.desc != "" {
		return r.desc, b.nodes[id].Name + "." + r.name
	}
	if len(r.sources) == 1 {
		return b.upstreamDescription(g, cn.pipelineID, r.sources[0].Table, r.sources[0].Column, depth+1)
	}
	return "", ""
}

// docIssues adds advisory documentation findings to added and modified assets.
// Columns that were already undocumented on the base side and did not change
// are only counted (PreExistingUndocumented), never flagged.
func (b *builder) docIssues(g *colGraph, n *model.Node) {
	if n.External || (n.Status != model.Added && n.Status != model.Modified) {
		return
	}
	cn := g.nodes[n.ID]
	for _, c := range n.Columns {
		if c.Status == "removed" {
			continue
		}
		undocumented := !c.Declared || c.Description == ""
		fresh := c.Status == "added" || c.Status == "modified"
		if !fresh {
			if undocumented {
				n.PreExistingUndocumented++
			}
			continue
		}
		if undocumented {
			n.DocIssues = append(n.DocIssues, b.descriptionIssue(g, cn, c))
		}
		if c.Declared && c.Type == "" {
			sev := "info"
			if c.Status == "added" && !isPassthrough(c) && !obviousName.MatchString(c.Name) {
				sev = "warning"
			}
			issue := model.DocIssue{Column: c.Name, Kind: "missing-type", Severity: sev, Reason: "Column has no type."}
			if c.InferredType != "" {
				issue.SuggestedType = c.InferredType
				issue.Reason += fmt.Sprintf(" bruin inferred %s from the query (a guess, verify it).", c.InferredType)
			}
			n.DocIssues = append(n.DocIssues, issue)
		}
	}
	sort.SliceStable(n.DocIssues, func(i, j int) bool {
		return n.DocIssues[i].Severity == "warning" && n.DocIssues[j].Severity != "warning"
	})
}

func isPassthrough(c model.ColumnView) bool { return c.Passthrough != nil && *c.Passthrough }

func (b *builder) descriptionIssue(g *colGraph, cn *colNode, c model.ColumnView) model.DocIssue {
	kind, lead := "missing-description", "Column has no description."
	if !c.Declared {
		kind, lead = "undeclared", "Produced by the query but missing from the columns: block."
	}
	issue := model.DocIssue{Column: c.Name, Kind: kind, SuggestedType: ""}
	if !c.Declared && c.InferredType != "" {
		issue.SuggestedType = c.InferredType
	}
	switch {
	case isPassthrough(c):
		src := c.Sources[0]
		desc, ref := b.upstreamDescription(g, cn.pipelineID, src.Asset, src.Column, 0)
		issue.Severity = "info"
		if desc != "" {
			issue.Reason = fmt.Sprintf("%s Passes through %s.%s; inherits from %s.", lead, src.Asset, src.Column, ref)
			issue.Suggestion = desc
		} else {
			issue.Reason = fmt.Sprintf("%s Passes through %s.%s, which is undocumented too.", lead, src.Asset, src.Column)
		}
	default:
		issue.Severity = "warning"
		what := "New column"
		if c.Status == "modified" {
			what = "Changed column"
		}
		if c.Passthrough != nil {
			what = "Derived column"
			if c.Status == "modified" {
				what = "Changed derived column"
			}
		}
		issue.Reason = fmt.Sprintf("%s: %s", what, lead)
		if obviousName.MatchString(c.Name) {
			issue.Severity = "info"
			issue.Reason += " The name is self-explanatory, a short description is still useful."
		}
	}
	return issue
}
