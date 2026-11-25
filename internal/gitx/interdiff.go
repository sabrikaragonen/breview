package gitx

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// IsAncestor reports whether a is an ancestor of (or equal to) b. Both must exist.
func (r Repo) IsAncestor(ctx context.Context, a, b string) (bool, error) {
	_, err := r.run(ctx, "merge-base", "--is-ancestor", a, b)
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// DiffPath returns the diff of one file between two commits. A file that is
// identical on both sides yields an empty Patch. path is taken literally (no
// pathspec magic); it must already be validated as repo-relative.
func (r Repo) DiffPath(ctx context.Context, from, to, path string) (model.FileDiff, error) {
	spec := ":(literal)" + path
	patch, err := r.run(ctx, "diff", "--no-color", "--no-ext-diff", "--find-renames", from, to, "--", spec)
	if err != nil {
		return model.FileDiff{}, err
	}
	f := model.FileDiff{Path: path, Status: "modified"}
	switch {
	case strings.Contains(patch, "\nnew file mode "):
		f.Status = "added"
	case strings.Contains(patch, "\ndeleted file mode "):
		f.Status = "removed"
	}
	if patch != "" {
		fillPatch(&f, patch)
	}
	return f, nil
}

// maxCommits bounds a commit listing.
const maxCommits = 200

// Commits lists the commits reachable from to but not from from, oldest first.
func (r Repo) Commits(ctx context.Context, from, to string) ([]model.CommitInfo, error) {
	out, err := r.run(ctx, "log", "--reverse", fmt.Sprintf("--max-count=%d", maxCommits),
		"--format=%H%x1f%h%x1f%s%x1f%an%x1f%cI%x1e", from+".."+to)
	if err != nil {
		return nil, err
	}
	res := []model.CommitInfo{}
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.Trim(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.Split(rec, "\x1f")
		if len(f) != 5 {
			continue
		}
		res = append(res, model.CommitInfo{Sha: f[0], ShortSha: f[1], Message: f[2], Author: f[3], CommittedAt: f[4]})
	}
	return res, nil
}
