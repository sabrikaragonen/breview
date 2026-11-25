package github

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func ip(n int) *int { return &n }

func threadPage(nodes ...string) string {
	return `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasPreviousPage":false,"startCursor":"C"},"nodes":[` + strings.Join(nodes, ",") + `]}}}}}`
}

func thr(id, cid, path string, line int) string {
	return `{"id":"` + id + `","path":"` + path + `","line":` + fmt.Sprint(line) + `,"diffSide":"RIGHT","comments":{"nodes":[{"id":"` + cid + `","author":null}]}}`
}

func TestSubmitReviewMutations(t *testing.T) {
	const head = "abc123"
	for _, tc := range []struct {
		name     string
		in       model.ReviewSubmission
		state    string
		wantQ    string
		wantVars map[string]string
	}{
		{
			name:     "approve without anything",
			in:       model.ReviewSubmission{Event: "APPROVE"},
			state:    "APPROVED",
			wantQ:    "mutation($pr:ID!,$commit:GitObjectID!){\n  addPullRequestReview(input:{pullRequestId:$pr,commitOID:$commit,event:APPROVE}){",
			wantVars: map[string]string{"pr": "PR_1", "commit": head},
		},
		{
			name:     "approve with summary",
			in:       model.ReviewSubmission{Event: "APPROVE", Body: "LGTM `$(x)`"},
			state:    "APPROVED",
			wantQ:    "mutation($pr:ID!,$commit:GitObjectID!,$body:String!){\n  addPullRequestReview(input:{pullRequestId:$pr,commitOID:$commit,event:APPROVE,body:$body}){",
			wantVars: map[string]string{"pr": "PR_1", "commit": head, "body": "LGTM `$(x)`"},
		},
		{
			name:     "request changes",
			in:       model.ReviewSubmission{Event: "REQUEST_CHANGES", Body: "fix it"},
			state:    "CHANGES_REQUESTED",
			wantQ:    "event:REQUEST_CHANGES,body:$body}){",
			wantVars: map[string]string{"pr": "PR_1", "commit": head, "body": "fix it"},
		},
		{
			name: "comment with batched threads",
			in: model.ReviewSubmission{Event: "COMMENT", Comments: []model.ReviewComment{
				{Path: "a/b.sql", Line: 7, Side: "RIGHT", Body: "one"},
				{Path: "c.yml", Line: 9, Side: "LEFT", StartLine: ip(4), Body: "two \"q\""},
			}},
			state: "COMMENTED",
			wantQ: "mutation($pr:ID!,$commit:GitObjectID!,$p0:String!,$line0:Int!,$side0:DiffSide!,$b0:String!,$p1:String!,$line1:Int!,$side1:DiffSide!,$b1:String!,$startLine1:Int!){\n" +
				"  addPullRequestReview(input:{pullRequestId:$pr,commitOID:$commit,event:COMMENT,threads:[" +
				"{path:$p0,line:$line0,side:$side0,body:$b0},{path:$p1,line:$line1,side:$side1,body:$b1,startLine:$startLine1,startSide:$side1}]}){",
			wantVars: map[string]string{
				"pr": "PR_1", "commit": head,
				"p0": "a/b.sql", "line0": "7", "side0": "RIGHT", "b0": "one",
				"p1": "c.yml", "line1": "9", "side1": "LEFT", "b1": "two \"q\"", "startLine1": "4",
			},
		},
		{
			name:     "approve with summary and a comment",
			in:       model.ReviewSubmission{Event: "APPROVE", Body: "ok", Comments: []model.ReviewComment{{Path: "x", Line: 1, Side: "RIGHT", Body: "nit"}}},
			state:    "APPROVED",
			wantQ:    "event:APPROVE,body:$body,threads:[{path:$p0,line:$line0,side:$side0,body:$b0}]}){",
			wantVars: map[string]string{"pr": "PR_1", "commit": head, "body": "ok", "p0": "x", "line0": "1", "side0": "RIGHT", "b0": "nit"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ids []string
			var nodes []string
			for i := range tc.in.Comments {
				cid := fmt.Sprintf("C%d", i)
				ids = append(ids, `{"id":"`+cid+`"}`)
				nodes = append(nodes, thr(fmt.Sprintf("T%d", i), cid, tc.in.Comments[i].Path, 1))
			}
			reviewOut := `{"data":{"addPullRequestReview":{"pullRequestReview":{"id":"RV","state":"` + tc.state + `","url":"https://gh/rv","comments":{"nodes":[` + strings.Join(ids, ",") + `]}}}}}`
			steps := []step{{"pullRequest(number:$number)", preflightOK, nil}, {"addPullRequestReview(", reviewOut, nil}}
			if len(nodes) > 0 {
				// newest first in the page, so the second thread comes first
				rev := append([]string{}, nodes...)
				for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
					rev[i], rev[j] = rev[j], rev[i]
				}
				steps = append(steps, step{"reviewThreads(last:100", threadPage(rev...), nil})
			}
			f := &fakeGQL{t: t, steps: steps}
			res, err := SubmitReview(context.Background(), f.run, "o/r", 5, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			m := f.calls[1]
			if !strings.Contains(m.query, tc.wantQ) {
				t.Errorf("query:\n%s\nwant it to contain:\n%s", m.query, tc.wantQ)
			}
			if !reflect.DeepEqual(m.vars, tc.wantVars) {
				t.Errorf("vars: %v\nwant:  %v", m.vars, tc.wantVars)
			}
			for _, c := range tc.in.Comments {
				if strings.Contains(m.query, c.Body) {
					t.Error("user text leaked into the query")
				}
			}
			if res.State != tc.state || res.URL != "https://gh/rv" || len(res.Threads) != len(tc.in.Comments) {
				t.Fatalf("result: %+v", res)
			}
			for i, th := range res.Threads { // returned in submission order
				if th.ID != fmt.Sprintf("T%d", i) {
					t.Errorf("thread %d is %s", i, th.ID)
				}
			}
		})
	}
}

