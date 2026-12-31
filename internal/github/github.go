// Package github talks to GitHub through the gh CLI and manages the local clone cache.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
)

// PRRef identifies a pull request. Repo is empty for a bare PR number.
type PRRef struct {
	Repo   string // "owner/repo"
	Number int
}

var (
	urlRe   = regexp.MustCompile(`^https?://github\.com/([^/\s]+)/([^/\s]+)/pull/(\d+)(?:[/?#].*)?$`)
	shortRe = regexp.MustCompile(`^([^/\s#]+)/([^/\s#]+)#(\d+)$`)
	numRe   = regexp.MustCompile(`^#?(\d+)$`)
)

// ParseRef parses a PR URL, "owner/repo#123" or a bare number.
func ParseRef(s string) (PRRef, error) {
	s = strings.TrimSpace(s)
	if m := urlRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[3])
		return PRRef{Repo: m[1] + "/" + m[2], Number: n}, nil
	}
	if m := shortRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[3])
		return PRRef{Repo: m[1] + "/" + m[2], Number: n}, nil
	}
	if m := numRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		return PRRef{Number: n}, nil
	}
	return PRRef{}, fmt.Errorf("cannot parse %q: expected a PR URL, owner/repo#123 or a number", s)
}

func gh(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd, cancel := auth.Command(ctx, auth.Gh, "gh", args...)
	defer cancel()
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("the GitHub CLI (gh) was not found on PATH; install it from https://cli.github.com and run `gh auth login`")
		}
		auth.Note(ctx, stderr.String())
		return nil, fmt.Errorf("gh %s: %w: %s", strings.Join(args, " "), err, auth.Redact(ctx, strings.TrimSpace(stderr.String())))
	}
	return stdout.Bytes(), nil
}

// CurrentRepo resolves "owner/repo" for the repository in the working directory.
func CurrentRepo(ctx context.Context) (string, error) {
	out, err := gh(ctx, "", "repo", "view", "--json", "nameWithOwner")
	if err != nil {
		return "", fmt.Errorf("resolve repo from current directory (pass a full PR URL instead): %w", err)
	}
	var v struct {
		NameWithOwner string `json:"nameWithOwner"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.NameWithOwner == "" {
		return "", fmt.Errorf("unexpected gh repo view output: %s", out)
	}
	return v.NameWithOwner, nil
}

// PRInfo is the PR metadata returned by one GitHub API call.
type PRInfo struct {
	Repo        string
	Number      int
	Title       string
	URL         string
	Body        string
	Author      string
	State       string // OPEN | MERGED | CLOSED
	BaseRef     string
	HeadRef     string
	BaseSha     string
	HeadSha     string
	MergeCommit string // merge_commit_sha; only meaningful for merged PRs
}

// GetPR loads PR metadata with a single `gh api` call.
func GetPR(ctx context.Context, ref PRRef) (PRInfo, error) {
	out, err := gh(ctx, "", "api", fmt.Sprintf("repos/%s/pulls/%d", ref.Repo, ref.Number))
	if err != nil {
		return PRInfo{}, fmt.Errorf("fetch PR metadata: %w", err)
	}
	return decodePR(ref, out)
}

func decodePR(ref PRRef, data []byte) (PRInfo, error) {
	var v struct {
		Number         int    `json:"number"`
		Title          string `json:"title"`
		HTMLURL        string `json:"html_url"`
		Body           string `json:"body"`
		State          string `json:"state"`
		Merged         bool   `json:"merged"`
		MergeCommitSha string `json:"merge_commit_sha"`
		User           struct {
			Login string `json:"login"`
		} `json:"user"`
		Head struct {
			Ref string `json:"ref"`
			Sha string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
			Sha string `json:"sha"`
		} `json:"base"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return PRInfo{}, fmt.Errorf("decode PR metadata: %w", err)
	}
	if v.Head.Sha == "" || v.Base.Sha == "" {
		return PRInfo{}, errors.New("PR metadata is missing head/base commits")
	}
	info := PRInfo{
		Repo: ref.Repo, Number: v.Number, Title: v.Title, URL: v.HTMLURL, Body: v.Body,
		Author: v.User.Login, State: "OPEN", BaseRef: v.Base.Ref, HeadRef: v.Head.Ref,
		BaseSha: v.Base.Sha, HeadSha: v.Head.Sha,
	}
	switch {
	case v.Merged:
		info.State, info.MergeCommit = "MERGED", v.MergeCommitSha
	case v.State == "closed":
		info.State = "CLOSED"
	}
	return info, nil
}

