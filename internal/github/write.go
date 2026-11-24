package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// StatusError is a failure that maps to an HTTP status.
type StatusError struct {
	Code int
	Msg  string
}

func (e *StatusError) Error() string { return e.Msg }

// pendingReviewMsg is the 409 message used when the viewer has an unsubmitted
// review on the PR: GitHub would attach new inline comments to that hidden review.
const pendingReviewMsg = "you have a pending review on GitHub; submit or discard it first"

const preflightQuery = `
query($owner:String!,$name:String!,$number:Int!){
  repository(owner:$owner,name:$name){ pullRequest(number:$number){
    id headRefOid reviews(first:1,states:PENDING){ nodes{ id } }
  } }
}`

const addCommentMutation = `
mutation($subject:ID!,$body:String!){
  addComment(input:{subjectId:$subject,body:$body}){ commentEdge{ node{ ` + commentFields + ` } } }
}`

// addPullRequestReview with event COMMENT creates and submits a review in one
// step, so the thread is public immediately. (addPullRequestReviewThread, by
// contrast, "adds a new thread to a pending Pull Request Review".)
const (
	addThreadMutation = `
mutation($pr:ID!,$commit:GitObjectID!,$path:String!,$line:Int!,$side:DiffSide!,$body:String!){
  addPullRequestReview(input:{pullRequestId:$pr,commitOID:$commit,event:COMMENT,
    threads:[{path:$path,line:$line,side:$side,body:$body}]}){ pullRequestReview{ id state comments(first:1){ nodes{ id } } } }
}`
	addRangeThreadMutation = `
mutation($pr:ID!,$commit:GitObjectID!,$path:String!,$line:Int!,$startLine:Int!,$side:DiffSide!,$body:String!){
  addPullRequestReview(input:{pullRequestId:$pr,commitOID:$commit,event:COMMENT,
    threads:[{path:$path,line:$line,side:$side,startLine:$startLine,startSide:$side,body:$body}]}){ pullRequestReview{ id state comments(first:1){ nodes{ id } } } }
}`
)

const findThreadQuery = `
query($owner:String!,$name:String!,$number:Int!,$before:String){
  repository(owner:$owner,name:$name){ pullRequest(number:$number){
    reviewThreads(last:100,before:$before){ pageInfo{hasPreviousPage startCursor} nodes{ ` + threadFields + ` } }
  } }
}`

const replyMutation = `
mutation($thread:ID!,$body:String!){
  addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$thread,body:$body}){
    comment{ ` + commentFields + ` diffHunk state pullRequestReview{ id state } }
  }
}`

const submitReviewMutation = `
mutation($review:ID!){
  submitPullRequestReview(input:{pullRequestReviewId:$review,event:COMMENT}){ pullRequestReview{ id state } }
}`

const resolveMutation = `
mutation($thread:ID!){ resolveReviewThread(input:{threadId:$thread}){ thread{ id isResolved } } }`

const unresolveMutation = `
mutation($thread:ID!){ unresolveReviewThread(input:{threadId:$thread}){ thread{ id isResolved } } }`

const viewerQuery = `query{ viewer{ login } }`

// maxThreadLookupRounds bounds the pages (100 threads each, newest first) searched for a new thread.
const maxThreadLookupRounds = 5

var (
	exitPrefixRe = regexp.MustCompile(`^.*?: exit status \d+: `)
	forbiddenRe  = regexp.MustCompile(`(?i)resource not accessible|must have (write|push|admin|triage)|do(es)? not have (the )?(required )?permission|not permitted|forbidden|http 403|write access`)
	notFoundRe   = regexp.MustCompile(`(?i)could not resolve to|not_found|http 404|\bnot found\b`)
	invalidRe    = regexp.MustCompile(`(?i)part of the diff|could not be resolved|unprocessable|validation failed|is invalid|not a valid|locked|http 422`)
	authRe       = regexp.MustCompile(`(?i)http 401|gh auth login|bad credentials|requires authentication`)
	pendingRe    = regexp.MustCompile(`(?i)pending review`)
)

// mapError turns a gh/GraphQL failure into a StatusError with GitHub's own message.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	var se *StatusError
	if errors.As(err, &se) {
		return err
	}
	msg := strings.TrimSpace(exitPrefixRe.ReplaceAllString(err.Error(), ""))
	msg = strings.TrimSpace(strings.TrimPrefix(msg, "gh:"))
	code := http.StatusBadGateway
	switch {
	case pendingRe.MatchString(msg):
		code, msg = http.StatusConflict, pendingReviewMsg
	case authRe.MatchString(msg):
		code = http.StatusUnauthorized
	case forbiddenRe.MatchString(msg):
		code = http.StatusForbidden
	case invalidRe.MatchString(msg):
		code = http.StatusUnprocessableEntity
	case notFoundRe.MatchString(msg):
		code = http.StatusNotFound
	}
	return &StatusError{Code: code, Msg: msg}
}

