package review

import (
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/bruin"
	"github.com/sabrikaragonen/breview/internal/model"
)

func vres(dir string, issues ...bruin.ValidateIssue) bruin.ValidateResult {
	return bruin.ValidateResult{Dir: dir, Issues: issues, Elapsed: 120 * time.Millisecond}
}

func vissue(pipeline, asset, desc, sev string, ctx ...string) bruin.ValidateIssue {
	return bruin.ValidateIssue{Pipeline: pipeline, Asset: asset, Description: desc, Severity: sev, Context: ctx}
}

func parsed(dir, name string, assets ...string) bruin.Result {
	p := &bruin.Pipeline{Name: name}
	for _, a := range assets {
		p.Assets = append(p.Assets, bruin.Asset{Name: a, Type: "duckdb.sql"})
	}
	return bruin.Result{Dir: dir, DefFile: dir + "/pipeline.yml", Pipeline: p}
}

func attach(base, head []bruin.Result, bv, hv []bruin.ValidateResult) model.Review {
	rev := Compute(Input{Base: base, Head: head})
	attachValidation(&rev, base, head, bv, hv)
	return rev
}

func node(rev model.Review, id string) model.Node {
	for _, n := range rev.Nodes {
		if n.ID == id {
			return n
		}
	}
	return model.Node{}
}

func TestAttachValidationNewVersusPreExisting(t *testing.T) {
	base := []bruin.Result{parsed("p", "demo", "a", "b")}
	head := []bruin.Result{parsed("p", "demo", "a", "b", "c")}
	missing := "Dependency 'x' does not exist"
	bv := []bruin.ValidateResult{vres("p",
		vissue("demo", "a", missing, bruin.SeverityCritical),
		vissue("demo", "b", "Hooks are currently supported only for SQL assets.", bruin.SeverityWarning),
	)}
	hv := []bruin.ValidateResult{vres("p",
		vissue("demo", "a", missing, bruin.SeverityCritical),                                                                                                 // pre-existing
		vissue("demo", "b", "Hooks are currently supported only for SQL assets.", bruin.SeverityWarning),                                                     // pre-existing
		vissue("demo", "b", "Dependency 'y' does not exist", bruin.SeverityCritical),                                                                         // new error
		vissue("demo", "c", "There are some tables that are referenced in the query but not included in the 'depends' list.", bruin.SeverityWarning, "ds.a"), // new warning
		vissue("demo", bruin.PipelineLevelAsset, "The pipeline has a cycle with dependencies", bruin.SeverityCritical, "a ➜ b"),
		vissue("demo", "ghost", "refers to an asset that is not in the graph", bruin.SeverityWarning),
	)}
	rev := attach(base, head, bv, hv)

	if rev.Validation == nil || len(rev.Validation.Pipelines) != 1 {
		t.Fatalf("validation: %+v", rev.Validation)
	}
	pv := rev.Validation.Pipelines[0]
	if pv.PipelineID != "p" || pv.RanMs != 120 || pv.Error != "" || len(pv.Issues) != 6 {
		t.Fatalf("pipeline validation: %+v", pv)
	}
	// errors: a (pre-existing), b (new), the cycle (new); warnings: b, c (new), ghost (new).
	want := model.ValidationSummary{Errors: 3, Warnings: 3, NewErrors: 2, NewWarnings: 2}
	if *rev.Summary.Validation != want {
		t.Errorf("summary = %+v, want %+v", *rev.Summary.Validation, want)
	}
	if got := node(rev, "p::a").Issues; got == nil || *got != (model.NodeIssues{Errors: 1}) {
		t.Errorf("node a: %+v", got)
	}
	if got := node(rev, "p::b").Issues; got == nil || *got != (model.NodeIssues{Errors: 1, Warnings: 1, NewErrors: 1}) {
		t.Errorf("node b: %+v", got)
	}
	if got := node(rev, "p::c").Issues; got == nil || *got != (model.NodeIssues{Warnings: 1, NewWarnings: 1}) {
		t.Errorf("node c: %+v", got)
	}
	var cycle, ghost, onB *model.Issue
	for i := range pv.Issues {
		switch is := &pv.Issues[i]; {
		case is.Rule == "acyclic-pipeline":
			cycle = is
		case is.Message == "refers to an asset that is not in the graph":
			ghost = is
		case is.NodeID != nil && *is.NodeID == "p::b" && is.Rule == "dependency-exists":
			onB = is
		}
	}
	if cycle == nil || cycle.NodeID != nil || !cycle.IsNew || cycle.Severity != model.SeverityError ||
		cycle.Message != "The pipeline has a cycle with dependencies (a ➜ b)" {
		t.Errorf("pipeline-level issue: %+v", cycle)
	}
	if ghost == nil || ghost.NodeID != nil {
		t.Errorf("issue on an unknown asset must be pipeline-level: %+v", ghost)
	}
	if onB == nil || !onB.IsNew {
		t.Errorf("issue on b: %+v", onB)
	}
	// New issues sort first, errors before warnings.
	if !pv.Issues[0].IsNew || pv.Issues[0].Severity != model.SeverityError {
		t.Errorf("order: %+v", pv.Issues[0])
	}
	if last := pv.Issues[len(pv.Issues)-1]; last.IsNew {
		t.Errorf("pre-existing issues sort last: %+v", last)
	}
}

