package github

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

type call1 struct {
	query string
	vars  map[string]string
}

// fakeGQL answers each call from a queue of (substring of the query, response)
// and records what would have been sent. Nothing touches the network.
type fakeGQL struct {
	t     *testing.T
	steps []step
	calls []call1
}

type step struct {
	match string
	out   string
	err   error
}

func (f *fakeGQL) run(_ context.Context, q string, vars map[string]string) ([]byte, error) {
	f.calls = append(f.calls, call1{q, vars})
	if len(f.steps) == 0 {
		f.t.Fatalf("unexpected call: %s", q)
	}
	s := f.steps[0]
	f.steps = f.steps[1:]
	if !strings.Contains(q, s.match) {
		f.t.Fatalf("call %d: query does not contain %q:\n%s", len(f.calls), s.match, q)
	}
	return []byte(s.out), s.err
}

const (
	preflightOK      = `{"data":{"repository":{"pullRequest":{"id":"PR_1","headRefOid":"abc123","reviews":{"nodes":[]}}}}}`
	preflightPending = `{"data":{"repository":{"pullRequest":{"id":"PR_1","headRefOid":"abc123","reviews":{"nodes":[{"id":"R_P"}]}}}}}`
)

const threadJSON = `{"id":"T_new","isResolved":false,"isOutdated":false,"path":"a/b.sql","line":7,"startLine":5,"diffSide":"RIGHT",
  "comments":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"C_new","bodyHTML":"<p>hi</p>","createdAt":"2026-01-01T00:00:00Z","url":"u","diffHunk":"@@ H","author":{"login":"me","avatarUrl":"av","__typename":"User"}}]}}`

func TestAddComment(t *testing.T) {
	f := &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addComment(", `{"data":{"addComment":{"commentEdge":{"node":{"id":"IC_1","bodyHTML":"<p>x</p>","createdAt":"t","url":"u","author":{"login":"me","avatarUrl":"a","__typename":"User"}}}}}}`, nil},
	}}
	c, err := AddComment(context.Background(), f.run, "o/r", 5, "hello `$(rm -rf)` \"quoted\"")
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "IC_1" || c.Kind != model.KindComment || c.HTML != "<p>x</p>" || c.Author != "me" {
		t.Errorf("comment: %+v", c)
	}
	if got := f.calls[0].vars; !reflect.DeepEqual(got, map[string]string{"owner": "o", "name": "r", "number": "5"}) {
		t.Errorf("preflight vars: %v", got)
	}
	m := f.calls[1]
	if !reflect.DeepEqual(m.vars, map[string]string{"subject": "PR_1", "body": "hello `$(rm -rf)` \"quoted\""}) {
		t.Errorf("mutation vars: %v", m.vars)
	}
	if strings.Contains(m.query, "hello") || strings.Contains(m.query, "rm -rf") {
		t.Error("user text leaked into the query string")
	}
}

