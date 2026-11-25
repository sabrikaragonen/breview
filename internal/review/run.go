package review

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
)

const (
	parseWorkers = 8
	showWorkers  = 8

	// columnLineageTimeout bounds the best-effort --column-lineage parse.
	columnLineageTimeout = 90 * time.Second
)

// Run computes the review of pr (BaseSha and HeadSha must be set) and fills in
// MergeBaseSha. Only pipelines touched by the PR are parsed: pipeline
// definition files are listed from the git trees, the changed paths pick the
// pipelines, and only those directories are checked out (sparse worktrees) and
// parsed. Changed files outside any pipeline are reported as other files.
// Temporary worktrees are always removed.
func Run(ctx context.Context, repo gitx.Repo, pr model.PR, logf func(string, ...any)) (rev model.Review, err error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	t0 := time.Now()
	lap := func() string { d := time.Since(t0); t0 = time.Now(); return fmt.Sprintf("%.2fs", d.Seconds()) }

	pr.MergeBaseSha, err = repo.MergeBase(ctx, pr.BaseSha, pr.HeadSha)
	if err != nil {
		return rev, fmt.Errorf("compute merge base: %w", err)
	}
	logf("merge base %s, head %s (%s)", short(pr.MergeBaseSha), short(pr.HeadSha), lap())

	var (
		wg                 sync.WaitGroup
		files              []model.FileDiff
		baseDefs, headDefs []string
		errs               [3]error
	)
	wg.Add(3)
	go func() { defer wg.Done(); files, errs[0] = repo.Diff(ctx, pr.MergeBaseSha, pr.HeadSha) }()
	go func() { defer wg.Done(); baseDefs, errs[1] = repo.PipelineFiles(ctx, pr.MergeBaseSha) }()
	go func() { defer wg.Done(); headDefs, errs[2] = repo.PipelineFiles(ctx, pr.HeadSha) }()
	wg.Wait()
	for i, what := range []string{"git diff", "list base pipelines", "list head pipelines"} {
		if errs[i] != nil {
			return rev, fmt.Errorf("%s: %w", what, errs[i])
		}
	}
	baseDefs, headDefs = bruin.PipelineDefs(baseDefs), bruin.PipelineDefs(headDefs)
	baseSel, headSel, selDirs := selectPipelines(baseDefs, headDefs, files)
	logf("%d changed files; %d/%d pipelines (base/head) in the repo, %d touched (%s)",
		len(files), len(baseDefs), len(headDefs), len(selDirs), lap())

	var base, head, colBase, colHead []bruin.Result
	var colErr string
	var roots [2]string // checkouts of the base and head sides, while they exist
	var baseVal, headVal []bruin.ValidateResult
	if len(baseSel)+len(headSel) > 0 {
		tmp, err := os.MkdirTemp("", "breview-*")
		if err != nil {
			return rev, fmt.Errorf("create temp dir: %w", err)
		}
		dirs := map[string]string{"base": filepath.Join(tmp, "base"), "head": filepath.Join(tmp, "head")}
		defer func() {
			cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			for _, d := range dirs {
				_ = repo.RemoveWorktree(cctx, d)
			}
			_ = os.RemoveAll(tmp)
			_ = repo.PruneWorktrees(cctx)
		}()
		roots = [2]string{dirs["base"], dirs["head"]}
		var res [2]sideResult
		vo := bruin.ValidateOpts{Timeout: validateTimeout, Sem: make(chan struct{}, validateWorkers)}
		wg.Add(2)
		go func() {
			defer wg.Done()
			res[0] = runSide(ctx, repo, dirs["base"], pr.MergeBaseSha, baseSel, vo)
		}()
		go func() {
			defer wg.Done()
			res[1] = runSide(ctx, repo, dirs["head"], pr.HeadSha, headSel, vo)
		}()
		wg.Wait()
		for i, what := range []string{"base", "head"} {
			if res[i].err != nil {
				return rev, fmt.Errorf("%s: %w", what, res[i].err)
			}
		}
		base, head = res[0].results, res[1].results
		colBase, colHead, colErr = res[0].colResults, res[1].colResults, firstNonEmpty(res[0].colErr, res[1].colErr)
		baseVal, headVal = res[0].validated, res[1].validated
		logf("checked out (sparse) in %.2fs, parsed %d+%d pipelines in %.2fs, validated %d+%d in %.2fs (%s)",
			max(res[0].checkout, res[1].checkout).Seconds(), len(base), len(head),
			max(res[0].parse, res[1].parse).Seconds(), len(baseVal), len(headVal),
			max(res[0].validate, res[1].validate).Seconds(), lap())
	}

	addSections(ctx, repo, pr, files, selDirs)
	logf("split asset diffs into sections (%s)", lap())
	rev = Compute(Input{PR: pr, Base: base, Head: head, Files: files, ColBase: colBase, ColHead: colHead, ColumnErr: colErr})
	if roots[0] != "" {
		RenderReview(ctx, &rev, base, head, files, roots, DefaultRenderOptions)
		logf("rendered SQL diffs (%s)", lap())
	}
	attachValidation(&rev, base, head, baseVal, headVal)
	return rev, nil
}