type gqlEnvelope struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// call runs a query or mutation and decodes its data into dst. GraphQL-level
// errors and gh failures are mapped to StatusError.
func call(ctx context.Context, run GraphQL, query string, vars map[string]string, dst any) error {
	out, err := run(ctx, query, vars)
	if err != nil {
		return mapError(err)
	}
	var env gqlEnvelope
	if err := json.Unmarshal(out, &env); err != nil {
		return &StatusError{http.StatusBadGateway, "decode GitHub response: " + err.Error()}
	}
	if len(env.Errors) > 0 {
		return mapError(errors.New(env.Errors[0].Message))
	}
	if err := json.Unmarshal(env.Data, dst); err != nil {
		return &StatusError{http.StatusBadGateway, "decode GitHub response: " + err.Error()}
	}
	return nil
}

func splitRepo(repo string, number int) (map[string]string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return nil, &StatusError{http.StatusBadRequest, fmt.Sprintf("invalid repo %q", repo)}
	}
	return map[string]string{"owner": owner, "name": name, "number": fmt.Sprint(number)}, nil
}

type prInfo struct {
	id, headOID string
	pending     bool
}

// preflight loads the PR node id, head commit and whether the viewer has a pending review.
func preflight(ctx context.Context, run GraphQL, repo string, number int) (prInfo, error) {
	vars, err := splitRepo(repo, number)
	if err != nil {
		return prInfo{}, err
	}
	var d struct {
		Repository *struct {
			PullRequest *struct {
				ID         string `json:"id"`
				HeadRefOid string `json:"headRefOid"`
				Reviews    struct {
					Nodes []struct{ ID string } `json:"nodes"`
				} `json:"reviews"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := call(ctx, run, preflightQuery, vars, &d); err != nil {
		return prInfo{}, err
	}
	if d.Repository == nil || d.Repository.PullRequest == nil {
		return prInfo{}, &StatusError{http.StatusNotFound, "pull request not found"}
	}
	pr := d.Repository.PullRequest
	return prInfo{id: pr.ID, headOID: pr.HeadRefOid, pending: len(pr.Reviews.Nodes) > 0}, nil
}

func failPending(p prInfo) error {
	if p.pending {
		return &StatusError{http.StatusConflict, pendingReviewMsg}
	}
	return nil
}

// AddComment posts a top-level PR comment.
func AddComment(ctx context.Context, run GraphQL, repo string, number int, body string) (model.Comment, error) {
	p, err := preflight(ctx, run, repo, number)
	if err != nil {
		return model.Comment{}, err
	}
	var d struct {
		AddComment struct {
			CommentEdge struct {
				Node *gqlComment `json:"node"`
			} `json:"commentEdge"`
		} `json:"addComment"`
	}
	if err := call(ctx, run, addCommentMutation, map[string]string{"subject": p.id, "body": body}, &d); err != nil {
		return model.Comment{}, err
	}
	if d.AddComment.CommentEdge.Node == nil {
		return model.Comment{}, &StatusError{http.StatusBadGateway, "GitHub returned no comment"}
	}
	return mapComment(*d.AddComment.CommentEdge.Node, model.KindComment), nil
}

// AddThread starts a new inline review thread on the PR's current head commit
// and publishes it immediately as a single-comment review. It refuses (409)
// when the viewer has a pending review.
func AddThread(ctx context.Context, run GraphQL, repo string, number int, t model.NewThread) (model.Thread, error) {
	p, err := preflight(ctx, run, repo, number)
	if err != nil {
		return model.Thread{}, err
	}
	if err := failPending(p); err != nil {
		return model.Thread{}, err
	}
	query := addThreadMutation
	vars := map[string]string{"pr": p.id, "commit": p.headOID, "path": t.Path, "line": fmt.Sprint(t.Line), "side": t.Side, "body": t.Body}
	if t.StartLine != nil {
		query = addRangeThreadMutation
		vars["startLine"] = fmt.Sprint(*t.StartLine)
	}
	var d struct {
		AddPullRequestReview struct {
			PullRequestReview *struct {
				ID       string `json:"id"`
				State    string `json:"state"`
				Comments struct {
					Nodes []struct{ ID string } `json:"nodes"`
				} `json:"comments"`
			} `json:"pullRequestReview"`
		} `json:"addPullRequestReview"`
	}
	if err := call(ctx, run, query, vars, &d); err != nil {
		return model.Thread{}, err
	}
	rev := d.AddPullRequestReview.PullRequestReview
	if rev == nil || len(rev.Comments.Nodes) == 0 {
		return model.Thread{}, &StatusError{http.StatusBadGateway, "GitHub did not create the comment (is the line part of the diff?)"}
	}
	if rev.State == "PENDING" {
		return model.Thread{}, &StatusError{http.StatusBadGateway, "GitHub left the comment in a pending review; submit or discard it on GitHub"}
	}
	return findThread(ctx, run, repo, number, rev.Comments.Nodes[0].ID)
}

// findThread locates the thread containing commentID, searching the newest threads first.
func findThread(ctx context.Context, run GraphQL, repo string, number int, commentID string) (model.Thread, error) {
	vars, err := splitRepo(repo, number)
	if err != nil {
		return model.Thread{}, err
	}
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
			return model.Thread{}, err
		}
		if d.Repository == nil || d.Repository.PullRequest == nil {
			break
		}
		rt := d.Repository.PullRequest.ReviewThreads
		for _, t := range rt.Nodes {
			for _, c := range t.Comments.Nodes {
				if c.ID == commentID {
					return mapThread(t), nil
				}
			}
		}
		if !rt.PageInfo.HasPreviousPage {
			break
		}
		vars["before"] = rt.PageInfo.StartCursor
	}
	return model.Thread{}, &StatusError{http.StatusBadGateway, "the comment was posted, but its thread could not be loaded; refresh the conversation"}
}

// ReplyToThread adds a reply to an existing review thread and publishes it immediately.
func ReplyToThread(ctx context.Context, run GraphQL, repo string, number int, threadID, body string) (model.Comment, error) {
	p, err := preflight(ctx, run, repo, number)
	if err != nil {
		return model.Comment{}, err
	}
	if err := failPending(p); err != nil {
		return model.Comment{}, err
	}
	var d struct {
		Reply struct {
			Comment *struct {
				gqlComment
				PullRequestReview *struct {
					ID    string `json:"id"`
					State string `json:"state"`
				} `json:"pullRequestReview"`
			} `json:"comment"`
		} `json:"addPullRequestReviewThreadReply"`
	}
	if err := call(ctx, run, replyMutation, map[string]string{"thread": threadID, "body": body}, &d); err != nil {
		return model.Comment{}, err
	}
	c := d.Reply.Comment
	if c == nil {
		return model.Comment{}, &StatusError{http.StatusBadGateway, "GitHub returned no comment"}
	}
	// Without a pending review of ours (checked above) the reply should be public
	// at once. If GitHub nevertheless opened a pending review for it, publish that
	// review (it contains only this reply) so the user's reply is not left hidden.
	if c.State == "PENDING" && c.PullRequestReview != nil {
		var s struct{}
		if err := call(ctx, run, submitReviewMutation, map[string]string{"review": c.PullRequestReview.ID}, &s); err != nil {
			return model.Comment{}, fmt.Errorf("reply was left in a pending review and could not be submitted: %w", err)
		}
	}
	return mapComment(c.gqlComment, model.KindInline), nil
}

// ResolveThread resolves or unresolves a review thread.
func ResolveThread(ctx context.Context, run GraphQL, threadID string, resolved bool) (model.ThreadResolution, error) {
	query, field := unresolveMutation, "unresolveReviewThread"
	if resolved {
		query, field = resolveMutation, "resolveReviewThread"
	}
	var d map[string]struct {
		Thread *model.ThreadResolution `json:"thread"`
	}
	if err := call(ctx, run, query, map[string]string{"thread": threadID}, &d); err != nil {
		return model.ThreadResolution{}, err
	}
	if t := d[field].Thread; t != nil {
		return *t, nil
	}
	return model.ThreadResolution{}, &StatusError{http.StatusBadGateway, "GitHub returned no thread"}
}

// Viewer returns the login of the authenticated GitHub user.
func Viewer(ctx context.Context, run GraphQL) (string, error) {
	var d struct {
		Viewer struct {
			Login string `json:"login"`
		} `json:"viewer"`
	}
	if err := call(ctx, run, viewerQuery, nil, &d); err != nil {
		return "", err
	}
	return d.Viewer.Login, nil
}
