package review

import (
	"sort"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

// colNode is the column state of one graph node.
type colNode struct {
	id         string
	pipelineID string
	status     model.Status
	base, head *colSide
}

// colGraph is the column-level lineage over all nodes of the review.
type colGraph struct {
	nodes map[string]*colNode
	// down: "node\x00col" -> downstream "node\x00col" set.
	down map[string]map[string]bool
	// uses: "node\x00col" -> nodes that reference the column without producing a column from it.
	uses map[string]map[string]bool
	name map[string]string // key -> display column name
}

// lineageKnown: for changed assets the head side decides; an unchanged
// (impacted) asset may have lost its head lineage because an upstream column
// vanished, so its base side counts too.
func (cn *colNode) lineageKnown() bool {
	switch {
	case cn.head != nil && cn.head.known:
		return true
	case cn.status == model.Unchanged || cn.head == nil:
		return cn.base != nil && cn.base.known
	}
	return false
}

func ckey(node, col string) string { return node + "\x00" + lower(col) }

func splitKey(k string) (node, col string) {
	for i := 0; i < len(k); i++ {
		if k[i] == 0 {
			return k[:i], k[i+1:]
		}
	}
	return k, ""
}

func colIndex(results []bruin.Result) map[string]map[string]*bruin.Asset {
	out := map[string]map[string]*bruin.Asset{}
	for _, r := range results {
		if r.Pipeline == nil {
			continue
		}
		m := map[string]*bruin.Asset{}
		for i := range r.Pipeline.Assets {
			a := &r.Pipeline.Assets[i]
			if _, dup := m[a.Name]; !dup {
				m[a.Name] = a
			}
		}
		out[r.Dir] = m
	}
	return out
}

func lookupColAsset(idx map[string]map[string]*bruin.Asset, r *bruin.Result, name string) *bruin.Asset {
	if r == nil {
		return nil
	}
	return idx[r.Dir][name]
}

// lookupNode resolves an upstream table name to a node id without creating
// external nodes: same pipeline first, then any pipeline, case-insensitively.
func (b *builder) lookupNode(pipelineID, name string) (string, bool) {
	if id := nodeID(pipelineID, name); b.nodes[id] != nil {
		return id, true
	}
	if ids := b.names[name]; len(ids) > 0 {
		return ids[0], true
	}
	for n, ids := range b.names {
		if lower(n) == lower(name) && len(ids) > 0 {
			return ids[0], true
		}
	}
	return "", false
}

// applyColumns fills the column-level fields of the review: column views per
// node, column impacts, breaking markers, impact levels and doc issues.
func (b *builder) applyColumns(in Input, cps []columnPair) []model.ColumnImpact {
	baseIdx, headIdx := colIndex(in.ColBase), colIndex(in.ColHead)
	g := &colGraph{
		nodes: map[string]*colNode{}, down: map[string]map[string]bool{},
		uses: map[string]map[string]bool{}, name: map[string]string{},
	}
	for _, cp := range cps {
		cn := &colNode{id: cp.nodeID, pipelineID: cp.pair.id, status: b.nodes[cp.nodeID].Status}
		if cp.ap.base != nil {
			cn.base = buildSide(cp.ap.base, lookupColAsset(baseIdx, cp.pair.base, cp.ap.name))
		}
		if cp.ap.head != nil {
			cn.head = buildSide(cp.ap.head, lookupColAsset(headIdx, cp.pair.head, cp.ap.name))
		}
		g.nodes[cp.nodeID] = cn
	}
	b.buildColGraph(g)

	var impacts []model.ColumnImpact
	for _, cp := range cps {
		n, cn := b.nodes[cp.nodeID], g.nodes[cp.nodeID]
		views := diffColumnSides(cn.base, cn.head)
		if len(views) > 0 {
			n.Columns = views
		}
		n.ColumnLineage = "unknown"
		if cn.lineageKnown() {
			n.ColumnLineage = "known"
		}
		for i := range n.Columns {
			b.resolveSources(cn.pipelineID, &n.Columns[i])
		}
	}
	down := b.downstreamNodes()
	for _, cp := range cps {
		if n := b.nodes[cp.nodeID]; n.Status == model.Modified {
			for _, imp := range b.columnImpacts(g, n) {
				imp.Unverified = b.unverified(down, imp)
				impacts = append(impacts, imp)
			}
		}
	}
	b.markBreaking(g, impacts)
	for _, cp := range cps {
		b.docIssues(g, b.nodes[cp.nodeID])
	}
	sort.SliceStable(impacts, func(i, j int) bool {
		if impacts[i].NodeID != impacts[j].NodeID {
			return impacts[i].NodeID < impacts[j].NodeID
		}
		return impacts[i].Column < impacts[j].Column
	})
	return impacts
}

// downstreamNodes returns the node-level downstream adjacency of the review.
func (b *builder) downstreamNodes() map[string][]string {
	down := map[string][]string{}
	for _, e := range b.edges {
		down[e.Source] = append(down[e.Source], e.Target)
	}
	return down
}

// unverified lists the transitive downstream assets of the changed node whose
// column lineage is unknown and that are not already reported as affected.
func (b *builder) unverified(down map[string][]string, imp model.ColumnImpact) []string {
	reported := map[string]bool{}
	for _, a := range imp.Affected {
		reported[a.NodeID] = true
	}
	seen := map[string]bool{imp.NodeID: true}
	queue := []string{imp.NodeID}
	var out []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, t := range down[cur] {
			if seen[t] {
				continue
			}
			seen[t] = true
			queue = append(queue, t)
			if n := b.nodes[t]; n != nil && !n.External && n.ColumnLineage != "known" && !reported[t] {
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (b *builder) resolveSources(pipelineID string, v *model.ColumnView) {
	for i := range v.Sources {
		if id, ok := b.lookupNode(pipelineID, v.Sources[i].Asset); ok {
			v.Sources[i].NodeID = &id
		}
	}
}

func (g *colGraph) addDown(from, to string) {
	if g.down[from] == nil {
		g.down[from] = map[string]bool{}
	}
	g.down[from][to] = true
}

func (g *colGraph) addUse(from, node string) {
	if g.uses[from] == nil {
		g.uses[from] = map[string]bool{}
	}
	g.uses[from][node] = true
}

// buildColGraph links columns to the upstream columns they derive from. Both
// sides contribute for unchanged assets (their head lineage may have lost a
// column that vanished upstream); changed assets use their head side only, so
// a PR that already fixes a consumer does not flag it.
func (b *builder) buildColGraph(g *colGraph) {
	for _, cn := range g.nodes {
		sides := []*colSide{cn.head}
		if cn.status == model.Unchanged {
			sides = append(sides, cn.base)
		}
		for _, s := range sides {
			if s == nil {
				continue
			}
			for _, r := range s.cols {
				k := ckey(cn.id, r.name)
				g.name[k] = r.name
				for _, src := range r.sources {
					sn, ok := b.lookupNode(cn.pipelineID, src.Table)
					if !ok {
						continue
					}
					sk := ckey(sn, src.Column)
					if _, seen := g.name[sk]; !seen {
						g.name[sk] = src.Column
					}
					g.addDown(sk, k)
				}
			}
			for up, cols := range s.used {
				sn, ok := b.lookupNode(cn.pipelineID, up)
				if !ok {
					continue
				}
				for c := range cols {
					g.addUse(ckey(sn, c), cn.id)
				}
			}
		}
	}
}

// columnImpacts finds removed, renamed and type-changed columns of a modified
// node and the downstream assets that use them.
func (b *builder) columnImpacts(g *colGraph, n *model.Node) []model.ColumnImpact {
	renames := map[string]string{}
	for _, rp := range detectRenames(n.Columns) {
		renames[lower(rp.from)] = rp.to
	}
	var out []model.ColumnImpact
	for _, c := range n.Columns {
		var imp *model.ColumnImpact
		switch {
		case c.Status == "removed":
			if to, ok := renames[lower(c.Name)]; ok {
				imp = &model.ColumnImpact{Change: "renamed", Before: c.Name, After: to, Probable: true}
			} else {
				imp = &model.ColumnImpact{Change: "removed", Before: c.Name}
			}
		case c.Status == "modified":
			for _, ch := range c.Changes {
				if ch.Field != "type" {
					continue
				}
				before, _ := ch.Before.(string)
				after, _ := ch.After.(string)
				if before != "" && after != "" {
					imp = &model.ColumnImpact{Change: "type-changed", Before: before, After: after}
				}
			}
		}
		if imp == nil {
			continue
		}
		imp.NodeID, imp.Column = n.ID, c.Name
		imp.Affected = g.affected(n.ID, c.Name)
		out = append(out, *imp)
	}
	return out
}

// affected walks the column graph downstream of (node, col). Cycles are guarded
// by the visited set; the changed node itself is never reported.
func (g *colGraph) affected(node, col string) []model.ColumnAffected {
	type item struct {
		key   string
		depth int
	}
	root := ckey(node, col)
	visited := map[string]bool{root: true}
	queue := []item{{root, 0}}
	type acc struct {
		cols   map[string]bool
		direct bool
	}
	res := map[string]*acc{}
	touch := func(n string, direct bool) *acc {
		a := res[n]
		if a == nil {
			a = &acc{cols: map[string]bool{}}
			res[n] = a
		}
		a.direct = a.direct || direct
		return a
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for to := range g.down[cur.key] {
			tn, _ := splitKey(to)
			if tn != node {
				touch(tn, cur.depth == 0).cols[g.name[to]] = true
			}
			if !visited[to] {
				visited[to] = true
				queue = append(queue, item{to, cur.depth + 1})
			}
		}
		for un := range g.uses[cur.key] {
			if un != node {
				touch(un, cur.depth == 0)
			}
		}
	}
	out := make([]model.ColumnAffected, 0, len(res))
	for id, a := range res {
		cols := make([]string, 0, len(a.cols))
		for c := range a.cols {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		out = append(out, model.ColumnAffected{NodeID: id, Columns: cols, Direct: a.direct})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Direct != out[j].Direct {
			return out[i].Direct
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out
}

// markBreaking sets Breaking on affected nodes and ImpactLevel on impacted ones.
func (b *builder) markBreaking(g *colGraph, impacts []model.ColumnImpact) {
	for _, imp := range impacts {
		for _, a := range imp.Affected {
			n := b.nodes[a.NodeID]
			if n == nil || n.External {
				continue
			}
			if n.Breaking == nil {
				n.Breaking = &model.Breaking{Reasons: []model.BreakingReason{}}
			}
			n.Breaking.Reasons = append(n.Breaking.Reasons,
				model.BreakingReason{FromNodeID: imp.NodeID, Column: imp.Column, Change: imp.Change})
		}
	}
	for _, id := range b.order {
		n := b.nodes[id]
		if n.External || !n.Impacted {
			continue
		}
		switch cn := g.nodes[id]; {
		case n.Breaking != nil:
			n.ImpactLevel = model.ImpactColumn
		case cn != nil && cn.lineageKnown():
			n.ImpactLevel = model.ImpactNoneDetected
		default:
			n.ImpactLevel = model.ImpactUnknown
		}
	}
}
