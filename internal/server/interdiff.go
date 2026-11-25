package server

import (
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/review"
	"github.com/sabrikaragonen/breview/internal/session"
)

// Machine-readable reasons of a failed /api/interdiff or /api/commits, in the
// "code" field next to "error". The frontend falls back to the full diff on
// both of the history ones.
const (
	codeCommitNotFound   = "commit_not_found"  // the old commit is not in the local clone any more (force-push, gc)
	codeHistoryRewritten = "history_rewritten" // the old commit exists but is not an ancestor of the head (rebase)
)

var shaRe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func writeCodedErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

// rangeEntry resolves the PR, validates from/to and returns the review's clone
// with both SHAs resolved to full commit ids. It has answered the request
// itself when ok is false.
func (s *srv) rangeEntry(w http.ResponseWriter, r *http.Request) (e session.Entry, from, to string, ok bool) {
	q := r.URL.Query()
	fromArg, toArg := strings.ToLower(q.Get("from")), strings.ToLower(q.Get("to"))
	if !shaRe.MatchString(fromArg) {
		writeErr(w, http.StatusBadRequest, "from must be a commit SHA")
		return e, "", "", false
	}
	if toArg != "" && !shaRe.MatchString(toArg) {
		writeErr(w, http.StatusBadRequest, "to must be a commit SHA")
		return e, "", "", false
	}
	key, local, err := s.target(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return e, "", "", false
	}
	if local {
		e = *s.o.Local
	} else if pe, found := s.o.Sessions.Peek(key); found {
		e = pe
	} else if e, ok = s.entry(w, r, false); !ok {
		return e, "", "", false
	}
	if e.Git == nil {
		writeErr(w, http.StatusNotImplemented, "no git repository is available for this review")
		return e, "", "", false
	}
	head := e.Review.PR.HeadSha
	// `to` is optional (defaults to the head); when given it must be the review's head.
	if toArg != "" && !strings.HasPrefix(head, toArg) {
		writeErr(w, http.StatusBadRequest, "to must be the head commit of this review")
		return e, "", "", false
	}
	if from, err = e.Git.Rev(r.Context(), fromArg); err != nil || !e.Git.HasCommit(r.Context(), from) {
		writeCodedErr(w, http.StatusNotFound, codeCommitNotFound, "that commit is not available locally (the branch was probably force-pushed)")
		return e, "", "", false
	}
	to = head
	if anc, err := e.Git.IsAncestor(r.Context(), from, to); err != nil || !anc {
		writeCodedErr(w, http.StatusConflict, codeHistoryRewritten, "history was rewritten: the old commit is not part of the current branch")
		return e, "", "", false
	}
	return e, from, to, true
}

// interdiff serves GET /api/interdiff?repo&number&path&from&to: the diff of one
// file between two commits of a PR.
func (s *srv) interdiff(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if !validPath(p) {
		writeErr(w, http.StatusBadRequest, "invalid path")
		return
	}
	e, from, to, ok := s.rangeEntry(w, r)
	if !ok {
		return
	}
	f, err := e.Git.DiffPath(r.Context(), from, to, p)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	addInterdiffSections(r, e.Git, &f, from, to)
	writeJSON(w, http.StatusOK, f)
}

// addInterdiffSections splits the patch of a code file that embeds a @bruin
// block into code and definition parts, like the review does for the PR diff.
func addInterdiffSections(r *http.Request, g *gitx.Repo, f *model.FileDiff, from, to string) {
	switch strings.ToLower(path.Ext(f.Path)) {
	case ".sql", ".py", ".r":
	default:
		return
	}
	if f.Binary || f.Patch == "" || f.Status != "modified" {
		return
	}
	oldContent, err := g.Show(r.Context(), from, f.Path)
	if err != nil {
		return
	}
	newContent, err := g.Show(r.Context(), to, f.Path)
	if err != nil {
		return
	}
	f.Sections = review.SplitSections(f.Patch, oldContent, newContent)
}

// commits serves GET /api/commits?repo&number&from: the commits between a
// previously seen head and the review's head, oldest first.
func (s *srv) commits(w http.ResponseWriter, r *http.Request) {
	e, from, to, ok := s.rangeEntry(w, r)
	if !ok {
		return
	}
	list, err := e.Git.Commits(r.Context(), from, to)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}
