package review

import (
	"context"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/render"
)

// RenderOptions tunes the rendered-SQL diff.
type RenderOptions struct {
	Workers int           // concurrent `bruin render` processes
	Timeout time.Duration // per render
	Budget  time.Duration // for the whole phase; renders not started by then fail
	// Statement also renders the final statement (with materialization boilerplate).
	Statement bool
}

// DefaultRenderOptions are used by Run.
var DefaultRenderOptions = RenderOptions{Workers: 8, Timeout: 20 * time.Second, Budget: 20 * time.Second, Statement: true}

// maxUnchangedStatement is how many unchanged-source assets also get their
// final statement rendered; above it only the query is rendered for them.
const maxUnchangedStatement = 40

// renderJob renders one asset on one side in one mode.
type renderJob struct {
	node  string
	side  int // 0 base, 1 head
	mode  render.Mode
	dir   string // absolute pipeline directory
	asset string // absolute definition file
}

type renderOut struct {
	text string
	err  error
	done bool
}

// nodeRender is what is known about one node before the results are in.
type nodeRender struct {
	node          *model.Node
	path          string // used in the diff header
	sourceChanged bool
	causes        []string
	hasSide       [2]bool
	targets       [2]renderJob // dir and asset per side; node, side and mode are filled in later
	skipped       string       // non-empty: not a SQL asset
}

// planned is the set of nodes to render and the jobs that do it.
type planned struct {
	nodes []*nodeRender
	jobs  []renderJob
}

// planRender decides which nodes need rendering and builds the jobs.
//
// Rule (documented in the README): an asset is rendered on both sides when it
// is added, removed or modified (its file or definition changed). An asset
// whose source did not change is rendered only when its pipeline has a changed
// file that is not an asset file and can affect rendering (see
// render.AffectsRendering): the pipeline definition, anything under a
// macros/ directory of the pipeline, .bruin.yml / glossary in the pipeline
// directory or a parent, and SQL / Jinja files in the pipeline directory.
// Only pipelines touched by the PR are parsed, so only those can be rendered.
// roots are the checkout directories of the base and head sides.
func planRender(rev model.Review, base, head []bruin.Result, files []model.FileDiff, roots [2]string, opts RenderOptions) planned {
	nodeIdx := map[string]*model.Node{}
	for i := range rev.Nodes {
		nodeIdx[rev.Nodes[i].ID] = &rev.Nodes[i]
	}
	var out planned
	for _, p := range pairPipelines(base, head) {
		bp, hp := p.base, p.head
		if bp != nil && bp.Pipeline == nil || hp != nil && hp.Pipeline == nil {
			continue // a side failed to parse: no asset list to render
		}
		sides := [2]*bruin.Result{bp, hp}
		assets := pairAssets(bp, hp)
		causes := renderCauses(files, p, assets)
		for _, ap := range assets {
			n := nodeIdx[nodeID(p.id, ap.name)]
			if n == nil || n.External {
				continue
			}
			nr := &nodeRender{node: n, path: n.Path, sourceChanged: n.Status != model.Unchanged}
			if !nr.sourceChanged {
				if len(causes) == 0 {
					continue
				}
				nr.causes = causes
			}
			cur := ap.head
			if cur == nil {
				cur = ap.base
			}
			if !render.IsSQLAsset(cur.Type) || (ap.base != nil && ap.head != nil && !render.IsSQLAsset(ap.base.Type)) {
				if nr.sourceChanged {
					nr.skipped = "not a SQL asset (" + cur.Type + "): nothing to render"
					out.nodes = append(out.nodes, nr)
				}
				continue
			}
			out.nodes = append(out.nodes, nr)
			for side, a := range []*bruin.Asset{ap.base, ap.head} {
				if a == nil || sides[side] == nil {
					continue
				}
				nr.hasSide[side] = true
				def := a.DefinitionFile.Path
				if def == "" {
					def = a.ExecutableFile.Path
				}
				nr.targets[side] = renderJob{
					dir:   filepath.Join(roots[side], filepath.FromSlash(sides[side].Dir)),
					asset: filepath.Join(roots[side], filepath.FromSlash(def)),
				}
			}
		}
	}
	// The final statement doubles the number of processes. Keep it for assets
	// whose source changed, and for the others only while they are few.
	unchanged := 0
	for _, nr := range out.nodes {
		if !nr.sourceChanged && nr.skipped == "" {
			unchanged++
		}
	}
	stmtForUnchanged := unchanged <= maxUnchangedStatement
	for _, nr := range out.nodes {
		if nr.skipped != "" {
			continue
		}
		modes := []render.Mode{render.Query}
		if opts.Statement && (nr.sourceChanged || stmtForUnchanged) {
			modes = append(modes, render.Statement)
		}
		for side := range nr.hasSide {
			if !nr.hasSide[side] {
				continue
			}
			for _, m := range modes {
				j := nr.targets[side]
				j.node, j.side, j.mode = nr.node.ID, side, m
				out.jobs = append(out.jobs, j)
			}
		}
	}
	return out
}

