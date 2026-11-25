package server

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

// ReviewSubmitter submits a whole review (verdict, summary, inline comments) on a (validated) PR.
type ReviewSubmitter func(ctx context.Context, repo string, number int, in model.ReviewSubmission) (model.ReviewResult, error)

// maxReviewComments bounds the inline comments of one review.
const maxReviewComments = 100

type reviewReq struct {
	target
	Event    string                `json:"event"`
	Body     string                `json:"body"`
	Comments []model.ReviewComment `json:"comments"`
}

// validateReview returns the first problem of a review submission, "" when it is fine.
func validateReview(req reviewReq) string {
	switch req.Event {
	case model.EventApprove, model.EventRequestChanges, model.EventComment:
	default:
		return "event must be APPROVE, REQUEST_CHANGES or COMMENT"
	}
	if len([]rune(req.Body)) > maxCommentLen {
		return "body must be at most " + strconv.Itoa(maxCommentLen) + " characters"
	}
	if len(req.Comments) > maxReviewComments {
		return "a review can have at most " + strconv.Itoa(maxReviewComments) + " comments"
	}
	empty := strings.TrimSpace(req.Body) == ""
	if empty && req.Event == model.EventRequestChanges {
		return "a summary is required when requesting changes"
	}
	if empty && req.Event == model.EventComment && len(req.Comments) == 0 {
		return "a summary or at least one comment is required"
	}
	for i, c := range req.Comments {
		where := "comment " + strconv.Itoa(i+1) + ": "
		switch {
		case validBody(c.Body) != "":
			return where + validBody(c.Body)
		case !validPath(c.Path):
			return where + "invalid path"
		case c.Line < 1:
			return where + "line must be a positive integer"
		case c.Side != "LEFT" && c.Side != "RIGHT":
			return where + "side must be LEFT or RIGHT"
		case c.StartLine != nil && (*c.StartLine < 1 || *c.StartLine > c.Line):
			return where + "startLine must be between 1 and line"
		}
	}
	return ""
}

func (s *srv) postReview(w http.ResponseWriter, r *http.Request) {
	var req reviewReq
	key, ok := s.begin(w, r, s.o.SubmitReview != nil, &req)
	if !ok {
		return
	}
	if msg := validateReview(req); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	in := model.ReviewSubmission{Event: req.Event, Body: req.Body, Comments: req.Comments, InDiff: s.diffChecker(key)}
	if in.Comments == nil {
		in.Comments = []model.ReviewComment{}
	}
	res, err := s.o.SubmitReview(r.Context(), key.Repo, key.Number, in)
	s.invalidate(key)
	if err != nil {
		writeFailure(w, err)
		return
	}
	if res.Threads == nil {
		res.Threads = []model.Thread{}
	}
	writeJSON(w, http.StatusOK, res)
}

// diffChecker answers "is this line in the diff?" from the cached review of the PR, but only for the head commit
// that review was computed on; for any other head (or without a cached review) it does not know.
func (s *srv) diffChecker(key session.Key) func(headOID, path, side string, line int) (ok, known bool) {
	if s.o.Sessions == nil {
		return nil
	}
	e, found := s.o.Sessions.Peek(key)
	if !found {
		return nil
	}
	idx := indexDiffLines(e.Review)
	head := e.Review.PR.HeadSha
	return func(headOID, path, side string, line int) (bool, bool) {
		if head == "" || head != headOID {
			return false, false
		}
		lines, has := idx[path]
		if !has {
			return false, false // a file the review does not carry a patch for
		}
		if side == "LEFT" {
			return lines.left[line], true
		}
		return lines.right[line], true
	}
}

type diffLines struct{ left, right map[int]bool }

// indexDiffLines collects, per file, the old-side and new-side line numbers a review comment can attach to.
func indexDiffLines(rv model.Review) map[string]diffLines {
	idx := map[string]diffLines{}
	add := func(f model.FileDiff) {
		if f.Binary || f.Patch == "" {
			return
		}
		idx[f.Path] = parsePatchLines(f.Patch)
	}
	for _, n := range rv.Nodes {
		for _, f := range n.Files {
			add(f)
		}
	}
	for _, f := range rv.OtherFiles {
		add(f)
	}
	for _, p := range rv.Pipelines {
		if p.DefinitionFile != nil {
			add(*p.DefinitionFile)
		}
	}
	return idx
}

var hunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

// parsePatchLines reads a unified diff: context lines exist on both sides, removed lines on the left, added on the right.
func parsePatchLines(patch string) diffLines {
	d := diffLines{left: map[int]bool{}, right: map[int]bool{}}
	var oldN, newN int
	inHunk := false
	for _, ln := range strings.Split(patch, "\n") {
		if m := hunkRe.FindStringSubmatch(ln); m != nil {
			oldN, _ = strconv.Atoi(m[1])
			newN, _ = strconv.Atoi(m[2])
			inHunk = true
			continue
		}
		if !inHunk || ln == "" {
			continue
		}
		switch ln[0] {
		case '+':
			d.right[newN] = true
			newN++
		case '-':
			d.left[oldN] = true
			oldN++
		case ' ':
			d.left[oldN], d.right[newN] = true, true
			oldN++
			newN++
		}
	}
	return d
}

// conversationResponse is the conversation plus what the UI needs to decide which review verdicts are allowed.
type conversationResponse struct {
	model.Conversation
	ViewerDidAuthor    bool                `json:"viewerDidAuthor"`
	ViewerLatestReview *model.ViewerReview `json:"viewerLatestReview,omitempty"`
}

// forViewer adds the viewer-specific fields. They are computed per request and never cached, so a viewer that
// resolves late is still right. An unknown viewer yields viewerDidAuthor=false (GitHub's own refusal then decides).
func (s *srv) forViewer(r *http.Request, conv model.Conversation) conversationResponse {
	out := conversationResponse{Conversation: conv}
	login := s.viewer.get(r.Context(), viewerWait)
	if login == "" {
		return out
	}
	out.ViewerDidAuthor = strings.EqualFold(conv.Description.Author, login)
	for _, c := range conv.Comments {
		if c.Kind != model.KindReview || !strings.EqualFold(c.Author, login) || c.ReviewState == "PENDING" {
			continue
		}
		if out.ViewerLatestReview == nil || c.CreatedAt >= out.ViewerLatestReview.SubmittedAt {
			out.ViewerLatestReview = &model.ViewerReview{State: c.ReviewState, SubmittedAt: c.CreatedAt, URL: c.URL}
		}
	}
	return out
}
