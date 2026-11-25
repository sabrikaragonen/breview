package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

type fakes struct {
	comments, threads, replies, resolves, convCalls atomic.Int32
	lastThread                                      model.NewThread
	lastResolve                                     bool
	err                                             error
	viewerCalls                                     atomic.Int32
}

func (f *fakes) handler(port int) http.Handler {
	return New(Options{
		Config:   Config{DefaultRepo: "o/r"},
		Sessions: session.NewManager(context.Background(), nil, nil),
		Port:     port,
		Conversation: func(context.Context, string, int) (model.Conversation, error) {
			f.convCalls.Add(1)
			return model.Conversation{Comments: []model.Comment{}, Threads: []model.Thread{}}, nil
		},
		AddComment: func(_ context.Context, repo string, n int, body string) (model.Comment, error) {
			f.comments.Add(1)
			return model.Comment{ID: "C", Kind: model.KindComment, HTML: repo + body}, f.err
		},
		AddThread: func(_ context.Context, _ string, _ int, t model.NewThread) (model.Thread, error) {
			f.threads.Add(1)
			f.lastThread = t
			return model.Thread{ID: "T", Path: t.Path, Side: t.Side, Comments: []model.Comment{}}, f.err
		},
		ReplyThread: func(_ context.Context, _ string, _ int, id, body string) (model.Comment, error) {
			f.replies.Add(1)
			return model.Comment{ID: "R", Kind: model.KindInline, HTML: id + body}, f.err
		},
		ResolveThread: func(_ context.Context, _ string, _ int, id string, resolved bool) (model.ThreadResolution, error) {
			f.resolves.Add(1)
			f.lastResolve = resolved
			return model.ThreadResolution{ID: id, IsResolved: resolved}, f.err
		},
		Viewer: func(context.Context) (string, error) { f.viewerCalls.Add(1); return "sabri", nil },
	})
}

func (f *fakes) writes() int32 {
	return f.comments.Load() + f.threads.Load() + f.replies.Load() + f.resolves.Load()
}

type req struct {
	method, path, body, host, origin, ctype string
	noHeader                                bool
}

func do(h http.Handler, r req) *httptest.ResponseRecorder {
	if r.method == "" {
		r.method = http.MethodPost
	}
	if r.host == "" {
		r.host = "127.0.0.1:7878"
	}
	if r.ctype == "" {
		r.ctype = "application/json"
	}
	rq := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	rq.Host = r.host
	rq.Header.Set("Content-Type", r.ctype)
	if !r.noHeader {
		rq.Header.Set("X-Breview", "1")
	}
	if r.origin != "" {
		rq.Header.Set("Origin", r.origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, rq)
	return rec
}

func post(h http.Handler, path, body string) *httptest.ResponseRecorder {
	return do(h, req{path: path, body: body})
}

func TestWriteSuccess(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)

	rec := post(h, "/api/comments", `{"repo":"o/r","number":5,"body":"hi"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"kind":"comment"`) || !strings.Contains(rec.Body.String(), `"html":"o/rhi"`) {
		t.Errorf("comment: %d %s", rec.Code, rec.Body)
	}
	rec = post(h, "/api/threads", `{"repo":"o/r","number":5,"path":"a/b.sql","line":9,"side":"LEFT","startLine":4,"body":"x"}`)
	if rec.Code != 200 || f.lastThread.Path != "a/b.sql" || f.lastThread.Line != 9 || f.lastThread.Side != "LEFT" || *f.lastThread.StartLine != 4 || f.lastThread.Body != "x" {
		t.Errorf("thread: %d %s %+v", rec.Code, rec.Body, f.lastThread)
	}
	rec = post(h, "/api/threads/reply", `{"repo":"o/r","number":5,"threadId":"PRRT_abc","body":"re"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"kind":"inline"`) || !strings.Contains(rec.Body.String(), "PRRT_abcre") {
		t.Errorf("reply: %d %s", rec.Code, rec.Body)
	}
	rec = post(h, "/api/threads/resolve", `{"repo":"o/r","number":5,"threadId":"PRRT_abc","resolved":false}`)
	if rec.Code != 200 || rec.Body.String() != `{"id":"PRRT_abc","isResolved":false}` || f.lastResolve {
		t.Errorf("resolve: %d %s", rec.Code, rec.Body)
	}
	rec = post(h, "/api/threads/resolve", `{"repo":"o/r","number":5,"threadId":"PRRT_abc","resolved":true}`)
	if rec.Code != 200 || !f.lastResolve {
		t.Errorf("resolve true: %d %s", rec.Code, rec.Body)
	}
}