type sideResult struct {
	results                   []bruin.Result
	colResults                []bruin.Result // parsed with --column-lineage; empty on failure
	colErr                    string
	validated                 []bruin.ValidateResult
	checkout, parse, validate time.Duration
	err                       error
}

func runSide(ctx context.Context, repo gitx.Repo, dir, sha string, defs []string, vo bruin.ValidateOpts) sideResult {
	var r sideResult
	if len(defs) == 0 {
		return r
	}
	t := time.Now()
	if err := repo.AddWorktree(ctx, dir, sha, sparseDirs(defs)); err != nil {
		r.err = fmt.Errorf("checkout: %w", err)
		return r
	}
	r.checkout = time.Since(t)
	// `bruin validate` runs alongside parsing; it never fails the review.
	var vwg sync.WaitGroup
	if validationEnabled() {
		vwg.Add(1)
		go func() {
			defer vwg.Done()
			vt := time.Now()
			r.validated = bruin.ValidateDirs(ctx, dir, validateDirs(defs), vo)
			r.validate = time.Since(vt)
		}()
	}
	t = time.Now()
	// Column lineage runs in parallel with the plain parse. It is best effort:
	// a failure only costs the column-level data, never the review.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		cctx, cancel := context.WithTimeout(ctx, columnLineageTimeout)
		defer cancel()
		res, err := bruin.ParseColumnDefs(cctx, dir, defs, parseWorkers)
		if err != nil {
			r.colErr = "column lineage unavailable: " + err.Error()
			return
		}
		r.colResults = res
	}()
	r.results, r.err = bruin.ParseDefs(ctx, dir, defs, parseWorkers)
	if r.err != nil {
		r.err = fmt.Errorf("parse: %w", r.err)
	}
	r.parse = time.Since(t)
	wg.Wait()
	vwg.Wait()
	return r
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// sparseDirs returns the directories to check out for the definition files, or
// nil (full checkout) when a pipeline lives at the repo root.
func sparseDirs(defs []string) []string {
	var dirs []string
	for _, d := range defs {
		dir := path.Dir(d)
		if dir == "." {
			return nil
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

// selectPipelines picks the pipelines (by definition file) whose directory is a
// path prefix of a changed path (old or new), on either side. It returns the
// definition files to parse per side and the selected directories.
func selectPipelines(baseDefs, headDefs []string, files []model.FileDiff) (baseSel, headSel, dirs []string) {
	var changed []string
	for _, f := range files {
		changed = append(changed, f.Path)
		if f.OldPath != "" {
			changed = append(changed, f.OldPath)
		}
	}
	touched := func(dir string) bool {
		for _, p := range changed {
			if dir == "." || strings.HasPrefix(p, dir+"/") {
				return true
			}
		}
		return false
	}
	selected := map[string]bool{}
	pick := func(defs []string) (out []string) {
		for _, d := range defs {
			dir := path.Dir(d)
			if touched(dir) {
				out = append(out, d)
				selected[dir] = true
			}
		}
		return out
	}
	baseSel, headSel = pick(baseDefs), pick(headDefs)
	for d := range selected {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return baseSel, headSel, dirs
}

// addSections splits the patch of changed .sql/.py/.r files under a selected
// pipeline into definition and code sections when they embed a @bruin block.
func addSections(ctx context.Context, repo gitx.Repo, pr model.PR, files []model.FileDiff, pipelineDirs []string) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, showWorkers)
	for i := range files {
		f := &files[i]
		switch strings.ToLower(path.Ext(f.Path)) {
		case ".sql", ".py", ".r":
		default:
			continue
		}
		if f.Binary || f.Patch == "" || !underAny(f.Path, f.OldPath, pipelineDirs) {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var baseContent, headContent string
			var err error
			if f.Status != "added" {
				oldPath := f.OldPath
				if oldPath == "" {
					oldPath = f.Path
				}
				if baseContent, err = repo.Show(ctx, pr.MergeBaseSha, oldPath); err != nil {
					return
				}
			}
			if f.Status != "removed" {
				if headContent, err = repo.Show(ctx, pr.HeadSha, f.Path); err != nil {
					return
				}
			}
			f.Sections = SplitSections(f.Patch, baseContent, headContent)
		}()
	}
	wg.Wait()
}

func underAny(p, oldPath string, dirs []string) bool {
	for _, d := range dirs {
		if d == "." || strings.HasPrefix(p, d+"/") || oldPath != "" && strings.HasPrefix(oldPath, d+"/") {
			return true
		}
	}
	return false
}

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
