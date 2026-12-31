package bruin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/auth"
)

// Validation severities as printed by `bruin validate -o json`.
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
)

// PipelineLevelAsset is the "asset" key bruin uses for issues that belong to no
// asset (for example a dependency cycle).
const PipelineLevelAsset = "_pipeline"

// ValidateIssue is one entry of the `issues` map of `bruin validate -o json`.
// bruin does not print the name of the rule that raised an issue.
type ValidateIssue struct {
	Pipeline    string // name of the pipeline the entry came from
	Asset       string // asset name, or PipelineLevelAsset
	Description string
	Context     []string
	Severity    string // critical | warning
}

// ValidateRunner runs `bruin validate` for one pipeline directory and returns
// its stdout. A non-nil error with non-empty stdout is tolerated: bruin exits 1
// together with a JSON {"error": ...} body when it cannot load the pipeline.
type ValidateRunner func(ctx context.Context, bin string, args []string, dir string) (stdout []byte, err error)

// ExecValidate is the real ValidateRunner. It disables telemetry so that a
// review never talks to the network on bruin's behalf.
func ExecValidate(ctx context.Context, bin string, args []string, dir string) ([]byte, error) {
	cmd, cancel := auth.Command(ctx, auth.Bruin, bin, args...)
	defer cancel()
	cmd.Dir = dir
	if cmd.Env == nil { // local mode; hosted mode sets its own scrubbed environment
		cmd.Env = append(os.Environ(), "TELEMETRY_OPTOUT=1")
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if stdout.Len() > 0 {
			return stdout.Bytes(), err
		}
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// emptyConfig is a .bruin.yml without connections. Passing it with --config-file
// means validation never reads the repository's own .bruin.yml (which may hold
// real credentials) and so cannot reach a warehouse.
const emptyConfig = "default_environment: default\nenvironments:\n  default:\n    connections: {}\n"

// ValidateArgs are the arguments for validating the pipeline in dir.
//
// --fast runs only the rules that need no connection: without it bruin dry-runs
// every query against the asset's warehouse (measured: it opens a BigQuery
// request), which needs credentials and network. --config-file pins an empty
// configuration for the same reason. -o json is parsed from stdout; the exit
// code is 0 even when critical issues are found, so it is not consulted.
func ValidateArgs(dir, configFile string) []string {
	return []string{"validate", dir, "-o", "json", "--fast", "--config-file", configFile}
}

// ValidateOpts configures ValidateDirs.
type ValidateOpts struct {
	Bin     string         // bruin binary; resolved with Binary when empty
	Run     ValidateRunner // ExecValidate when nil
	Timeout time.Duration  // per pipeline; 60s when zero
	// Sem bounds concurrent validations across calls; a private one of Workers
	// slots is used when nil.
	Sem     chan struct{}
	Workers int
}

// ValidateResult is the outcome of validating one pipeline directory.
type ValidateResult struct {
	Dir     string // repo-relative pipeline directory
	Issues  []ValidateIssue
	Err     string // non-empty on a crash, timeout or unloadable pipeline
	Elapsed time.Duration
}

// ValidateDirs validates every repo-relative pipeline directory under root with
// a bounded pool. It never fails as a whole: problems are reported per
// directory in ValidateResult.Err.
func ValidateDirs(ctx context.Context, root string, dirs []string, o ValidateOpts) []ValidateResult {
	results := make([]ValidateResult, len(dirs))
	for i, d := range dirs {
		results[i].Dir = d
	}
	bin := o.Bin
	if bin == "" {
		var err error
		if bin, err = Binary(); err != nil {
			for i := range results {
				results[i].Err = err.Error()
			}
			return results
		}
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolved = root
	}
	cfg, err := os.CreateTemp("", "breview-bruin-*.yml")
	if err == nil {
		_, werr := cfg.WriteString(emptyConfig)
		cerr := cfg.Close()
		defer os.Remove(cfg.Name())
		err = errors.Join(werr, cerr)
	}
	if err != nil {
		for i := range results {
			results[i].Err = fmt.Sprintf("prepare validation config: %v", err)
		}
		return results
	}
	run := o.Run
	if run == nil {
		run = ExecValidate
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	sem := o.Sem
	if sem == nil {
		sem = make(chan struct{}, max(o.Workers, 1))
	}
	var wg sync.WaitGroup
	for i, d := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			abs := filepath.Join(resolved, filepath.FromSlash(d))
			t0 := time.Now()
			vctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			issues, verr := validateOne(vctx, run, bin, abs, cfg.Name(), timeout)
			results[i].Elapsed = time.Since(t0)
			if verr != nil {
				msg := strings.ReplaceAll(verr.Error(), resolved+string(filepath.Separator), "")
				results[i].Err = strings.ReplaceAll(msg, root+string(filepath.Separator), "")
				return
			}
			for j := range issues {
				issues[j].Description = strings.ReplaceAll(issues[j].Description, resolved+string(filepath.Separator), "")
			}
			results[i].Issues = issues
		}()
	}
	wg.Wait()
	return results
}

func validateOne(ctx context.Context, run ValidateRunner, bin, dir, cfg string, timeout time.Duration) (issues []ValidateIssue, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("validation crashed: %v", r)
		}
	}()
	out, runErr := run(ctx, bin, ValidateArgs(dir, cfg), dir)
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("bruin validate timed out after %s", timeout.Round(time.Second))
		}
		return nil, ctx.Err()
	}
	issues, decErr := DecodeValidate(out)
	switch {
	case decErr == nil:
		return issues, nil
	case runErr != nil && len(bytes.TrimSpace(out)) == 0:
		return nil, fmt.Errorf("bruin validate failed: %w", runErr)
	default:
		return nil, decErr
	}
}