func TestAttachValidationAddedPipelineEverythingNew(t *testing.T) {
	head := []bruin.Result{parsed("n", "fresh", "a")}
	rev := attach(nil, head, nil, []bruin.ValidateResult{vres("n", vissue("fresh", "a", "boom", bruin.SeverityCritical))})
	if s := rev.Summary.Validation; s == nil || s.NewErrors != 1 {
		t.Errorf("summary: %+v", s)
	}
}

func TestAttachValidationBaseFailureMeansNothingIsNew(t *testing.T) {
	base := []bruin.Result{parsed("p", "demo", "a")}
	head := []bruin.Result{parsed("p", "demo", "a")}
	bv := []bruin.ValidateResult{{Dir: "p", Err: "bruin validate timed out after 30s"}}
	hv := []bruin.ValidateResult{vres("p", vissue("demo", "a", "boom", bruin.SeverityCritical))}
	rev := attach(base, head, bv, hv)
	pv := rev.Validation.Pipelines[0]
	if pv.BaseError == "" || pv.Issues[0].IsNew || rev.Summary.Validation.NewErrors != 0 || rev.Summary.Validation.Errors != 1 {
		t.Errorf("%+v / %+v", pv, rev.Summary.Validation)
	}
}

func TestAttachValidationHeadFailureIsPerPipelineError(t *testing.T) {
	base := []bruin.Result{parsed("p", "demo", "a"), parsed("q", "other", "z")}
	head := []bruin.Result{parsed("p", "demo", "a"), parsed("q", "other", "z")}
	hv := []bruin.ValidateResult{
		{Dir: "p", Err: "signal: killed"},
		vres("q", vissue("other", "z", "w", bruin.SeverityWarning)),
	}
	rev := attach(base, head, []bruin.ValidateResult{vres("p"), vres("q")}, hv)
	if len(rev.Validation.Pipelines) != 2 {
		t.Fatalf("%+v", rev.Validation)
	}
	p, q := rev.Validation.Pipelines[0], rev.Validation.Pipelines[1]
	if p.PipelineID != "p" || p.Error != "signal: killed" || len(p.Issues) != 0 {
		t.Errorf("p: %+v", p)
	}
	if q.Error != "" || len(q.Issues) != 1 || !q.Issues[0].IsNew {
		t.Errorf("q: %+v", q)
	}
	if rev.Summary.Validation.Warnings != 1 {
		t.Errorf("summary: %+v", rev.Summary.Validation)
	}
}

func TestAttachValidationRenamedPipelinePairsByName(t *testing.T) {
	base := []bruin.Result{parsed("old", "demo", "a")}
	head := []bruin.Result{parsed("new", "demo", "a")}
	bv := []bruin.ValidateResult{vres("old", vissue("demo", "a", "same", bruin.SeverityWarning))}
	hv := []bruin.ValidateResult{vres("new", vissue("demo", "a", "same", bruin.SeverityWarning))}
	rev := attach(base, head, bv, hv)
	if rev.Validation.Pipelines[0].PipelineID != "new" || rev.Summary.Validation.NewWarnings != 0 || rev.Summary.Validation.Warnings != 1 {
		t.Errorf("%+v %+v", rev.Validation, rev.Summary.Validation)
	}
}

func TestAttachValidationIgnoresNestedAndRemovedPipelines(t *testing.T) {
	base := []bruin.Result{parsed("p", "demo", "a"), parsed("gone", "gone", "g")}
	head := []bruin.Result{parsed("p", "demo", "a")}
	hv := []bruin.ValidateResult{vres("p",
		vissue("demo", "a", "mine", bruin.SeverityWarning),
		vissue("nested-pipeline", "a", "theirs", bruin.SeverityCritical))}
	rev := attach(base, head, []bruin.ValidateResult{vres("p"), vres("gone")}, hv)
	if len(rev.Validation.Pipelines) != 1 {
		t.Fatalf("removed pipeline reported: %+v", rev.Validation)
	}
	if is := rev.Validation.Pipelines[0].Issues; len(is) != 1 || is[0].Message != "mine" {
		t.Errorf("nested pipeline's issue leaked: %+v", is)
	}
}

func TestAttachValidationNotRun(t *testing.T) {
	head := []bruin.Result{parsed("p", "demo", "a")}
	rev := attach(nil, head, nil, nil)
	if rev.Validation != nil || rev.Summary.Validation != nil || node(rev, "p::a").Issues != nil {
		t.Error("nothing validated: the additive fields must stay empty")
	}
}

func TestValidateDirs(t *testing.T) {
	got := validateDirs([]string{"a/b/pipeline.yml", "a/b/pipeline.yaml", "pipeline.yml", "c/pipeline.yml"})
	if len(got) != 3 || got[0] != "a/b" || got[1] != "." || got[2] != "c" {
		t.Errorf("%v", got)
	}
}