func TestWriteValidation(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)
	big := strings.Repeat("x", 65537)
	ok := `"repo":"o/r","number":5`
	for name, c := range map[string]struct{ path, body string }{
		"bad repo":            {"/api/comments", `{"repo":"../x","number":5,"body":"b"}`},
		"no repo":             {"/api/comments", `{"number":5,"body":"b"}`},
		"zero number":         {"/api/comments", `{"repo":"o/r","number":0,"body":"b"}`},
		"string number":       {"/api/comments", `{"repo":"o/r","number":"5","body":"b"}`},
		"empty body":          {"/api/comments", `{` + ok + `,"body":""}`},
		"blank body":          {"/api/comments", `{` + ok + `,"body":" \n\t"}`},
		"huge body":           {"/api/comments", `{` + ok + `,"body":"` + big + `"}`},
		"unknown field":       {"/api/comments", `{` + ok + `,"body":"b","extra":1}`},
		"not json":            {"/api/comments", `nope`},
		"trailing data":       {"/api/comments", `{` + ok + `,"body":"b"} {}`},
		"thread abs path":     {"/api/threads", `{` + ok + `,"path":"/etc/passwd","line":1,"side":"RIGHT","body":"b"}`},
		"thread dotdot":       {"/api/threads", `{` + ok + `,"path":"a/../../x","line":1,"side":"RIGHT","body":"b"}`},
		"thread empty path":   {"/api/threads", `{` + ok + `,"path":"","line":1,"side":"RIGHT","body":"b"}`},
		"thread line 0":       {"/api/threads", `{` + ok + `,"path":"a","line":0,"side":"RIGHT","body":"b"}`},
		"thread no line":      {"/api/threads", `{` + ok + `,"path":"a","side":"RIGHT","body":"b"}`},
		"thread bad side":     {"/api/threads", `{` + ok + `,"path":"a","line":1,"side":"right","body":"b"}`},
		"thread startLine>":   {"/api/threads", `{` + ok + `,"path":"a","line":3,"startLine":4,"side":"RIGHT","body":"b"}`},
		"thread startLine 0":  {"/api/threads", `{` + ok + `,"path":"a","line":3,"startLine":0,"side":"RIGHT","body":"b"}`},
		"thread empty body":   {"/api/threads", `{` + ok + `,"path":"a","line":3,"side":"RIGHT","body":""}`},
		"reply no thread":     {"/api/threads/reply", `{` + ok + `,"body":"b"}`},
		"reply bad thread":    {"/api/threads/reply", `{` + ok + `,"threadId":"a b\"}","body":"b"}`},
		"reply empty body":    {"/api/threads/reply", `{` + ok + `,"threadId":"T","body":""}`},
		"resolve no flag":     {"/api/threads/resolve", `{` + ok + `,"threadId":"T"}`},
		"resolve string flag": {"/api/threads/resolve", `{` + ok + `,"threadId":"T","resolved":"true"}`},
		"resolve no thread":   {"/api/threads/resolve", `{` + ok + `,"resolved":true}`},
	} {
		if rec := post(h, c.path, c.body); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.writes() != 0 {
		t.Errorf("%d writes reached the backend", f.writes())
	}
	// body limit: 413
	if rec := post(h, "/api/comments", `{`+ok+`,"body":"`+strings.Repeat("x", 300<<10)+`"}`); rec.Code != 413 {
		t.Errorf("oversized request: %d", rec.Code)
	}
	// exactly 65536 characters passes
	if rec := post(h, "/api/comments", `{`+ok+`,"body":"`+strings.Repeat("é", 65536)+`"}`); rec.Code != 200 {
		t.Errorf("max length body: %d %s", rec.Code, rec.Body)
	}
}

func TestWriteErrorMapping(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)
	for err, want := range map[error]int{
		&github.StatusError{Code: 409, Msg: "you have a pending review on GitHub; submit or discard it first"}: 409,
		&github.StatusError{Code: 422, Msg: "Line must be part of the diff"}:                                   422,
		&github.StatusError{Code: 403, Msg: "Resource not accessible"}:                                         403,
		errors.New("boom"): 502,
	} {
		f.err = err
		rec := post(h, "/api/threads", `{"repo":"o/r","number":5,"path":"a","line":1,"side":"RIGHT","body":"b"}`)
		var got map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != want || got["error"] != err.Error() {
			t.Errorf("%v: %d %s", err, rec.Code, rec.Body)
		}
	}
}