func TestSubmitReviewTypedVars(t *testing.T) {
	for _, k := range []string{"line0", "line12", "startLine3", "line", "number"} {
		if !isTypedVar(k) {
			t.Errorf("%s must be typed", k)
		}
	}
	for _, k := range []string{"p0", "b0", "side0", "body", "commit", "pr", "lineage1", "line0x"} {
		if isTypedVar(k) {
			t.Errorf("%s must be a string", k)
		}
	}
}

func TestSubmitReviewFailures(t *testing.T) {
	code := func(err error) int {
		var se *StatusError
		if !errors.As(err, &se) {
			t.Fatalf("not a StatusError: %v", err)
		}
		return se.Code
	}
	ctx := context.Background()

	// pending review: 409, nothing sent
	f := &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightPending, nil}}}
	_, err := SubmitReview(ctx, f.run, "o/r", 5, model.ReviewSubmission{Event: "APPROVE"})
	if code(err) != 409 || !strings.Contains(err.Error(), "pending review on GitHub; submit or discard it first") || len(f.calls) != 1 {
		t.Errorf("pending: %v calls=%d", err, len(f.calls))
	}

	// unknown event is refused before any call
	f = &fakeGQL{t: t}
	if _, err := SubmitReview(ctx, f.run, "o/r", 5, model.ReviewSubmission{Event: "DISMISS"}); code(err) != 400 || len(f.calls) != 0 {
		t.Errorf("event: %v", err)
	}

	one := []model.ReviewComment{{Path: "a/b.sql", Line: 12, Side: "RIGHT", Body: "x"}}
	two := append(append([]model.ReviewComment{}, one...), model.ReviewComment{Path: "c", Line: 2, Side: "LEFT", Body: "y"})
	for name, c := range map[string]struct {
		event    string
		comments []model.ReviewComment
		gh       string
		want     int
		contains string
	}{
		"own PR approve":   {"APPROVE", nil, "gh: Can not approve your own pull request", 422, "your own pull request"},
		"own PR changes":   {"REQUEST_CHANGES", nil, "gh: Can not request changes on your own pull request", 422, "your own pull request"},
		"line not in diff": {"COMMENT", one, "gh: Pull request review thread line must be part of the diff", 422, "a/b.sql:12"},
		"unknown line":     {"COMMENT", two, "gh: Pull request review thread line must be part of the diff", 422, "not part of the diff"},
		"no permission":    {"APPROVE", nil, "gh: Resource not accessible by personal access token", 403, ""},
		"other":            {"APPROVE", nil, "gh: something odd", 502, ""},
	} {
		f := &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightOK, nil}, {"addPullRequestReview(", "", errors.New("gh api graphql: exit status 1: " + c.gh)}}}
		_, err := SubmitReview(ctx, f.run, "o/r", 5, model.ReviewSubmission{Event: c.event, Body: "b", Comments: c.comments})
		if err == nil || code(err) != c.want || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// the diff pre-check names the offending line and sends nothing
	f = &fakeGQL{t: t, steps: []step{{"pullRequest(number:$number)", preflightOK, nil}}}
	in := model.ReviewSubmission{Event: "COMMENT", Comments: two, InDiff: func(head, path, side string, line int) (bool, bool) {
		return path != "c", true
	}}
	_, err = SubmitReview(ctx, f.run, "o/r", 5, in)
	if code(err) != 422 || !strings.Contains(err.Error(), "c:2 is not part of the diff") || len(f.calls) != 1 {
		t.Errorf("precheck: %v calls=%d", err, len(f.calls))
	}

	// GitHub leaving the review pending is an error, not a success
	f = &fakeGQL{t: t, steps: []step{
		{"pullRequest(number:$number)", preflightOK, nil},
		{"addPullRequestReview(", `{"data":{"addPullRequestReview":{"pullRequestReview":{"id":"R","state":"PENDING","url":"u","comments":{"nodes":[]}}}}}`, nil},
	}}
	if _, err := SubmitReview(ctx, f.run, "o/r", 5, model.ReviewSubmission{Event: "APPROVE"}); code(err) != 502 {
		t.Errorf("pending result: %v", err)
	}
}
