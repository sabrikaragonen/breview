package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
)

// Runner runs the gh CLI and returns its stdout; stderr is returned in the error text.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

func execGH(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, &ghError{err: err, stderr: stderr.String()}
	}
	return stdout.Bytes(), nil
}

type ghError struct {
	err    error
	stderr string
}

func (e *ghError) Error() string {
	if e.stderr != "" {
		return "gh: " + firstLine(e.stderr)
	}
	return "gh: " + e.err.Error()
}
func (e *ghError) Unwrap() error { return e.err }

// GH reads releases through the gh CLI, which works for a private repository
// with the user's login.
type GH struct {
	repo string
	run  Runner
}

// NewGH returns a gh-backed source; a nil run uses the real gh binary.
func NewGH(repo string, run Runner) *GH {
	if run == nil {
		run = execGH
	}
	return &GH{repo: repo, run: run}
}

type ghRelease struct {
	TagName     string    `json:"tagName"`
	Body        string    `json:"body"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt"`
	Assets      []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		URL  string `json:"url"`
	} `json:"assets"`
}

const ghFields = "tagName,body,url,publishedAt,assets"

func (g *GH) view(ctx context.Context, tag string) (Release, error) {
	args := []string{"release", "view"}
	if tag != "" {
		args = append(args, tag)
	}
	args = append(args, "--repo", g.repo, "--json", ghFields)
	out, err := g.run(ctx, args...)
	if err != nil {
		return Release{}, classify(err, err.Error())
	}
	var r ghRelease
	if err := json.Unmarshal(out, &r); err != nil || r.TagName == "" {
		return Release{}, fmt.Errorf("gh: unexpected release JSON: %v", err)
	}
	rel := Release{Tag: r.TagName, Notes: r.Body, URL: r.URL, PublishedAt: r.PublishedAt}
	for _, a := range r.Assets {
		rel.Assets = append(rel.Assets, Asset{Name: a.Name, Size: a.Size, URL: a.URL})
	}
	return rel, nil
}

// Latest implements Source.
func (g *GH) Latest(ctx context.Context) (Release, error) { return g.view(ctx, "") }

// Get implements Source.
func (g *GH) Get(ctx context.Context, tag string) (Release, error) { return g.view(ctx, tag) }

// Download implements Source.
func (g *GH) Download(ctx context.Context, rel Release, asset, dir string) (string, error) {
	if _, err := g.run(ctx, "release", "download", rel.Tag, "--repo", g.repo, "--dir", dir, "--pattern", asset, "--clobber"); err != nil {
		return "", classify(err, err.Error())
	}
	return filepath.Join(dir, asset), nil
}
