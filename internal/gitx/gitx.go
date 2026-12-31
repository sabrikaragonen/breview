// Package gitx is a thin wrapper around the git binary.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/model"
)

// Repo is a git repository (or worktree) on disk.
type Repo struct {
	Dir string
	// Lock, when set, serialises operations that mutate the repository
	// (fetch, worktree add/remove) with other users of the same clone. It
	// returns the unlock function. Read-only commands never take it. Without it
	// a per-directory process-wide mutex is used.
	Lock func() func()
}

// LockClone takes the repository lock for work outside gitx (e.g. cloning).
func (r Repo) LockClone() func() { return r.lock() }

var (
	dirLocksMu sync.Mutex
	dirLocks   = map[string]*sync.Mutex{}
)

// lock serialises mutating operations: through Lock when set, otherwise per
// repository directory within this process (worktree setup edits the shared
// .git/config, so two at once on one clone can collide).
func (r Repo) lock() func() {
	if r.Lock != nil {
		return r.Lock()
	}
	dirLocksMu.Lock()
	l := dirLocks[r.Dir]
	if l == nil {
		l = &sync.Mutex{}
		dirLocks[r.Dir] = l
	}
	dirLocksMu.Unlock()
	l.Lock()
	return l.Unlock
}

func (r Repo) run(ctx context.Context, args ...string) (string, error) {
	full := append([]string{"-C", r.Dir, "-c", "core.quotepath=off"}, args...)
	cmd, cancel := auth.Command(ctx, auth.Git, "git", full...)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("git was not found on PATH; please install git")
		}
		auth.Note(ctx, stderr.String())
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, auth.Redact(ctx, strings.TrimSpace(stderr.String())))
	}
	return stdout.String(), nil
}

// Clone clones url into dir, which must not exist. It clones next to dir and
// renames, so that a killed or failed clone never leaves a half repository.
func Clone(ctx context.Context, url, dir string) error {
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".clone-*")
	if err != nil {
		return fmt.Errorf("create clone dir: %w", err)
	}
	defer os.RemoveAll(tmp)
	cmd, cancel := auth.Command(ctx, auth.GitClone, "git", "clone", "--quiet", "--", url, tmp)
	defer cancel()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		auth.Note(ctx, stderr.String())
		return fmt.Errorf("git clone %s: %w: %s", url, err, auth.Redact(ctx, strings.TrimSpace(stderr.String())))
	}
	return os.Rename(tmp, dir)
}

// Rev resolves a ref to a full commit SHA.
func (r Repo) Rev(ctx context.Context, ref string) (string, error) {
	out, err := r.run(ctx, "rev-parse", "--verify", ref+"^{commit}")
	return strings.TrimSpace(out), err
}

// MergeBase returns the best common ancestor of two commits.
func (r Repo) MergeBase(ctx context.Context, a, b string) (string, error) {
	out, err := r.run(ctx, "merge-base", a, b)
	return strings.TrimSpace(out), err
}

// Parents returns the parent commit SHAs of a commit.
func (r Repo) Parents(ctx context.Context, sha string) ([]string, error) {
	out, err := r.run(ctx, "rev-list", "--parents", "-n", "1", sha)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return nil, nil
	}
	return fields[1:], nil
}

// Fetch runs a single `git fetch <remote> <refspecs...>`.
func (r Repo) Fetch(ctx context.Context, remote string, refspecs ...string) error {
	defer r.lock()()
	_, err := r.run(ctx, append([]string{"fetch", "--quiet", remote}, refspecs...)...)
	return err
}

// HasCommit reports whether the commit exists locally.
func (r Repo) HasCommit(ctx context.Context, sha string) bool {
	_, err := r.run(ctx, "cat-file", "-e", sha+"^{commit}")
	return err == nil
}

// PipelineFiles lists the repo-relative paths of every pipeline.yml/pipeline.yaml
// at a commit, without a checkout.
func (r Repo) PipelineFiles(ctx context.Context, sha string) ([]string, error) {
	out, err := r.run(ctx, "ls-tree", "-r", "--name-only", "-z", sha)
	if err != nil {
		return nil, err
	}
	var res []string
	for _, p := range strings.Split(out, "\x00") {
		base := p[strings.LastIndex(p, "/")+1:]
		if base == "pipeline.yml" || base == "pipeline.yaml" {
			res = append(res, p)
		}
	}
	return res, nil
}