// Prepare makes sure a cached clone exists and contains the base and head
// commits (fetching both in one `git fetch` only when one is missing) and
// returns the repo with the PR's BaseSha/HeadSha. lock serialises the
// clone-mutating steps with other users of the same clone (may be nil).
func Prepare(ctx context.Context, info PRInfo, lock func() func(), logf func(string, ...any)) (gitx.Repo, model.PR, error) {
	pr := model.PR{
		Number: info.Number, Title: info.Title, URL: info.URL, Author: info.Author, Repo: info.Repo,
		State: info.State, Body: info.Body, BaseRef: info.BaseRef, HeadRef: info.HeadRef,
		BaseSha: info.BaseSha, HeadSha: info.HeadSha,
	}
	cache, err := appdirs.Cache()
	if err != nil {
		return gitx.Repo{}, pr, fmt.Errorf("locate cache dir: %w", err)
	}
	dir := filepath.Join(cache, "repos", filepath.FromSlash(info.Repo))
	repo := gitx.Repo{Dir: dir, Lock: lock}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if err := cloneOnce(ctx, repo, info.Repo, logf); err != nil {
			return repo, pr, err
		}
	}
	if !repo.HasCommit(ctx, pr.BaseSha) || !repo.HasCommit(ctx, pr.HeadSha) {
		t0 := time.Now()
		logf("fetching %s and pull/%d/head", pr.BaseRef, pr.Number)
		err := repo.Fetch(ctx, "origin",
			fmt.Sprintf("+refs/heads/%s:refs/breview/%d/base", pr.BaseRef, pr.Number),
			fmt.Sprintf("+pull/%d/head:refs/breview/%d/head", pr.Number, pr.Number))
		if err != nil {
			return repo, pr, fmt.Errorf("fetch PR: %w", err)
		}
		logf("fetched in %.1fs", time.Since(t0).Seconds())
		for _, sha := range []string{pr.BaseSha, pr.HeadSha} {
			if !repo.HasCommit(ctx, sha) {
				return repo, pr, fmt.Errorf("commit %s is not available after fetching", sha)
			}
		}
	} else {
		logf("base and head commits already present locally, no fetch needed")
	}
	pr = newestBase(ctx, repo, pr)
	pr = adjustMerged(ctx, repo, pr, info.MergeCommit, logf)
	return repo, pr, nil
}

// newestBase guards against GitHub's recorded base.sha being older than the
// base commits the PR branch has since merged in: diffing from that older
// point would show the base branch's own changes as part of the PR. Among the
// base tips known locally it picks the one whose merge base with the head is
// the most recent.
func newestBase(ctx context.Context, repo gitx.Repo, pr model.PR) model.PR {
	if pr.State != "OPEN" {
		return pr
	}
	best, err := repo.MergeBase(ctx, pr.BaseSha, pr.HeadSha)
	if err != nil {
		return pr
	}
	for _, ref := range []string{
		fmt.Sprintf("refs/breview/%d/base", pr.Number),
		"refs/remotes/origin/" + pr.BaseRef,
	} {
		tip, err := repo.Rev(ctx, ref)
		if err != nil {
			continue
		}
		mb, err := repo.MergeBase(ctx, tip, pr.HeadSha)
		if err != nil || mb == best {
			continue
		}
		// mb is newer when the current best is one of its ancestors.
		if anc, err := repo.MergeBase(ctx, best, mb); err == nil && anc == best {
			best, pr.BaseSha = mb, tip
		}
	}
	return pr
}

