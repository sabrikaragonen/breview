package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

type reviewFakes struct {
	calls    atomic.Int32
	convs    atomic.Int32
	last     model.ReviewSubmission
	lastRepo string
	lastNum  int
	err      error
	conv     model.Conversation
}

func (f *reviewFakes) handler() http.Handler {
	return New(Options{
		Config:   Config{DefaultRepo: "o/r"},
		Sessions: session.NewManager(context.Background(), nil, nil),
		Port:     7878,
		Conversation: func(context.Context, string, int) (model.Conversation, error) {
			f.convs.Add(1)
			return f.conv, nil
		},
		SubmitReview: func(_ context.Context, repo string, n int, in model.ReviewSubmission) (model.ReviewResult, error) {
			f.calls.Add(1)
			f.last, f.lastRepo, f.lastNum = in, repo, n
			return model.ReviewResult{URL: "https://gh/rv", State: "COMMENTED"}, f.err
		},
		Viewer: func(context.Context) (string, error) { return "Sabri", nil },
	})
}

const okPR = `"repo":"o/r","number":5`

func TestSubmitReviewSuccess(t *testing.T) {
	f := &reviewFakes{}
	h := f.handler()
	rec := post(h, "/api/review/submit", `{`+okPR+`,"event":"COMMENT","body":"s","comments":[{"path":"a/b.sql","line":9,"side":"LEFT","startLine":4,"body":"x"},{"path":"c","line":1,"side":"RIGHT","body":"y"}]}`)
	if rec.Code != 200 || rec.Body.String() != `{"url":"https://gh/rv","state":"COMMENTED","threads":[]}` {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	got := f.last
	if f.lastRepo != "o/r" || f.lastNum != 5 || got.Event != "COMMENT" || got.Body != "s" || len(got.Comments) != 2 ||
		got.Comments[0].Path != "a/b.sql" || got.Comments[0].Line != 9 || got.Comments[0].Side != "LEFT" || *got.Comments[0].StartLine != 4 || got.Comments[1].Body != "y" {
		t.Errorf("submission: %+v", got)
	}
	// approve with nothing at all is fine; comments default to an empty list
	rec = post(h, "/api/review/submit", `{`+okPR+`,"event":"APPROVE"}`)
	if rec.Code != 200 || f.last.Comments == nil || len(f.last.Comments) != 0 {
		t.Errorf("approve: %d %s %+v", rec.Code, rec.Body, f.last)
	}
}

func TestSubmitReviewValidation(t *testing.T) {
	f := &reviewFakes{}
	h := f.handler()
	cmt := func(extra string) string {
		return `{"path":"a.sql","line":3,"side":"RIGHT","body":"x"` + extra + `}`
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = cmt("")
	}
	for name, c := range map[string]struct{ body, want string }{
		"bad json":                   {`{`, "invalid JSON"},
		"unknown field":              {`{` + okPR + `,"event":"APPROVE","x":1}`, "unknown field"},
		"bad repo":                   {`{"repo":"nope","number":5,"event":"APPROVE"}`, "invalid repo"},
		"no event":                   {`{` + okPR + `}`, "event must be"},
		"lowercase event":            {`{` + okPR + `,"event":"approve"}`, "event must be"},
		"dismiss":                    {`{` + okPR + `,"event":"DISMISS"}`, "event must be"},
		"request changes no body":    {`{` + okPR + `,"event":"REQUEST_CHANGES","comments":[` + cmt("") + `]}`, "summary is required"},
		"request changes blank body": {`{` + okPR + `,"event":"REQUEST_CHANGES","body":"  \n"}`, "summary is required"},
		"comment nothing":            {`{` + okPR + `,"event":"COMMENT"}`, "summary or at least one comment"},
		"comment blank":              {`{` + okPR + `,"event":"COMMENT","body":" ","comments":[]}`, "summary or at least one comment"},
		"summary too long":           {`{` + okPR + `,"event":"APPROVE","body":"` + strings.Repeat("x", 65537) + `"}`, "at most 65536"},
		"101 comments":               {`{` + okPR + `,"event":"COMMENT","comments":[` + strings.Join(many, ",") + `]}`, "at most 100"},
		"empty comment body":         {`{` + okPR + `,"event":"COMMENT","comments":[{"path":"a","line":1,"side":"RIGHT","body":" "}]}`, "comment 1: body must not be empty"},
		"bad path":                   {`{` + okPR + `,"event":"COMMENT","comments":[` + cmt("") + `,{"path":"../x","line":1,"side":"RIGHT","body":"b"}]}`, "comment 2: invalid path"},
		"line zero":                  {`{` + okPR + `,"event":"COMMENT","comments":[{"path":"a","line":0,"side":"RIGHT","body":"b"}]}`, "line must be a positive"},
		"bad side":                   {`{` + okPR + `,"event":"COMMENT","comments":[{"path":"a","line":1,"side":"BOTH","body":"b"}]}`, "side must be"},
		"start after line":           {`{` + okPR + `,"event":"COMMENT","comments":[` + cmt(`,"startLine":9`) + `]}`, "startLine must be"},
	} {
		rec := post(h, "/api/review/submit", c.body)
		if rec.Code != 400 && rec.Code != 413 || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// the limits themselves are fine
	exactly := make([]string, 100)
	for i := range exactly {
		exactly[i] = cmt("")
	}
	if rec := post(h, "/api/review/submit", `{`+okPR+`,"event":"COMMENT","comments":[`+strings.Join(exactly, ",")+`]}`); rec.Code == 400 && strings.Contains(rec.Body.String(), "at most 100") {
		t.Errorf("100 comments rejected: %s", rec.Body)
	}
	if f.calls.Load() > 1 {
		t.Errorf("%d submissions got through validation", f.calls.Load())
	}
}

func TestSubmitReviewErrorMapping(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
		msg  string
	}{
		{&github.StatusError{Code: 409, Msg: "you have a pending review on GitHub; submit or discard it first"}, 409, "pending review on GitHub"},
		{&github.StatusError{Code: 422, Msg: "GitHub does not let you approve or request changes on your own pull request"}, 422, "your own pull request"},
		{&github.StatusError{Code: 422, Msg: "a/b.sql:12 is not part of the diff"}, 422, "a/b.sql:12"},
		{&github.StatusError{Code: 403, Msg: "no permission"}, 403, "no permission"},
		{errors.New("boom"), 502, "boom"},
	} {
		f := &reviewFakes{err: c.err}
		rec := post(f.handler(), "/api/review/submit", `{`+okPR+`,"event":"APPROVE"}`)
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.msg) {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body)
		}
	}
}