// Show returns the content of path at the given commit.
func (r Repo) Show(ctx context.Context, sha, path string) (string, error) {
	return r.run(ctx, "show", sha+":"+path)
}

// AddWorktree checks out sha as a detached worktree at dir. When dirs is not
// empty only those directories (plus, in cone mode, the files at the repo
// root) are materialised via a sparse checkout that is local to the new
// worktree; the main clone is never made sparse.
func (r Repo) AddWorktree(ctx context.Context, dir, sha string, dirs []string) error {
	defer r.lock()()
	if len(dirs) == 0 {
		_, err := r.run(ctx, "worktree", "add", "--detach", "--force", dir, sha)
		return err
	}
	if _, err := r.run(ctx, "worktree", "add", "--no-checkout", "--detach", "--force", dir, sha); err != nil {
		return err
	}
	wt := Repo{Dir: dir}
	if _, err := wt.run(ctx, append([]string{"sparse-checkout", "set", "--cone", "--"}, dirs...)...); err != nil {
		return err
	}
	_, err := wt.run(ctx, "checkout", "--force", "--detach", sha)
	return err
}

// RemoveWorktree removes a worktree created by AddWorktree.
func (r Repo) RemoveWorktree(ctx context.Context, dir string) error {
	defer r.lock()()
	_, err := r.run(ctx, "worktree", "remove", "--force", dir)
	return err
}

// PruneWorktrees runs `git worktree prune`.
func (r Repo) PruneWorktrees(ctx context.Context) error {
	defer r.lock()()
	_, err := r.run(ctx, "worktree", "prune")
	return err
}

// Diff returns per-file diffs between two commits, with rename detection.
func (r Repo) Diff(ctx context.Context, base, head string) ([]model.FileDiff, error) {
	status, err := r.run(ctx, "diff", "--find-renames", "--name-status", "-z", base, head)
	if err != nil {
		return nil, err
	}
	entries := parseNameStatus(status)
	patch, err := r.run(ctx, "diff", "--find-renames", "--no-color", "--no-ext-diff", base, head)
	if err != nil {
		return nil, err
	}
	patches := splitPatch(patch)
	if len(patches) != len(entries) {
		return nil, fmt.Errorf("git diff: %d name-status entries but %d patches", len(entries), len(patches))
	}
	for i := range entries {
		fillPatch(&entries[i], patches[i])
	}
	return entries, nil
}

func parseNameStatus(s string) []model.FileDiff {
	parts := strings.Split(s, "\x00")
	var out []model.FileDiff
	for i := 0; i < len(parts); {
		code := parts[i]
		if code == "" {
			i++
			continue
		}
		switch code[0] {
		case 'R', 'C':
			if i+2 >= len(parts) {
				return out
			}
			st := "renamed"
			if code[0] == 'C' {
				st = "added"
			}
			out = append(out, model.FileDiff{Path: parts[i+2], OldPath: parts[i+1], Status: st})
			i += 3
		default:
			if i+1 >= len(parts) {
				return out
			}
			st := "modified"
			switch code[0] {
			case 'A':
				st = "added"
			case 'D':
				st = "removed"
			}
			out = append(out, model.FileDiff{Path: parts[i+1], Status: st})
			i += 2
		}
	}
	return out
}

// splitPatch splits a multi-file unified diff on "diff --git" header lines.
func splitPatch(p string) []string {
	var out []string
	if p == "" {
		return out
	}
	idx := 0
	for {
		next := strings.Index(p[idx+1:], "\ndiff --git ")
		if next < 0 {
			out = append(out, p[idx:])
			return out
		}
		end := idx + 1 + next + 1
		out = append(out, p[idx:end])
		idx = end
	}
}

func fillPatch(f *model.FileDiff, patch string) {
	if strings.Contains(patch, "\nBinary files ") || strings.Contains(patch, "\nGIT binary patch") {
		f.Binary = true
		for _, line := range strings.Split(patch, "\n") {
			if strings.HasPrefix(line, "index ") {
				f.BlobIDs = strings.TrimPrefix(line, "index ")
				break
			}
		}
		return
	}
	f.Patch = patch
	inHunk := false
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case !inHunk:
		case strings.HasPrefix(line, "+"):
			f.Additions++
		case strings.HasPrefix(line, "-"):
			f.Deletions++
		}
	}
}