func TestAddThread(t *testing.T) {
	findPage := `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasPreviousPage":%s,"startCursor":"CUR"},"nodes":[%s]}}}}}`
	other := `{"id":"T_o","path":"x","comments":{"nodes":[{"id":"C_o","author":null}]}}`
	mut := `{"data":{"addPullRequestReview":{"pullRequestReview":{"id":"RV","state":"COMMENTED","comments":{"nodes":[{"id":"C_new"}]}}}}}`
	start := 5
	f := &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addPullRequestReview(", mut, nil},
		{"reviewThreads(last:100", strings.Replace(strings.Replace(findPage, "%s", "true", 1), "%s", other, 1), nil},
		{"reviewThreads(last:100", strings.Replace(strings.Replace(findPage, "%s", "false", 1), "%s", threadJSON, 1), nil},
	}}
	th, err := AddThread(context.Background(), f.run, "o/r", 5, model.NewThread{Path: "a/b.sql", Line: 7, Side: "RIGHT", StartLine: &start, Body: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if th.ID != "T_new" || th.Path != "a/b.sql" || *th.Line != 7 || *th.StartLine != 5 || len(th.Comments) != 1 ||
		th.Comments[0].Kind != model.KindInline || th.DiffHunk != "@@ H" {
		t.Errorf("thread: %+v", th)
	}
	m := f.calls[1]
	want := map[string]string{"pr": "PR_1", "commit": "abc123", "path": "a/b.sql", "line": "7", "startLine": "5", "side": "RIGHT", "body": "hi"}
	if !reflect.DeepEqual(m.vars, want) {
		t.Errorf("vars: %v", m.vars)
	}
	for _, s := range []string{"event:COMMENT", "startSide:$side", "commitOID:$commit"} {
		if !strings.Contains(m.query, s) {
			t.Errorf("mutation misses %s", s)
		}
	}
	if f.calls[3].vars["before"] != "CUR" {
		t.Errorf("second lookup page cursor: %v", f.calls[3].vars)
	}

	// single-line variant sends no startLine
	f = &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addPullRequestReview(", mut, nil},
		{"reviewThreads(last:100", strings.Replace(strings.Replace(findPage, "%s", "false", 1), "%s", threadJSON, 1), nil},
	}}
	if _, err := AddThread(context.Background(), f.run, "o/r", 5, model.NewThread{Path: "a", Line: 1, Side: "LEFT", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, has := f.calls[1].vars["startLine"]; has || strings.Contains(f.calls[1].query, "startLine") || f.calls[1].vars["side"] != "LEFT" {
		t.Errorf("single-line call: %v", f.calls[1])
	}
}

func TestAddThreadFailures(t *testing.T) {
	nt := model.NewThread{Path: "a", Line: 1, Side: "RIGHT", Body: "x"}
	status := func(err error) int {
		var se *StatusError
		if !errors.As(err, &se) {
			t.Fatalf("not a StatusError: %v", err)
		}
		return se.Code
	}

	// pending review: 409 and no mutation is sent
	f := &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightPending, nil}}}
	_, err := AddThread(context.Background(), f.run, "o/r", 5, nt)
	if status(err) != 409 || !strings.Contains(err.Error(), "pending review on GitHub; submit or discard it first") || len(f.calls) != 1 {
		t.Errorf("pending: %v calls=%d", err, len(f.calls))
	}

	// GitHub error mapping from gh's stderr
	for msg, want := range map[string]int{
		"gh api graphql: exit status 1: gh: Line must be part of the diff":                            422,
		"gh api graphql: exit status 1: gh: Resource not accessible by personal access token":         403,
		"gh api graphql: exit status 1: gh: Could not resolve to a PullRequest with the number of 9.": 404,
		"gh api graphql: exit status 1: gh: User can only have one pending review per pull request":   409,
		"gh api graphql: exit status 4: To get started with GitHub CLI, please run:  gh auth login":   401,
		"gh api graphql: exit status 1: gh: something odd":                                            502,
	} {
		f := &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightOK, nil}, {"addPullRequestReview(", "", errors.New(msg)}}}
		_, err := AddThread(context.Background(), f.run, "o/r", 5, nt)
		if got := status(err); got != want {
			t.Errorf("%q: status %d, want %d", msg, got, want)
		}
		if strings.Contains(err.Error(), "exit status") {
			t.Errorf("exit prefix not stripped: %v", err)
		}
	}

	// GraphQL-level errors inside a 200 response
	f = &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addPullRequestReview(", `{"data":null,"errors":[{"message":"Path is invalid: line must be part of the diff"}]}`, nil},
	}}
	if _, err := AddThread(context.Background(), f.run, "o/r", 5, nt); status(err) != 422 || !strings.Contains(err.Error(), "part of the diff") {
		t.Errorf("graphql error: %v", err)
	}

	// PR not found
	f = &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", `{"data":{"repository":{"pullRequest":null}}}`, nil}}}
	if _, err := AddThread(context.Background(), f.run, "o/r", 5, nt); status(err) != 404 {
		t.Errorf("not found: %v", err)
	}

	// a review that stayed pending must be reported, not swallowed
	f = &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addPullRequestReview(", `{"data":{"addPullRequestReview":{"pullRequestReview":{"id":"RV","state":"PENDING","comments":{"nodes":[{"id":"C"}]}}}}}`, nil},
	}}
	if _, err := AddThread(context.Background(), f.run, "o/r", 5, nt); status(err) != 502 || !strings.Contains(err.Error(), "pending") {
		t.Errorf("pending state: %v", err)
	}
}

