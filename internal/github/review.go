package github

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// reviewEvents are the GraphQL enum values a submission may use; they are spliced into the query text, so only these.
var reviewEvents = map[string]bool{model.EventApprove: true, model.EventRequestChanges: true, model.EventComment: true}

var (
	ownPRRe    = regexp.MustCompile(`(?i)can ?not (approve|request changes (on|to)) your own pull request`)
	typedIdxRe = regexp.MustCompile(`^(line|startLine)\d+$`)
)

// isTypedVar reports whether a GraphQL variable is passed as an integer/boolean (-F) rather than a string (-f).
func isTypedVar(k string) bool { return typedVars[k] || typedIdxRe.MatchString(k) }

// buildReviewMutation makes one addPullRequestReview mutation with a variable per field of every thread, so that
// no user text is ever part of the query. The event is one of a fixed set and written as the enum literal.
func buildReviewMutation(event string, hasBody bool, comments []model.ReviewComment) (string, map[string]string) {
	vars := map[string]string{}
	var decl, threads []string
	decl = append(decl, "$pr:ID!", "$commit:GitObjectID!")
	if hasBody {
		decl = append(decl, "$body:String!")
	}
	for i, c := range comments {
		n := fmt.Sprint(i)
		decl = append(decl, "$p"+n+":String!", "$line"+n+":Int!", "$side"+n+":DiffSide!", "$b"+n+":String!")
		vars["p"+n], vars["line"+n], vars["side"+n], vars["b"+n] = c.Path, fmt.Sprint(c.Line), c.Side, c.Body
		fields := "path:$p" + n + ",line:$line" + n + ",side:$side" + n + ",body:$b" + n
		if c.StartLine != nil {
			decl = append(decl, "$startLine"+n+":Int!")
			vars["startLine"+n] = fmt.Sprint(*c.StartLine)
			fields += ",startLine:$startLine" + n + ",startSide:$side" + n
		}
		threads = append(threads, "{"+fields+"}")
	}
	input := "pullRequestId:$pr,commitOID:$commit,event:" + event
	if hasBody {
		input += ",body:$body"
	}
	if len(threads) > 0 {
		input += ",threads:[" + strings.Join(threads, ",") + "]"
	}
	q := "\nmutation(" + strings.Join(decl, ",") + "){\n  addPullRequestReview(input:{" + input + "}){ pullRequestReview{ id state url submittedAt comments(first:100){ nodes{ id } } } }\n}"
	return q, vars
}

// SubmitReview submits a review (verdict, summary and inline comments) on the PR's current head commit in one
// addPullRequestReview call. It refuses (409) when the viewer has a pending review.
func SubmitReview(ctx context.Context, run GraphQL, repo string, number int, in model.ReviewSubmission) (model.ReviewResult, error) {
	if !reviewEvents[in.Event] {
		return model.ReviewResult{}, &StatusError{http.StatusBadRequest, "invalid review event"}
	}
	p, err := preflight(ctx, run, repo, number)
	if err != nil {
		return model.ReviewResult{}, err
	}
	if err := failPending(p); err != nil {
		return model.ReviewResult{}, err
	}
	if in.InDiff != nil {
		for _, c := range in.Comments {
			if ok, known := in.InDiff(p.headOID, c.Path, c.Side, c.Line); known && !ok {
				return model.ReviewResult{}, notInDiff(c)
			}
		}
	}
	q, vars := buildReviewMutation(in.Event, strings.TrimSpace(in.Body) != "", in.Comments)
	vars["pr"], vars["commit"] = p.id, p.headOID
	if strings.TrimSpace(in.Body) != "" {
		vars["body"] = in.Body
	}
	var d struct {
		AddPullRequestReview struct {
			PullRequestReview *struct {
				ID       string `json:"id"`
				State    string `json:"state"`
				URL      string `json:"url"`
				Comments struct {
					Nodes []struct{ ID string } `json:"nodes"`
				} `json:"comments"`
			} `json:"pullRequestReview"`
		} `json:"addPullRequestReview"`
	}
	if err := call(ctx, run, q, vars, &d); err != nil {
		return model.ReviewResult{}, mapSubmitError(err, in.Comments)
	}
	rev := d.AddPullRequestReview.PullRequestReview
	if rev == nil {
		return model.ReviewResult{}, &StatusError{http.StatusBadGateway, "GitHub returned no review"}
	}
	if rev.State == "PENDING" {
		return model.ReviewResult{}, &StatusError{http.StatusBadGateway, "GitHub left the review pending; submit or discard it on GitHub"}
	}
	res := model.ReviewResult{URL: rev.URL, State: rev.State, Threads: []model.Thread{}}
	if len(rev.Comments.Nodes) == 0 {
		return res, nil
	}
	ids := make([]string, len(rev.Comments.Nodes))
	for i, n := range rev.Comments.Nodes {
		ids[i] = n.ID
	}
	res.Threads, err = findThreads(ctx, run, repo, number, ids)
	if err != nil {
		return res, fmt.Errorf("the review was submitted, but its threads could not be loaded (refresh the conversation): %w", err)
	}
	return res, nil
}