func TestSubmitReviewGuardAndModes(t *testing.T) {
	f := &reviewFakes{}
	h := f.handler()
	body := `{` + okPR + `,"event":"APPROVE"}`
	for name, r := range map[string]req{
		"missing custom header": {path: "/api/review/submit", body: body, noHeader: true},
		"form content type":     {path: "/api/review/submit", body: body, ctype: "application/x-www-form-urlencoded"},
		"text/plain":            {path: "/api/review/submit", body: body, ctype: "text/plain"},
		"foreign origin":        {path: "/api/review/submit", body: body, origin: "https://evil.example"},
		"null origin":           {path: "/api/review/submit", body: body, origin: "null"},
		"rebinding host":        {path: "/api/review/submit", body: body, host: "evil.example:7878"},
		"wrong port":            {path: "/api/review/submit", body: body, host: "127.0.0.1:9999"},
	} {
		if rec := do(h, r); rec.Code != 403 && rec.Code != 415 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := do(h, req{method: "GET", path: "/api/review/submit"}); rec.Code == 200 {
		t.Errorf("GET: %d", rec.Code)
	}
	if f.calls.Load() != 0 {
		t.Errorf("%d submissions got through a rejected request", f.calls.Load())
	}

	// local mode and a server without the capability
	local := New(Options{Config: Config{Local: true}, Local: &session.Entry{}, SubmitReview: f.handlerSubmit()})
	if rec := post(local, "/api/review/submit", body); rec.Code != 400 || !strings.Contains(rec.Body.String(), "local mode") {
		t.Errorf("local: %d %s", rec.Code, rec.Body)
	}
	bare := New(Options{Config: Config{DefaultRepo: "o/r"}, Sessions: session.NewManager(context.Background(), nil, nil)})
	if rec := post(bare, "/api/review/submit", body); rec.Code != 400 {
		t.Errorf("unsupported: %d", rec.Code)
	}
	if f.calls.Load() != 0 {
		t.Error("local mode submitted")
	}
}

func (f *reviewFakes) handlerSubmit() ReviewSubmitter {
	return func(context.Context, string, int, model.ReviewSubmission) (model.ReviewResult, error) {
		f.calls.Add(1)
		return model.ReviewResult{}, nil
	}
}

func TestSubmitReviewInvalidatesConversation(t *testing.T) {
	f := &reviewFakes{}
	h := f.handler()
	get := func() { do(h, req{method: "GET", path: "/api/conversation?repo=o/r&number=5"}) }
	get()
	get()
	if f.convs.Load() != 1 {
		t.Fatalf("not cached: %d", f.convs.Load())
	}
	post(h, "/api/review/submit", `{`+okPR+`,"event":"APPROVE"}`)
	get()
	if f.convs.Load() != 2 {
		t.Error("conversation cache survived a submitted review")
	}
	// a failed submit invalidates too
	f.err = errors.New("x")
	post(h, "/api/review/submit", `{`+okPR+`,"event":"APPROVE"}`)
	get()
	if f.convs.Load() != 3 {
		t.Error("failed submit did not invalidate")
	}
}

func TestConversationViewerFields(t *testing.T) {
	f := &reviewFakes{conv: model.Conversation{
		Description: model.Description{Author: "sabri"},
		Comments: []model.Comment{
			{ID: "1", Kind: model.KindReview, Author: "sabri", ReviewState: "CHANGES_REQUESTED", CreatedAt: "2026-01-01T00:00:00Z", URL: "u1"},
			{ID: "2", Kind: model.KindReview, Author: "other", ReviewState: "APPROVED", CreatedAt: "2026-01-04T00:00:00Z", URL: "u2"},
			{ID: "3", Kind: model.KindReview, Author: "sabri", ReviewState: "APPROVED", CreatedAt: "2026-01-02T00:00:00Z", URL: "u3"},
			{ID: "4", Kind: model.KindComment, Author: "sabri", CreatedAt: "2026-01-09T00:00:00Z", URL: "u4"},
		},
		Threads: []model.Thread{},
	}}
	rec := do(f.handler(), req{method: "GET", path: "/api/conversation?repo=o/r&number=5"})
	var got struct {
		ViewerDidAuthor    bool                `json:"viewerDidAuthor"`
		ViewerLatestReview *model.ViewerReview `json:"viewerLatestReview"`
		Comments           []model.Comment     `json:"comments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.ViewerDidAuthor || len(got.Comments) != 4 {
		t.Errorf("author/comments: %s", rec.Body)
	}
	if got.ViewerLatestReview == nil || *got.ViewerLatestReview != (model.ViewerReview{State: "APPROVED", SubmittedAt: "2026-01-02T00:00:00Z", URL: "u3"}) {
		t.Errorf("latest review: %+v", got.ViewerLatestReview)
	}

	// someone else's PR, and no review of the viewer's: false and omitted
	f.conv = model.Conversation{Description: model.Description{Author: "other"}, Comments: []model.Comment{}, Threads: []model.Thread{}}
	h := f.handler()
	rec = do(h, req{method: "GET", path: "/api/conversation?repo=o/r&number=6"})
	if !strings.Contains(rec.Body.String(), `"viewerDidAuthor":false`) || strings.Contains(rec.Body.String(), "viewerLatestReview") {
		t.Errorf("other PR: %s", rec.Body)
	}
}

func TestParsePatchLines(t *testing.T) {
	d := parsePatchLines("--- a/x\n+++ b/x\n@@ -3,4 +3,5 @@ ctx\n a\n-b\n+B\n+C\n d\n\\ No newline at end of file\n@@ -20 +21,2 @@\n e\n+f\n")
	left := []int{3, 4, 5, 20}
	right := []int{3, 4, 5, 6, 21, 22}
	for _, n := range left {
		if !d.left[n] {
			t.Errorf("left %d missing", n)
		}
	}
	for _, n := range right {
		if !d.right[n] {
			t.Errorf("right %d missing", n)
		}
	}
	if len(d.left) != len(left) || len(d.right) != len(right) {
		t.Errorf("left=%v right=%v", d.left, d.right)
	}
}