// adjustMerged handles a merged (non-squash) PR whose head is already inside
// the base commit, so the merge base would equal the head and the diff would be
// empty: the original sides are recovered from the merge commit's parents.
func adjustMerged(ctx context.Context, repo gitx.Repo, pr model.PR, mergeCommit string, logf func(string, ...any)) model.PR {
	if pr.State != "MERGED" || mergeCommit == "" {
		return pr
	}
	if mb, err := repo.MergeBase(ctx, pr.BaseSha, pr.HeadSha); err != nil || mb != pr.HeadSha {
		return pr
	}
	if parents, err := repo.Parents(ctx, mergeCommit); err == nil && len(parents) == 2 {
		logf("PR is merged; using merge commit %s parents", mergeCommit[:min(8, len(mergeCommit))])
		pr.BaseSha, pr.HeadSha = parents[0], parents[1]
	}
	return pr
}

func cloneOnce(ctx context.Context, repo gitx.Repo, slug string, logf func(string, ...any)) error {
	defer repo.LockClone()()
	if _, err := os.Stat(filepath.Join(repo.Dir, ".git")); err == nil {
		return nil // another request finished the clone while we waited
	}
	logf("cloning %s into %s (first run only)", slug, repo.Dir)
	if err := os.MkdirAll(filepath.Dir(repo.Dir), 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}
	if auth.IsHosted() {
		// Plain git, so the token travels the same way as for every fetch.
		if err := gitx.Clone(ctx, "https://github.com/"+slug+".git", repo.Dir); err != nil {
			return fmt.Errorf("clone repository: %w", err)
		}
		return nil
	}
	if _, err := gh(ctx, "", "repo", "clone", slug, repo.Dir); err != nil {
		return fmt.Errorf("clone repository: %w", err)
	}
	return nil
}

// ListPRs lists pull requests of repo. state is open, merged, closed or all.
// repo must already be validated by the caller.
func ListPRs(ctx context.Context, repo, state, query string, limit int) ([]model.PRSummary, error) {
	args := []string{
		"pr", "list", "--repo", repo, "--state", state, "--limit", strconv.Itoa(limit), "--json",
		"number,title,url,author,state,isDraft,baseRefName,headRefName,updatedAt,additions,deletions,changedFiles,reviewDecision,labels",
	}
	if query != "" {
		args = append(args, "--search", query)
	}
	out, err := gh(ctx, "", args...)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number         int    `json:"number"`
		Title          string `json:"title"`
		URL            string `json:"url"`
		State          string `json:"state"`
		IsDraft        bool   `json:"isDraft"`
		BaseRefName    string `json:"baseRefName"`
		HeadRefName    string `json:"headRefName"`
		UpdatedAt      string `json:"updatedAt"`
		Additions      int    `json:"additions"`
		Deletions      int    `json:"deletions"`
		ChangedFiles   int    `json:"changedFiles"`
		ReviewDecision string `json:"reviewDecision"`
		Author         struct {
			Login string `json:"login"`
		} `json:"author"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("decode gh pr list output: %w", err)
	}
	prs := make([]model.PRSummary, 0, len(raw))
	for _, v := range raw {
		labels := make([]string, 0, len(v.Labels))
		for _, l := range v.Labels {
			labels = append(labels, l.Name)
		}
		prs = append(prs, model.PRSummary{
			Repo: repo, Number: v.Number, Title: v.Title, URL: v.URL, Author: v.Author.Login, State: v.State,
			IsDraft: v.IsDraft, BaseRef: v.BaseRefName, HeadRef: v.HeadRefName, UpdatedAt: v.UpdatedAt,
			Additions: v.Additions, Deletions: v.Deletions, ChangedFiles: v.ChangedFiles,
			ReviewDecision: v.ReviewDecision, Labels: labels,
		})
	}
	return prs, nil
}