func notInDiff(c model.ReviewComment) error {
	return &StatusError{http.StatusUnprocessableEntity, fmt.Sprintf("%s:%d is not part of the diff, so GitHub cannot attach a comment to it", c.Path, c.Line)}
}

// mapSubmitError gives the review-specific failures a clear message and a 422.
func mapSubmitError(err error, comments []model.ReviewComment) error {
	se, ok := err.(*StatusError)
	if !ok {
		return err
	}
	switch {
	case ownPRRe.MatchString(se.Msg):
		return &StatusError{http.StatusUnprocessableEntity, "GitHub does not let you approve or request changes on your own pull request; submit it as a comment instead"}
	case se.Code == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(se.Msg), "part of the diff"):
		if len(comments) == 1 {
			return notInDiff(comments[0])
		}
		return &StatusError{http.StatusUnprocessableEntity, "GitHub rejected the review: at least one comment is on a line that is not part of the diff (" + se.Msg + ")"}
	}
	return err
}

// findThreads loads the threads that contain the given comments, newest threads first, and returns them in the order of ids.
func findThreads(ctx context.Context, run GraphQL, repo string, number int, ids []string) ([]model.Thread, error) {
	vars, err := splitRepo(repo, number)
	if err != nil {
		return nil, err
	}
	want := map[string]int{}
	for i, id := range ids {
		want[id] = i
	}
	found := map[int]model.Thread{}
	seen := map[string]bool{}
	for range maxThreadLookupRounds {
		var d struct {
			Repository *struct {
				PullRequest *struct {
					ReviewThreads struct {
						PageInfo struct {
							HasPreviousPage bool   `json:"hasPreviousPage"`
							StartCursor     string `json:"startCursor"`
						} `json:"pageInfo"`
						Nodes []gqlThread `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		}
		if err := call(ctx, run, findThreadQuery, vars, &d); err != nil {
			return nil, err
		}
		if d.Repository == nil || d.Repository.PullRequest == nil {
			break
		}
		rt := d.Repository.PullRequest.ReviewThreads
		for _, t := range rt.Nodes {
			for _, c := range t.Comments.Nodes {
				if i, ok := want[c.ID]; ok && !seen[t.ID] {
					seen[t.ID] = true
					found[i] = mapThread(t)
				}
			}
		}
		if len(seen) >= len(ids) || !rt.PageInfo.HasPreviousPage {
			break
		}
		vars["before"] = rt.PageInfo.StartCursor
	}
	out := make([]model.Thread, 0, len(found))
	for i := range ids {
		if t, ok := found[i]; ok {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no thread found")
	}
	return out, nil
}