// renderCauses lists the changed files of the pipeline (any side's directory)
// that are not asset files and can affect rendering, sorted.
func renderCauses(files []model.FileDiff, p pair, assets []assetPair) []string {
	assetFiles := map[string]bool{}
	for _, ap := range assets {
		for _, a := range []*bruin.Asset{ap.base, ap.head} {
			if a != nil {
				assetFiles[a.DefinitionFile.Path] = true
				assetFiles[a.ExecutableFile.Path] = true
			}
		}
	}
	var dirs []string
	for _, r := range []*bruin.Result{p.head, p.base} {
		if r != nil {
			dirs = append(dirs, r.Dir)
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		if assetFiles[f.Path] || assetFiles[f.OldPath] || seen[f.Path] {
			continue
		}
		for _, d := range dirs {
			if render.AffectsRendering(f.Path, d) || f.OldPath != "" && render.AffectsRendering(f.OldPath, d) {
				seen[f.Path] = true
				out = append(out, f.Path)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// runRenders executes the jobs with a bounded pool and returns the output per
// "node|side|mode". It never fails: an error is part of the output.
func runRenders(ctx context.Context, bin string, jobs []renderJob, opts RenderOptions) map[string]renderOut {
	if opts.Budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Budget)
		defer cancel()
	}
	workers := max(1, opts.Workers)
	res := make(map[string]renderOut, len(jobs))
	var mu sync.Mutex
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var o renderOut
			if err := ctx.Err(); err != nil {
				o.err = errBudget
			} else {
				o.text, o.err = render.Asset(ctx, bin, j.dir, j.asset, j.mode, opts.Timeout)
				if o.err != nil && ctx.Err() != nil {
					o.err = errBudget
				}
			}
			mu.Lock()
			res[jobKey(j.node, j.side, j.mode)] = o
			mu.Unlock()
		}()
	}
	wg.Wait()
	return res
}

func jobKey(node string, side int, mode render.Mode) string {
	return node + "|" + string(rune('0'+side)) + "|" + string(rune('0'+int(mode)))
}

// assembleRendered turns the render outputs into the per-node results.
// Nodes with nothing to show (unchanged source, same rendered query, or the
// same failure on both sides) are left out.
func assembleRendered(pl planned, res map[string]renderOut) map[string]*model.Rendered {
	out := map[string]*model.Rendered{}
	for _, nr := range pl.nodes {
		r := &model.Rendered{
			SourceChanged: nr.sourceChanged, Causes: nr.causes,
			StartDate: render.StartDate, EndDate: render.EndDate,
		}
		id := nr.node.ID
		if nr.skipped != "" {
			r.Status, r.Note = model.RenderedSkipped, nr.skipped
			out[id] = r
			continue
		}
		get := func(side int, m render.Mode) renderOut { return res[jobKey(id, side, m)] }
		var errs model.RenderError
		for side, dst := range []*string{&errs.Base, &errs.Head} {
			if nr.hasSide[side] {
				if err := get(side, render.Query).err; err != nil {
					*dst = err.Error()
				}
			}
		}
		if errs.Base != "" || errs.Head != "" {
			r.Status, r.Error = model.RenderedError, &errs
			if !nr.sourceChanged && (errs.Base == errs.Head || errs.Base == errBudget.Error() || errs.Head == errBudget.Error()) {
				continue // broken the same way before and after, or not rendered at all: not news
			}
			out[id] = r
			continue
		}
		p := diffSides(nr, get(0, render.Query).text, get(1, render.Query).text)
		r.Patch, r.Additions, r.Deletions = p.Text, p.Additions, p.Deletions
		r.Status = model.RenderedSame
		if p.Text != "" {
			r.Status = model.RenderedChanged
		}
		_, ranHead := res[jobKey(id, 1, render.Statement)]
		_, ranBase := res[jobKey(id, 0, render.Statement)]
		if ranHead || ranBase {
			sb, sh := get(0, render.Statement), get(1, render.Statement)
			if sb.err == nil && sh.err == nil {
				sp := diffSides(nr, sb.text, sh.text)
				st := &model.RenderedStatement{Status: model.RenderedSame, Patch: sp.Text, Additions: sp.Additions, Deletions: sp.Deletions}
				if sp.Text != "" {
					st.Status = model.RenderedChanged
					r.Status = model.RenderedChanged
				}
				r.Statement = st
			}
		}
		if r.Status == model.RenderedSame && !nr.sourceChanged {
			continue
		}
		out[id] = r
	}
	return out
}

func diffSides(nr *nodeRender, base, head string) render.Patch {
	return render.UnifiedPatch(nr.path, base, head, nr.hasSide[0], nr.hasSide[1])
}

type budgetError struct{}

func (budgetError) Error() string { return "not rendered: the render time budget was used up" }

var errBudget error = budgetError{}

// RenderReview renders the planned assets and applies the results to rev.
// roots are the checkout directories of the base and head sides. It never
// fails; assets that cannot be rendered carry their error.
func RenderReview(ctx context.Context, rev *model.Review, base, head []bruin.Result, files []model.FileDiff, roots [2]string, opts RenderOptions) {
	bin, err := bruin.Binary()
	if err != nil {
		return
	}
	// bruin refuses macro paths that contain symlinks (/var on macOS).
	for i, r := range roots {
		if resolved, err := filepath.EvalSymlinks(r); err == nil {
			roots[i] = resolved
		}
	}
	pl := planRender(*rev, base, head, files, roots, opts)
	if len(pl.nodes) == 0 {
		return
	}
	res := runRenders(ctx, bin, pl.jobs, opts)
	ApplyRendered(rev, assembleRendered(pl, res))
}

// ApplyRendered attaches the rendered results to the nodes of rev and
// integrates them with the change bookkeeping:
//
//   - a node whose source did not change (status "unchanged") but whose
//     rendered query changed, or newly fails to render, gets RenderedOnly;
//   - such nodes seed "impacted" like changed nodes do (assets downstream of
//     them are impacted) and are themselves not "impacted": Summary.Assets
//     counts them under RenderedOnly instead of Impacted.
func ApplyRendered(rev *model.Review, results map[string]*model.Rendered) {
	for i := range rev.Nodes {
		n := &rev.Nodes[i]
		r := results[n.ID]
		if r == nil {
			continue
		}
		n.Rendered = r
		n.RenderedOnly = IsRenderedOnly(n.Status, r)
	}
	remarkImpacted(rev.Nodes, rev.Edges)
	// rendered-only nodes need a fingerprint and the rendered diff is part of every node's
	assignNodeFingerprints(rev)
	rev.Summary.Assets.RenderedOnly, rev.Summary.Assets.Impacted = 0, 0
	for _, n := range rev.Nodes {
		if n.External || n.Status != model.Unchanged {
			continue
		}
		switch {
		case n.RenderedOnly:
			rev.Summary.Assets.RenderedOnly++
		case n.Impacted:
			rev.Summary.Assets.Impacted++
		}
	}
}

// IsRenderedOnly reports whether a node with the given status and rendered
// result is a "rendered only" change: the source did not change but the
// rendered query did (or it newly fails to render, or stopped failing).
func IsRenderedOnly(status model.Status, r *model.Rendered) bool {
	if r == nil || status != model.Unchanged || r.SourceChanged {
		return false
	}
	switch r.Status {
	case model.RenderedChanged:
		return true
	case model.RenderedError:
		return r.Error != nil && r.Error.Base != r.Error.Head
	}
	return false
}

// remarkImpacted recomputes Impacted: unchanged assets transitively
// downstream of a changed or rendered-only asset.
func remarkImpacted(nodes []model.Node, edges []model.Edge) {
	idx := map[string]*model.Node{}
	for i := range nodes {
		idx[nodes[i].ID] = &nodes[i]
		nodes[i].Impacted = false
	}
	down := map[string][]string{}
	for _, e := range edges {
		down[e.Source] = append(down[e.Source], e.Target)
	}
	var queue []string
	visited := map[string]bool{}
	for i := range nodes {
		n := &nodes[i]
		if !n.External && (n.Status != model.Unchanged || n.RenderedOnly) {
			queue = append(queue, n.ID)
			visited[n.ID] = true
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
			if n := idx[t]; n != nil && n.Status == model.Unchanged && !n.RenderedOnly {
				n.Impacted = true
			}
			queue = append(queue, t)
		}
	}
}