func TestWriteInvalidatesConversationCache(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)
	get := func(n int) {
		rec := do(h, req{method: "GET", path: "/api/conversation?repo=o/r&number=" + string(rune('0'+n))})
		if rec.Code != 200 {
			t.Fatalf("conversation: %d", rec.Code)
		}
	}
	get(5)
	get(5)
	get(6)
	if f.convCalls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", f.convCalls.Load())
	}
	for i, p := range []struct{ path, body string }{
		{"/api/comments", `{"repo":"o/r","number":5,"body":"b"}`},
		{"/api/threads", `{"repo":"o/r","number":5,"path":"a","line":1,"side":"RIGHT","body":"b"}`},
		{"/api/threads/reply", `{"repo":"o/r","number":5,"threadId":"T","body":"b"}`},
		{"/api/threads/resolve", `{"repo":"o/r","number":5,"threadId":"T","resolved":true}`},
	} {
		before := f.convCalls.Load()
		get(5)
		get(5) // cached
		if f.convCalls.Load() != before {
			t.Fatalf("%d: expected cached read", i)
		}
		if rec := post(h, p.path, p.body); rec.Code != 200 {
			t.Fatalf("%s: %d", p.path, rec.Code)
		}
		get(5)
		if f.convCalls.Load() != before+1 {
			t.Errorf("%s: cache not invalidated (calls %d -> %d)", p.path, before, f.convCalls.Load())
		}
	}
	// other PRs are untouched
	before := f.convCalls.Load()
	get(6)
	if f.convCalls.Load() != before {
		t.Error("PR 6 cache was dropped")
	}
	// a failed write still invalidates (it may have partially succeeded)
	f.err = errors.New("x")
	post(h, "/api/comments", `{"repo":"o/r","number":6,"body":"b"}`)
	get(6)
	if f.convCalls.Load() != before+1 {
		t.Error("failed write did not invalidate")
	}
}

func TestSecurityRejections(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)
	body := `{"repo":"o/r","number":5,"body":"b"}`
	for name, c := range map[string]struct {
		r    req
		want int
	}{
		"missing custom header":  {req{path: "/api/comments", body: body, noHeader: true}, 403},
		"form content type":      {req{path: "/api/comments", body: body, ctype: "application/x-www-form-urlencoded"}, 415},
		"text/plain":             {req{path: "/api/comments", body: body, ctype: "text/plain"}, 415},
		"no content type":        {req{path: "/api/comments", body: body, ctype: "-"}, 415},
		"foreign origin":         {req{path: "/api/comments", body: body, origin: "https://evil.example"}, 403},
		"null origin":            {req{path: "/api/comments", body: body, origin: "null"}, 403},
		"other port origin":      {req{path: "/api/comments", body: body, origin: "http://localhost:5174"}, 403},
		"https dev origin":       {req{path: "/api/comments", body: body, origin: "https://localhost:5173"}, 403},
		"rebinding host":         {req{path: "/api/comments", body: body, host: "evil.example:7878"}, 403},
		"rebinding host no port": {req{path: "/api/comments", body: body, host: "localhost"}, 403},
		"loopback wrong port":    {req{path: "/api/comments", body: body, host: "127.0.0.1:9999"}, 403},
		"host suffix trick":      {req{path: "/api/comments", body: body, host: "localhost.evil.example:7878"}, 403},
		"GET bad host":           {req{method: "GET", path: "/api/config", host: "evil.example:7878"}, 403},
		"GET foreign origin":     {req{method: "GET", path: "/api/conversation?repo=o/r&number=1", origin: "https://evil.example"}, 403},
		"preflight foreign":      {req{method: "OPTIONS", path: "/api/comments", origin: "https://evil.example"}, 403},
		"preflight bad host":     {req{method: "OPTIONS", path: "/api/comments", origin: "http://localhost:5173", host: "evil.example"}, 403},
	} {
		if c.r.ctype == "-" {
			c.r.ctype = ""
		}
		rq := c.r
		var rec *httptest.ResponseRecorder
		if rq.ctype == "" && name == "no content type" {
			r := httptest.NewRequest("POST", rq.path, strings.NewReader(rq.body))
			r.Host = "127.0.0.1:7878"
			r.Header.Set("X-Breview", "1")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, r)
		} else {
			rec = do(h, rq)
		}
		if rec.Code != c.want || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") == "https://evil.example" {
			t.Errorf("%s: foreign origin was allowed by CORS", name)
		}
	}
	if f.writes() != 0 {
		t.Errorf("%d writes got through a rejected request", f.writes())
	}
}

