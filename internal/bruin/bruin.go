// Package bruin runs `bruin internal parse-pipeline` and decodes its output.
package bruin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/sabrikaragonen/breview/internal/auth"
)

type Upstream struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type Materialization struct {
	Type     string `json:"type"`
	Strategy string `json:"strategy"`
}

type fileRef struct {
	Path string `json:"path"`
}

// Asset is a parsed asset. Raw keeps the whole decoded JSON object so that
// the diff logic can compare every field generically.
type Asset struct {
	Name            string          `json:"name"`
	Type            string          `json:"type"`
	Description     string          `json:"description"`
	Connection      string          `json:"connection"`
	Owner           string          `json:"owner"`
	Materialization Materialization `json:"materialization"`
	Upstreams       []Upstream      `json:"upstreams"`
	DefinitionFile  fileRef         `json:"definition_file"`
	ExecutableFile  fileRef         `json:"executable_file"`

	Raw map[string]any `json:"-"`
}

func (a *Asset) UnmarshalJSON(data []byte) error {
	type plain Asset
	if err := json.Unmarshal(data, (*plain)(a)); err != nil {
		return err
	}
	return json.Unmarshal(data, &a.Raw)
}

// Pipeline is a parsed pipeline.
type Pipeline struct {
	Name           string  `json:"name"`
	DefinitionFile fileRef `json:"definition_file"`
	Assets         []Asset `json:"assets"`
}

// EnvPath names the environment variable that selects the bruin binary.
const EnvPath = "BREVIEW_BRUIN_PATH"

const installHint = "install it from https://github.com/bruin-data/bruin or point " + EnvPath + " at the binary"

// Binary resolves the bruin executable: $BREVIEW_BRUIN_PATH when set,
// otherwise `bruin` on PATH.
func Binary() (string, error) { return ResolveBinary(os.Getenv, exec.LookPath) }

// ResolveBinary is Binary with injectable environment and PATH lookups.
func ResolveBinary(getenv func(string) string, lookPath func(string) (string, error)) (string, error) {
	if p := getenv(EnvPath); p != "" {
		resolved, err := lookPath(p)
		if err != nil {
			return "", fmt.Errorf("%s=%q is not a usable bruin binary (%v); fix or unset it", EnvPath, p, err)
		}
		return resolved, nil
	}
	resolved, err := lookPath("bruin")
	if err != nil {
		return "", fmt.Errorf("the bruin CLI was not found on PATH; %s", installHint)
	}
	return resolved, nil
}

// Result is the outcome of parsing one pipeline directory. Paths are
// repo-relative (slash separated).
type Result struct {
	Dir     string // repo-relative pipeline directory ("." for the repo root)
	DefFile string // repo-relative path of pipeline.yml / pipeline.yaml
	// Pipeline is nil when parsing failed; Err then holds the reason.
	Pipeline *Pipeline
	Err      string
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, ".venv": true, "venv": true,
	"__pycache__": true, ".tox": true, ".idea": true, ".mypy_cache": true,
}

// PipelineDefs filters repo-relative file paths down to pipeline definition
// files (pipeline.yml / pipeline.yaml), ignoring vendored directories.
func PipelineDefs(paths []string) []string {
	var out []string
outer:
	for _, p := range paths {
		parts := strings.Split(p, "/")
		if last := parts[len(parts)-1]; last != "pipeline.yml" && last != "pipeline.yaml" {
			continue
		}
		for _, d := range parts[:len(parts)-1] {
			if skipDirs[d] {
				continue outer
			}
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ParseDefs parses the pipelines whose definition files (repo-relative) are
// given, under root, with a bounded worker pool.
func ParseDefs(ctx context.Context, root string, defs []string, workers int) ([]Result, error) {
	return parseDefs(ctx, root, defs, workers)
}

// ParseColumnDefs is ParseDefs with `--column-lineage`: the assets then carry
// per-column upstream references (see Asset.ColumnLineage).
func ParseColumnDefs(ctx context.Context, root string, defs []string, workers int) ([]Result, error) {
	return parseDefs(ctx, root, defs, workers, "--column-lineage")
}

func parseDefs(ctx context.Context, root string, defs []string, workers int, extra ...string) ([]Result, error) {
	bin, err := Binary()
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", root, err)
	}
	if workers < 1 {
		workers = 1
	}
	results := make([]Result, len(defs))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, def := range defs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			dir := path.Dir(def)
			res := Result{Dir: dir, DefFile: def}
			p, perr := parse(ctx, bin, resolved, filepath.Join(resolved, filepath.FromSlash(dir)), extra...)
			if perr != nil {
				// Show repo-relative paths; the checkout is a temp dir.
				msg := strings.ReplaceAll(perr.Error(), resolved+string(filepath.Separator), "")
				res.Err = strings.ReplaceAll(msg, root+string(filepath.Separator), "")
			} else {
				res.Pipeline = p
			}
			results[i] = res
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// Parse runs `bruin internal parse-pipeline dir` and makes all paths relative to root.
func Parse(ctx context.Context, root, dir string) (*Pipeline, error) {
	bin, err := Binary()
	if err != nil {
		return nil, err
	}
	return parse(ctx, bin, root, dir)
}

func parse(ctx context.Context, bin, root, dir string, extra ...string) (*Pipeline, error) {
	args := append([]string{"internal", "parse-pipeline"}, extra...)
	cmd, cancel := auth.Command(ctx, auth.Bruin, bin, append(args, dir)...)
	defer cancel()
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	p, err := decode(stdout.Bytes(), root)
	if err == nil {
		return p, nil
	}
	if runErr != nil && stdout.Len() == 0 {
		return nil, fmt.Errorf("bruin parse-pipeline failed: %w: %s", runErr, strings.TrimSpace(stderr.String()))
	}
	return nil, err
}

func decode(out []byte, root string) (*Pipeline, error) {
	var probe struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return nil, fmt.Errorf("decode bruin output: %w", err)
	}
	if probe.Error != "" {
		return nil, errors.New(probe.Error)
	}
	var p Pipeline
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, fmt.Errorf("decode pipeline: %w", err)
	}
	p.DefinitionFile.Path = Rel(root, p.DefinitionFile.Path)
	for i := range p.Assets {
		a := &p.Assets[i]
		a.DefinitionFile.Path = Rel(root, a.DefinitionFile.Path)
		a.ExecutableFile.Path = Rel(root, a.ExecutableFile.Path)
	}
	return &p, nil
}

// Rel converts an absolute path inside root to a repo-relative slash path.
// Empty and out-of-tree paths are returned unchanged (slash-normalised).
func Rel(root, p string) string {
	if p == "" || !filepath.IsAbs(p) {
		return filepath.ToSlash(p)
	}
	if rp, err := filepath.EvalSymlinks(p); err == nil {
		p = rp
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(rel)
}