const replyOK = `{"data":{"addPullRequestReviewThreadReply":{"comment":{"id":"C_r","bodyHTML":"<p>r</p>","createdAt":"t","url":"u","diffHunk":"H","state":"SUBMITTED","pullRequestReview":{"id":"RV","state":"COMMENTED"},"author":{"login":"me","__typename":"User"}}}}}`

func TestReplyToThread(t *testing.T) {
	f := &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightOK, nil}, {"addPullRequestReviewThreadReply(", replyOK, nil}}}
	c, err := ReplyToThread(context.Background(), f.run, "o/r", 5, "T_1", "r")
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "C_r" || c.Kind != model.KindInline || c.HTML != "<p>r</p>" {
		t.Errorf("%+v", c)
	}
	if !reflect.DeepEqual(f.calls[1].vars, map[string]string{"thread": "T_1", "body": "r"}) {
		t.Errorf("vars: %v", f.calls[1].vars)
	}

	// pending review of the viewer -> 409, no mutation
	f = &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightPending, nil}}}
	_, err = ReplyToThread(context.Background(), f.run, "o/r", 5, "T_1", "r")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 409 || len(f.calls) != 1 {
		t.Errorf("pending: %v", err)
	}

	// if GitHub nevertheless parks the reply in a pending review, it is submitted
	pending := strings.Replace(strings.Replace(replyOK, `"state":"SUBMITTED"`, `"state":"PENDING"`, 1), `"state":"COMMENTED"`, `"state":"PENDING"`, 1)
	f = &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addPullRequestReviewThreadReply(", pending, nil},
		{"submitPullRequestReview(", `{"data":{"submitPullRequestReview":{"pullRequestReview":{"id":"RV","state":"COMMENTED"}}}}`, nil},
	}}
	if _, err := ReplyToThread(context.Background(), f.run, "o/r", 5, "T_1", "r"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.calls[2].vars, map[string]string{"review": "RV"}) || !strings.Contains(f.calls[2].query, "event:COMMENT") {
		t.Errorf("submit call: %+v", f.calls[2])
	}
}

func TestResolveThread(t *testing.T) {
	for _, resolved := range []bool{true, false} {
		field, match := "unresolveReviewThread", "unresolveReviewThread("
		if resolved {
			field, match = "resolveReviewThread", "resolveReviewThread("
		}
		out := `{"data":{"` + field + `":{"thread":{"id":"T_1","isResolved":` + map[bool]string{true: "true", false: "false"}[resolved] + `}}}}`
		f := &fakeGQL{t: t, steps: []step{{match, out, nil}}}
		got, err := ResolveThread(context.Background(), f.run, "T_1", resolved)
		if err != nil || got.ID != "T_1" || got.IsResolved != resolved {
			t.Errorf("resolved=%v: %+v %v", resolved, got, err)
		}
		if !reflect.DeepEqual(f.calls[0].vars, map[string]string{"thread": "T_1"}) {
			t.Errorf("vars: %v", f.calls[0].vars)
		}
		if resolved && strings.Contains(f.calls[0].query, "unresolve") {
			t.Error("wrong mutation")
		}
	}
	f := &fakeGQL{t: t, steps: []step{{"resolveReviewThread(", "", errors.New("gh api graphql: exit status 1: gh: Resource not accessible by integration")}}}
	var se *StatusError
	if _, err := ResolveThread(context.Background(), f.run, "T", true); !errors.As(err, &se) || se.Code != 403 {
		t.Errorf("forbidden: %v", err)
	}
}

func TestViewer(t *testing.T) {
	f := &fakeGQL{t: t, steps: []step{{"viewer{ login }", `{"data":{"viewer":{"login":"sabri"}}}`, nil}}}
	if got, err := Viewer(context.Background(), f.run); err != nil || got != "sabri" {
		t.Errorf("%q %v", got, err)
	}
}

// RunGraphQL must pass user-controlled text as -f (never -F, which would read @files or coerce).
func TestTypedVars(t *testing.T) {
	for _, k := range []string{"body", "path", "thread", "pr", "commit", "subject", "side", "before"} {
		if typedVars[k] {
			t.Errorf("%s must be a string variable", k)
		}
	}
	for _, k := range []string{"line", "startLine", "number"} {
		if !typedVars[k] {
			t.Errorf("%s must be typed", k)
		}
	}
}