func TestSecurityAllowed(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)
	body := `{"repo":"o/r","number":5,"body":"b"}`
	for name, r := range map[string]req{
		"dev origin":            {path: "/api/comments", body: body, origin: "http://localhost:5173"},
		"dev origin 127":        {path: "/api/comments", body: body, origin: "http://127.0.0.1:5173"},
		"same origin":           {path: "/api/comments", body: body, origin: "http://127.0.0.1:7878"},
		"same origin localhost": {path: "/api/comments", body: body, origin: "http://localhost:7878", host: "localhost:7878"},
		"ipv6 host":             {path: "/api/comments", body: body, host: "[::1]:7878"},
		"charset content type":  {path: "/api/comments", body: body, ctype: "application/json; charset=utf-8"},
		"no origin (curl)":      {path: "/api/comments", body: body},
	} {
		if rec := do(h, r); rec.Code != 200 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// CORS preflight from the dev origin
	rec := do(h, req{method: "OPTIONS", path: "/api/comments", origin: "http://localhost:5173", noHeader: true})
	hd := rec.Header()
	if rec.Code != 204 || hd.Get("Access-Control-Allow-Origin") != "http://localhost:5173" ||
		hd.Get("Access-Control-Allow-Methods") != "GET, POST, DELETE, OPTIONS" ||
		!strings.Contains(hd.Get("Access-Control-Allow-Headers"), "X-Breview") ||
		!strings.Contains(hd.Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Errorf("preflight: %d %v", rec.Code, hd)
	}
	// responses to dev-origin requests carry the CORS headers; same-origin ones don't need them
	rec = do(h, req{path: "/api/comments", body: body, origin: "http://localhost:5173"})
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Errorf("no ACAO on dev-origin response: %v", rec.Header())
	}
	// GET reads keep working, a non-API POST path does not write anything
	if rec := do(h, req{method: "GET", path: "/api/config"}); rec.Code != 200 {
		t.Errorf("config: %d", rec.Code)
	}
	// the extra --host name is accepted
	h2 := New(Options{Config: Config{Local: true}, Local: &session.Entry{}, Port: 7878, Host: "mybox"})
	if rec := do(h2, req{method: "GET", path: "/api/config", host: "mybox:7878"}); rec.Code != 200 {
		t.Errorf("--host name: %d", rec.Code)
	}
}

func TestWriteLocalMode(t *testing.T) {
	f := &fakes{}
	h := New(Options{
		Config: Config{Local: true}, Local: &session.Entry{},
		AddComment: func(context.Context, string, int, string) (model.Comment, error) {
			f.comments.Add(1)
			return model.Comment{}, nil
		},
	})
	for _, p := range []string{"/api/comments", "/api/threads", "/api/threads/reply", "/api/threads/resolve"} {
		if rec := post(h, p, `{"repo":"o/r","number":5,"body":"b"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "local mode") {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if f.comments.Load() != 0 {
		t.Error("local mode wrote")
	}
}

func TestConfigViewer(t *testing.T) {
	f := &fakes{}
	h := f.handler(7878)
	for i := 0; i < 3; i++ {
		rec := do(h, req{method: "GET", path: "/api/config"})
		var c map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		if c["viewer"] != "sabri" || c["defaultRepo"] != "o/r" || c["local"] != false {
			t.Errorf("config: %s", rec.Body)
		}
	}
	if f.viewerCalls.Load() != 1 {
		t.Errorf("viewer fetched %d times, want once", f.viewerCalls.Load())
	}

	// failure -> "" (and a retry on the next call); a slow lookup does not block past the wait
	var calls atomic.Int32
	v := &viewerCache{fetch: func(ctx context.Context) (string, error) {
		if calls.Add(1) == 1 {
			return "", errors.New("gh missing")
		}
		time.Sleep(50 * time.Millisecond)
		return "late", nil
	}}
	if got := v.get(context.Background(), time.Second); got != "" {
		t.Errorf("failed lookup: %q", got)
	}
	if got := v.get(context.Background(), time.Millisecond); got != "" {
		t.Errorf("slow lookup should time out empty: %q", got)
	}
	if got := v.get(context.Background(), time.Second); got != "late" {
		t.Errorf("after lookup: %q", got)
	}

	// no fetcher / local mode: ""
	h = New(Options{Config: Config{Local: true}, Local: &session.Entry{}})
	if rec := do(h, req{method: "GET", path: "/api/config"}); !strings.Contains(rec.Body.String(), `"viewer":""`) {
		t.Errorf("local config: %s", rec.Body)
	}
}
