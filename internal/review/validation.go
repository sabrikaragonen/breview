package review

import (
	"os"
	"sort"
	"strings"
	"time"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

const (
	validateWorkers = 4
	validateTimeout = 30 * time.Second
	// EnvNoValidate set to "0" disables `bruin validate` during review computation.
	EnvNoValidate = "BREVIEW_VALIDATE"
)

func validationEnabled() bool { return os.Getenv(EnvNoValidate) != "0" }

// validateDirs returns the distinct pipeline directories of the definition files.
func validateDirs(defs []string) []string {
	seen := map[string]bool{}
	var dirs []string
	for _, d := range defs {
		dir := dirOf(d)
		if !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func dirOf(def string) string {
	if i := strings.LastIndex(def, "/"); i >= 0 {
		return def[:i]
	}
	return "."
}

// issueMessage is the issue text shown to the reviewer: bruin's description
// plus its context (for example the tables missing from `depends`).
func issueMessage(i bruin.ValidateIssue) string {
	if len(i.Context) == 0 {
		return i.Description
	}
	return i.Description + " (" + strings.Join(i.Context, ", ") + ")"
}

func issueKey(rule, asset, message string) string { return rule + "\x00" + asset + "\x00" + message }

// ownIssues drops the entries of nested pipelines: `bruin validate dir` also
// validates pipelines found below dir, but only the one parsed from dir
// (name) belongs to it.
func ownIssues(issues []bruin.ValidateIssue, name string) []bruin.ValidateIssue {
	if name == "" {
		return issues
	}
	var own []bruin.ValidateIssue
	for _, i := range issues {
		if i.Pipeline == name {
			own = append(own, i)
		}
	}
	if len(own) == 0 {
		return issues
	}
	return own
}

func pipelineName(r *bruin.Result) string {
	if r != nil && r.Pipeline != nil {
		return r.Pipeline.Name
	}
	return ""
}

func byDir(rs []bruin.ValidateResult) map[string]*bruin.ValidateResult {
	m := map[string]*bruin.ValidateResult{}
	for i := range rs {
		m[rs[i].Dir] = &rs[i]
	}
	return m
}

// attachValidation fills rev.Validation, Summary.Validation and Node.Issues
// from the validation results of both sides. Pipelines are paired exactly as
// Compute pairs them. Pipelines without a head side (removed) are not reported.
// It does nothing when no pipeline was validated.
func attachValidation(rev *model.Review, base, head []bruin.Result, baseVal, headVal []bruin.ValidateResult) {
	bv, hv := byDir(baseVal), byDir(headVal)
	nodes := map[string]int{}
	for i := range rev.Nodes {
		nodes[rev.Nodes[i].ID] = i
	}
	var out []model.PipelineValidation
	var total model.ValidationSummary
	for _, p := range pairPipelines(base, head) {
		if p.head == nil {
			continue
		}
		h := hv[p.head.Dir]
		if h == nil {
			continue
		}
		var b *bruin.ValidateResult
		if p.base != nil {
			b = bv[p.base.Dir]
		}
		pv := model.PipelineValidation{PipelineID: p.id, RanMs: h.Elapsed.Milliseconds(), Issues: []model.Issue{}}
		if b != nil && b.Elapsed.Milliseconds() > pv.RanMs {
			pv.RanMs = b.Elapsed.Milliseconds()
		}
		if h.Err != "" {
			pv.Error = h.Err
			out = append(out, pv)
			continue
		}
		known := map[string]bool{}
		compare := false
		switch {
		case p.base == nil:
			compare = true // a new pipeline: everything is new
		case b == nil:
		case b.Err != "":
			pv.BaseError = b.Err
		default:
			compare = true
			for _, i := range ownIssues(b.Issues, pipelineName(p.base)) {
				known[issueKey(bruin.InferRule(i.Description), i.Asset, issueMessage(i))] = true
			}
		}
		for _, i := range ownIssues(h.Issues, pipelineName(p.head)) {
			rule, msg := bruin.InferRule(i.Description), issueMessage(i)
			is := model.Issue{
				Severity: model.SeverityWarning, Rule: rule, Message: msg,
				IsNew: compare && !known[issueKey(rule, i.Asset, msg)],
			}
			if i.Severity == bruin.SeverityCritical {
				is.Severity = model.SeverityError
			}
			if i.Asset != bruin.PipelineLevelAsset {
				if idx, ok := nodes[nodeID(p.id, i.Asset)]; ok {
					n := &rev.Nodes[idx]
					id := n.ID
					is.NodeID, is.Path = &id, n.Path
					if n.Issues == nil {
						n.Issues = &model.NodeIssues{}
					}
					count(&n.Issues.Errors, &n.Issues.Warnings, &n.Issues.NewErrors, &n.Issues.NewWarnings, is)
				}
			}
			count(&total.Errors, &total.Warnings, &total.NewErrors, &total.NewWarnings, is)
			pv.Issues = append(pv.Issues, is)
		}
		sort.SliceStable(pv.Issues, func(x, y int) bool {
			a, c := pv.Issues[x], pv.Issues[y]
			if a.IsNew != c.IsNew {
				return a.IsNew
			}
			if a.Severity != c.Severity {
				return a.Severity == model.SeverityError
			}
			if an, cn := deref(a.NodeID), deref(c.NodeID); an != cn {
				return an < cn
			}
			return a.Message < c.Message
		})
		out = append(out, pv)
	}
	if len(out) == 0 {
		return
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PipelineID < out[j].PipelineID })
	rev.Validation = &model.Validation{Pipelines: out}
	rev.Summary.Validation = &total
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func count(errs, warns, newErrs, newWarns *int, is model.Issue) {
	if is.Severity == model.SeverityError {
		*errs++
		if is.IsNew {
			*newErrs++
		}
		return
	}
	*warns++
	if is.IsNew {
		*newWarns++
	}
}