// DecodeValidate decodes the stdout of `bruin validate <dir> -o json`: an array
// with one {pipeline, issues} object per pipeline found under the directory,
// or {"error": "..."} when the pipeline cannot be loaded.
func DecodeValidate(out []byte) ([]ValidateIssue, error) {
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil, errors.New("bruin validate printed nothing")
	}
	if out[0] == '{' {
		var e struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(out, &e); err != nil {
			return nil, fmt.Errorf("decode bruin validate output: %w", err)
		}
		if e.Error == "" {
			return nil, errors.New("unexpected bruin validate output")
		}
		return nil, errors.New(e.Error)
	}
	var entries []struct {
		Pipeline string `json:"pipeline"`
		Issues   map[string][]struct {
			Asset       string   `json:"asset"`
			Description string   `json:"description"`
			Context     []string `json:"context"`
			Severity    string   `json:"severity"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(out, &entries); err != nil {
		return nil, fmt.Errorf("decode bruin validate output: %w", err)
	}
	issues := []ValidateIssue{}
	for _, e := range entries {
		for key, list := range e.Issues {
			for _, is := range list {
				asset := is.Asset
				if asset == "" {
					asset = key
				}
				issues = append(issues, ValidateIssue{
					Pipeline: e.Pipeline, Asset: asset, Description: is.Description,
					Context: is.Context, Severity: is.Severity,
				})
			}
		}
	}
	return issues, nil
}

var ruleTable = []struct {
	re   *regexp.Regexp
	rule string
}{
	{regexp.MustCompile(`^Dependency '.*' does not exist`), "dependency-exists"},
	{regexp.MustCompile(`^Assets cannot have empty dependencies`), "dependency-exists"},
	{regexp.MustCompile(`tables that are referenced in the query but not included in the 'depends'`), "used-tables-in-depends"},
	{regexp.MustCompile(`^failed to get missing dependencies`), "used-tables-in-depends"},
	{regexp.MustCompile(`has a cycle with dependencies`), "acyclic-pipeline"},
	{regexp.MustCompile(`^Asset name '.*' is not unique`), "task-name-unique"},
	{regexp.MustCompile(`^Hooks are currently supported only for SQL assets`), "script-hooks-unsupported"},
	{regexp.MustCompile(`^Invalid cron schedule`), "valid-pipeline-schedule"},
	{regexp.MustCompile(`^start_date must be in the format`), "valid-start-date"},
	{regexp.MustCompile(`^start date .* is after end date`), "valid-time-interval"},
	{regexp.MustCompile(`^Invalid asset type`), "valid-task-type"},
	{regexp.MustCompile(`^Duplicate column name`), "duplicate-column-names"},
	{regexp.MustCompile(`^Duplicate (asset )?tag`), "duplicate-tags"},
	{regexp.MustCompile(`^Materialization strategy|^Incremental (key|predicate)|^DDL strategy|materialization`), "materialization-config"},
	{regexp.MustCompile(`^Ingestr assets|ingestr`), "valid-ingestr"},
	{regexp.MustCompile(`^Seed file|^Unsupported seed|^Spark seed|seed asset`), "valid-seed"},
	{regexp.MustCompile(`foreign key|relationships check`), "valid-column-metadata"},
	{regexp.MustCompile(`^Assets directory does not exist`), "assets-directory-exist"},
	{regexp.MustCompile(`^Invalid query found`), "query-validation"},
}

// InferRule names the validation rule behind a bruin issue. bruin's JSON output
// omits the rule, so it is recovered from the message for the common rules and
// is "validate" for the rest. It only labels issues and keys the new-vs-
// pre-existing comparison together with the asset and the message.
func InferRule(description string) string {
	for _, r := range ruleTable {
		if r.re.MatchString(description) {
			return r.rule
		}
	}
	return "validate"
}
