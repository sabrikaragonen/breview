package review

import (
	"encoding/json"
	"fmt"
	"sort"

	"github.com/sabrikaragonen/breview/internal/model"
)

// columnFingerprintParts is what the column review adds to a node's
// fingerprint: things a reviewer must re-check that the file diff and the
// structured asset changes do not capture. Column lineage comes from the whole
// pipeline, so an unchanged asset can become "breaking" when an upstream column
// disappears, and a changed asset's produced columns move without a metadata
// change. It returns nil when the node has no column review data, so reviews
// without it keep their fingerprints.
func columnFingerprintParts(rev *model.Review, n *model.Node) []string {
	var parts []string
	for _, c := range n.Columns {
		if c.Status == "unchanged" {
			continue
		}
		ch, _ := json.Marshal(c.Changes)
		parts = append(parts, fmt.Sprintf("col %s %s %s", c.Name, c.Status, ch))
	}
	if n.Breaking != nil {
		var rs []string
		for _, r := range n.Breaking.Reasons {
			rs = append(rs, fmt.Sprintf("%s.%s %s", r.FromNodeID, r.Column, r.Change))
		}
		sort.Strings(rs)
		for _, r := range rs {
			parts = append(parts, "breaking "+r)
		}
	}
	if n.ImpactLevel != "" {
		parts = append(parts, "impact "+n.ImpactLevel)
	}
	for _, i := range n.DocIssues {
		parts = append(parts, fmt.Sprintf("doc %s %s %s", i.Column, i.Kind, i.Severity))
	}
	var own []string
	for _, i := range rev.ColumnImpacts {
		if i.NodeID != n.ID {
			continue
		}
		ids := make([]string, 0, len(i.Affected))
		for _, a := range i.Affected {
			ids = append(ids, a.NodeID)
		}
		sort.Strings(ids)
		own = append(own, fmt.Sprintf("%s %s %v", i.Column, i.Change, ids))
	}
	sort.Strings(own)
	for _, o := range own {
		parts = append(parts, "impacts "+o)
	}
	return parts
}
