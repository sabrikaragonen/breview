// Package review computes the lineage/asset diff between two sides of a PR.
package review

import (
	"sort"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

// Input is everything Compute needs: parsed pipelines of both sides and the git file diff.
type Input struct {
	PR    model.PR
	Base  []bruin.Result
	Head  []bruin.Result
	Files []model.FileDiff
	// ColBase/ColHead are the same pipelines parsed with --column-lineage
	// (optional); ColumnErr says why they are missing when they are.
	ColBase, ColHead []bruin.Result
	ColumnErr        string
}

type pair struct {
	id         string
	base, head *bruin.Result
}

type assetPair struct {
	name       string
	base, head *bruin.Asset
}

type builder struct {
	files map[string]model.FileDiff // by new and old path
	used  map[string]bool           // file paths claimed by an asset or pipeline definition
	nodes map[string]*model.Node
	order []string
	names map[string][]string // asset name -> node ids
	edges map[string]*model.Edge
}

// Compute builds the full review from parsed inputs. It performs no I/O.
func Compute(in Input) model.Review {
	b := &builder{
		files: map[string]model.FileDiff{}, used: map[string]bool{},
		nodes: map[string]*model.Node{}, names: map[string][]string{}, edges: map[string]*model.Edge{},
	}
	in.Files = withFingerprints(in.Files)
	for _, f := range in.Files {
		b.files[f.Path] = f
		if f.OldPath != "" {
			b.files[f.OldPath] = f
		}
	}

	pairs := pairPipelines(in.Base, in.Head)
	pipelines := make([]model.Pipeline, 0, len(pairs))
	type resolved struct {
		p    pair
		pair []assetPair
	}
	var all []resolved
	for _, p := range pairs {
		bp, hp := p.base, p.head
		// If one side failed to parse we cannot diff assets; show the good side as-is.
		if bp != nil && hp != nil {
			if bp.Pipeline == nil && hp.Pipeline != nil {
				bp = hp
			} else if hp.Pipeline == nil && bp.Pipeline != nil {
				hp = bp
			}
		}
		ap := pairAssets(bp, hp)
		all = append(all, resolved{p, ap})
		for _, a := range ap {
			b.addNode(p.id, a)
		}
	}
	for _, r := range all {
		for _, a := range r.pair {
			b.addEdges(r.p.id, a)
		}
	}
	b.markImpacted()
	var cps []columnPair
	for _, r := range all {
		for _, a := range r.pair {
			cps = append(cps, columnPair{nodeID: nodeID(r.p.id, a.name), pair: r.p, ap: a})
		}
	}
	impacts := b.applyColumns(in, cps)

	for _, r := range all {
		pipelines = append(pipelines, b.pipeline(r.p))
	}
	sort.Slice(pipelines, func(i, j int) bool { return pipelines[i].ID < pipelines[j].ID })

	review := model.Review{
		PR: in.PR, Pipelines: pipelines,
		Nodes: []model.Node{}, Edges: []model.Edge{}, OtherFiles: []model.FileDiff{},
		Summary:       model.Summary{FilesChanged: len(in.Files)},
		ColumnImpacts: impacts, ColumnLineage: columnLineageInfo(in),
	}
	for _, id := range b.order {
		n := *b.nodes[id]
		review.Nodes = append(review.Nodes, n)
		if n.External {
			continue
		}
		switch n.Status {
		case model.Added:
			review.Summary.Assets.Added++
		case model.Removed:
			review.Summary.Assets.Removed++
		case model.Modified:
			review.Summary.Assets.Modified++
		case model.Unchanged:
			if n.Impacted {
				review.Summary.Assets.Impacted++
			}
		}
	}
	for _, e := range b.edges {
		review.Edges = append(review.Edges, *e)
	}
	sort.Slice(review.Edges, func(i, j int) bool { return review.Edges[i].ID < review.Edges[j].ID })
	for _, f := range in.Files {
		if !b.used[f.Path] {
			review.OtherFiles = append(review.OtherFiles, f)
		}
	}
	assignNodeFingerprints(&review)
	return review
}

// pairPipelines matches pipelines by directory, then by name for renamed directories.
func pairPipelines(base, head []bruin.Result) []pair {
	headByDir := map[string]*bruin.Result{}
	for i := range head {
		headByDir[head[i].Dir] = &head[i]
	}
	matchedHead := map[string]bool{}
	var out []pair
	var baseOnly []*bruin.Result
	for i := range base {
		if h, ok := headByDir[base[i].Dir]; ok {
			out = append(out, pair{id: base[i].Dir, base: &base[i], head: h})
			matchedHead[h.Dir] = true
		} else {
			baseOnly = append(baseOnly, &base[i])
		}
	}
	headOnlyByName := map[string]*bruin.Result{}
	for i := range head {
		if !matchedHead[head[i].Dir] && head[i].Pipeline != nil && head[i].Pipeline.Name != "" {
			headOnlyByName[head[i].Pipeline.Name] = &head[i]
		}
	}
	for _, bo := range baseOnly {
		if bo.Pipeline != nil {
			if h, ok := headOnlyByName[bo.Pipeline.Name]; ok {
				delete(headOnlyByName, bo.Pipeline.Name)
				matchedHead[h.Dir] = true
				out = append(out, pair{id: h.Dir, base: bo, head: h})
				continue
			}
		}
		out = append(out, pair{id: bo.Dir, base: bo})
	}
	for i := range head {
		if !matchedHead[head[i].Dir] {
			out = append(out, pair{id: head[i].Dir, head: &head[i]})
		}
	}
	return out
}

func pairAssets(base, head *bruin.Result) []assetPair {
	idx := func(r *bruin.Result) ([]string, map[string]*bruin.Asset) {
		var names []string
		m := map[string]*bruin.Asset{}
		if r == nil || r.Pipeline == nil {
			return names, m
		}
		for i := range r.Pipeline.Assets {
			a := &r.Pipeline.Assets[i]
			if _, dup := m[a.Name]; !dup {
				m[a.Name] = a
				names = append(names, a.Name)
			}
		}
		return names, m
	}
	hn, hm := idx(head)
	bn, bm := idx(base)
	var out []assetPair
	for _, n := range hn {
		out = append(out, assetPair{name: n, base: bm[n], head: hm[n]})
	}
	for _, n := range bn {
		if _, ok := hm[n]; !ok {
			out = append(out, assetPair{name: n, base: bm[n]})
		}
	}
	return out
}

func nodeID(pipelineID, name string) string { return pipelineID + "::" + name }

func (b *builder) assetFiles(a *bruin.Asset) []string {
	if a == nil {
		return nil
	}
	var out []string
	for _, p := range []string{a.DefinitionFile.Path, a.ExecutableFile.Path} {
		if p != "" && (len(out) == 0 || out[0] != p) {
			out = append(out, p)
		}
	}
	return out
}

func (b *builder) addNode(pipelineID string, ap assetPair) {
	id := nodeID(pipelineID, ap.name)
	pid := pipelineID
	n := &model.Node{ID: id, Name: ap.name, PipelineID: &pid, Files: []model.FileDiff{}}
	cur := ap.head
	if cur == nil {
		cur = ap.base
	}
	n.Type = cur.Type
	n.Path = cur.DefinitionFile.Path
	if n.Path == "" {
		n.Path = cur.ExecutableFile.Path
	}

	seen := map[string]bool{}
	fileChanged := false
	for _, a := range []*bruin.Asset{ap.head, ap.base} {
		for _, p := range b.assetFiles(a) {
			b.used[p] = true
			f, ok := b.files[p]
			if !ok || seen[f.Path] {
				continue
			}
			seen[f.Path] = true
			fileChanged = true
			n.Files = append(n.Files, f)
			b.used[f.Path] = true
			if f.OldPath != "" {
				b.used[f.OldPath] = true
			}
		}
	}
	sort.Slice(n.Files, func(i, j int) bool { return n.Files[i].Path < n.Files[j].Path })

	switch {
	case ap.base == nil:
		n.Status = model.Added
		n.After = assetInfo(*ap.head)
	case ap.head == nil:
		n.Status = model.Removed
		n.Before = assetInfo(*ap.base)
	default:
		n.Before, n.After = assetInfo(*ap.base), assetInfo(*ap.head)
		ch := diffAssets(*ap.base, *ap.head)
		if fileChanged || hasChanges(ch) {
			n.Status = model.Modified
			n.Changes = ch
		} else {
			n.Status = model.Unchanged
		}
	}
	b.nodes[id] = n
	b.order = append(b.order, id)
	b.names[ap.name] = append(b.names[ap.name], id)
}

func hasChanges(c *model.AssetChanges) bool {
	return len(c.Fields) > 0 || len(c.Columns.Added) > 0 || len(c.Columns.Removed) > 0 ||
		len(c.Columns.Modified) > 0 || len(c.CustomChecks.Added) > 0 || len(c.CustomChecks.Removed) > 0 ||
		len(c.CustomChecks.Modified) > 0 || len(c.Upstreams.Added) > 0 || len(c.Upstreams.Removed) > 0
}

// resolve maps an upstream name to a node id: same pipeline first, then any
// pipeline with an asset of that name, otherwise an external node.
func (b *builder) resolve(pipelineID, name string) string {
	if id := nodeID(pipelineID, name); b.nodes[id] != nil {
		return id
	}
	if ids := b.names[name]; len(ids) > 0 {
		return ids[0]
	}
	id := "external::" + name
	if b.nodes[id] == nil {
		b.nodes[id] = &model.Node{
			ID: id, Name: name, Status: model.Unchanged, External: true, Files: []model.FileDiff{},
		}
		b.order = append(b.order, id)
	}
	return id
}

func (b *builder) addEdges(pipelineID string, ap assetPair) {
	target := nodeID(pipelineID, ap.name)
	sides := map[string]int{} // source -> bit 1 base, bit 2 head
	for side, a := range []*bruin.Asset{ap.base, ap.head} {
		if a == nil {
			continue
		}
		for _, u := range a.Upstreams {
			sides[b.resolve(pipelineID, u.Value)] |= 1 << side
		}
	}
	for src, bits := range sides {
		id := src + " -> " + target
		st := model.Unchanged
		switch bits {
		case 1:
			st = model.Removed
		case 2:
			st = model.Added
		}
		b.edges[id] = &model.Edge{ID: id, Source: src, Target: target, Status: st}
	}
}

// markImpacted flags unchanged assets that are transitively downstream of a change.
func (b *builder) markImpacted() {
	down := map[string][]string{}
	for _, e := range b.edges {
		down[e.Source] = append(down[e.Source], e.Target)
	}
	var queue []string
	visited := map[string]bool{}
	for id, n := range b.nodes {
		if !n.External && n.Status != model.Unchanged {
			queue = append(queue, id)
			visited[id] = true
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, t := range down[cur] {
			if visited[t] {
				continue
			}
			visited[t] = true
			if n := b.nodes[t]; n.Status == model.Unchanged {
				n.Impacted = true
			}
			queue = append(queue, t)
		}
	}
}

func (b *builder) pipeline(p pair) model.Pipeline {
	out := model.Pipeline{ID: p.id, Path: p.id, Status: model.Unchanged}
	cur := p.head
	if cur == nil {
		cur = p.base
	}
	out.Name = cur.Dir
	for _, r := range []*bruin.Result{p.head, p.base} {
		if r != nil && r.Pipeline != nil && r.Pipeline.Name != "" {
			out.Name = r.Pipeline.Name
			break
		}
	}
	for _, r := range []*bruin.Result{p.head, p.base} {
		if r == nil {
			continue
		}
		b.used[r.DefFile] = true
		if f, ok := b.files[r.DefFile]; ok && out.DefinitionFile == nil {
			ff := f
			out.DefinitionFile = &ff
			b.used[f.Path] = true
			if f.OldPath != "" {
				b.used[f.OldPath] = true
			}
		}
	}
	if p.base != nil && p.base.Err != "" || p.head != nil && p.head.Err != "" {
		out.ParseErrors = &model.ParseErrors{}
		if p.base != nil {
			out.ParseErrors.Base = p.base.Err
		}
		if p.head != nil {
			out.ParseErrors.Head = p.head.Err
		}
	}
	switch {
	case p.base == nil:
		out.Status = model.Added
	case p.head == nil:
		out.Status = model.Removed
	default:
		// A pipeline that is broken the same way on both sides is not a change.
		changed := out.DefinitionFile != nil || p.base.Err != p.head.Err
		for _, n := range b.nodes {
			if n.PipelineID != nil && *n.PipelineID == p.id && n.Status != model.Unchanged {
				changed = true
			}
		}
		if changed {
			out.Status = model.Modified
		}
	}
	return out
}
