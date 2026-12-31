package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

// requestHeader must be present on every state-changing request. A custom
// header makes a cross-origin request subject to a CORS preflight, which only
// the allowed origins pass.
const requestHeader = "X-Breview"

// guard protects the whole API: a DNS-rebinding guard (Host must be a loopback
// name, or the --host name, on the server's port), an Origin allow-list, CORS for the dev origins,
// and for state-changing methods the custom header and JSON content type.
func guard(port int, extraHost string, next http.Handler) http.Handler {
	return guardWith(guardRules{
		host:    func(h string) bool { return allowedHost(h, port, extraHost) },
		cors:    func(o string) bool { return allowedOrigins[o] },
		same:    sameOrigin,
		headers: "Content-Type, " + requestHeader,
	}, next)
}

// guardRules are the mode-specific parts of the guard: the accepted Host
// headers, the cross-origin dev origins, what counts as same-origin and the
// request headers a preflight allows.
type guardRules struct {
	host    func(host string) bool
	cors    func(origin string) bool
	same    func(origin, host string) bool
	headers string
}

func guardWith(rules guardRules, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rules.host(r.Host) {
			writeErr(w, http.StatusForbidden, "forbidden: unexpected Host header")
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			if !rules.cors(o) && !rules.same(o, r.Host) {
				writeErr(w, http.StatusForbidden, "forbidden: cross-origin request")
				return
			}
			if rules.cors(o) {
				w.Header().Set("Access-Control-Allow-Origin", o)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", rules.headers)
			}
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		case http.MethodOptions:
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			if r.Header.Get(requestHeader) != "1" {
				writeErr(w, http.StatusForbidden, "forbidden: missing "+requestHeader+": 1 header")
				return
			}
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				writeErr(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// allowedHost reports whether host (a Host header) is localhost, 127.0.0.1 or
// [::1] (or extra, the name given with --host), on the given port when port != 0.
func allowedHost(host string, port int, extra string) bool {
	h, p, err := net.SplitHostPort(host)
	if err != nil {
		if port != 0 {
			return false // no port in the header
		}
		h = strings.Trim(host, "[]")
	} else if port != 0 && p != strconv.Itoa(port) {
		return false
	}
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || (extra != "" && h == extra)
}

// sameOrigin reports whether origin is the http origin of host (the validated Host header).
func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "http" && u.Host == host && u.Path == "" && u.RawQuery == ""
}

// viewerCache resolves the authenticated login at most once, in the background.
type viewerCache struct {
	fetch func(context.Context) (string, error)
	mu    sync.Mutex
	login string
	done  bool
	wait  chan struct{} // non-nil while a fetch is in flight
}

// get returns the login, or "" if it is unknown (not yet resolved within
// timeout, or the lookup failed; a failed lookup is retried on the next call).
func (v *viewerCache) get(ctx context.Context, timeout time.Duration) string {
	if v.fetch == nil {
		return ""
	}
	v.mu.Lock()
	if v.done {
		defer v.mu.Unlock()
		return v.login
	}
	if v.wait == nil {
		ch := make(chan struct{})
		v.wait = ch
		go func() {
			fctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			login, err := v.fetch(fctx)
			v.mu.Lock()
			if err == nil && login != "" {
				v.login, v.done = login, true
			}
			v.wait = nil
			v.mu.Unlock()
			close(ch)
		}()
	}
	ch := v.wait
	v.mu.Unlock()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-ch:
	case <-t.C:
	case <-ctx.Done():
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.login
}

type configResponse struct {
	Config
	Viewer string `json:"viewer"`
	// Update is the cached release check (additive; absent when disabled or a development build).
	Update *model.UpdateInfo `json:"update,omitempty"`
	// Hosted and AuthRequired are only set in hosted mode.
	Hosted       bool `json:"hosted,omitempty"`
	AuthRequired bool `json:"authRequired,omitempty"`
}

func (s *srv) config(w http.ResponseWriter, r *http.Request) {
	resp := configResponse{Config: s.o.Config}
	if s.gate != nil {
		resp.Hosted, resp.AuthRequired = true, true
	}
	if !s.o.Config.Local {
		resp.Viewer = s.login(r.Context())
	}
	if s.o.Update != nil {
		resp.Update = s.o.Update.Info()
	}
	writeJSON(w, http.StatusOK, resp)
}

// login is the GitHub user a request acts as, "" when unknown.
func (s *srv) login(ctx context.Context) string {
	if s.gate != nil {
		return auth.Login(ctx)
	}
	return s.viewer.get(ctx, viewerWait)
}

// invalidate drops the cached conversation of a PR (and fences in-flight fetches).
func (s *srv) invalidate(key session.Key) {
	s.mu.Lock()
	for k := range s.convs {
		if k.Key == key {
			delete(s.convs, k)
		}
	}
	s.gen[key]++
	s.mu.Unlock()
}

// decodeBody reads a bounded JSON object into dst, rejecting unknown fields and trailing data.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	if err == nil {
		if _, e := dec.Token(); !errors.Is(e, io.EOF) {
			err = errors.New("unexpected data after the JSON object")
		}
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		}
		return false
	}
	return true
}

type target struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

func (t target) key() (session.Key, error) {
	k := session.Key{Repo: t.Repo, Number: t.Number}
	return k, session.ValidKey(k)
}

func validBody(body string) string {
	switch {
	case strings.TrimSpace(body) == "":
		return "body must not be empty"
	case len([]rune(body)) > maxCommentLen:
		return "body must be at most " + strconv.Itoa(maxCommentLen) + " characters"
	}
	return ""
}

var nodeIDRe = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,200}$`)

// writeFailure reports an error of a write operation with the status it carries.
func writeFailure(w http.ResponseWriter, err error) {
	var se *github.StatusError
	if errors.As(err, &se) {
		writeErr(w, se.Code, se.Msg)
		return
	}
	writeErr(w, http.StatusBadGateway, err.Error())
}

// begin checks the mode, decodes the body into dst and validates its PR target.
func (s *srv) begin(w http.ResponseWriter, r *http.Request, available bool, dst interface{ key() (session.Key, error) }) (session.Key, bool) {
	if s.o.Config.Local || !available {
		writeErr(w, http.StatusBadRequest, "writing comments is not available in local mode")
		return session.Key{}, false
	}
	if !decodeBody(w, r, dst) {
		return session.Key{}, false
	}
	key, err := dst.key()
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return session.Key{}, false
	}
	// The repository is in the body here, so the gate could not check it.
	if s.gate != nil && !s.gate.canRead(w, r, key.Repo) {
		return session.Key{}, false
	}
	return key, true
}

type commentReq struct {
	target
	Body string `json:"body"`
}

func (s *srv) postComment(w http.ResponseWriter, r *http.Request) {
	var req commentReq
	key, ok := s.begin(w, r, s.o.AddComment != nil, &req)
	if !ok {
		return
	}
	if msg := validBody(req.Body); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	c, err := s.o.AddComment(r.Context(), key.Repo, key.Number, req.Body)
	s.invalidate(key)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

type threadReq struct {
	target
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine *int   `json:"startLine"`
	Body      string `json:"body"`
}

func (s *srv) postThread(w http.ResponseWriter, r *http.Request) {
	var req threadReq
	key, ok := s.begin(w, r, s.o.AddThread != nil, &req)
	if !ok {
		return
	}
	msg := validBody(req.Body)
	switch {
	case msg != "":
	case !validPath(req.Path):
		msg = "invalid path"
	case req.Line < 1:
		msg = "line must be a positive integer"
	case req.Side != "LEFT" && req.Side != "RIGHT":
		msg = "side must be LEFT or RIGHT"
	case req.StartLine != nil && (*req.StartLine < 1 || *req.StartLine > req.Line):
		msg = "startLine must be between 1 and line"
	}
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	th, err := s.o.AddThread(r.Context(), key.Repo, key.Number, model.NewThread{
		Path: req.Path, Line: req.Line, Side: req.Side, StartLine: req.StartLine, Body: req.Body,
	})
	s.invalidate(key)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

type replyReq struct {
	target
	ThreadID string `json:"threadId"`
	Body     string `json:"body"`
}

func (s *srv) postReply(w http.ResponseWriter, r *http.Request) {
	var req replyReq
	key, ok := s.begin(w, r, s.o.ReplyThread != nil, &req)
	if !ok {
		return
	}
	msg := validBody(req.Body)
	if msg == "" && !nodeIDRe.MatchString(req.ThreadID) {
		msg = "invalid threadId"
	}
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	c, err := s.o.ReplyThread(r.Context(), key.Repo, key.Number, req.ThreadID, req.Body)
	s.invalidate(key)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

type resolveReq struct {
	target
	ThreadID string `json:"threadId"`
	Resolved *bool  `json:"resolved"`
}

func (s *srv) postResolve(w http.ResponseWriter, r *http.Request) {
	var req resolveReq
	key, ok := s.begin(w, r, s.o.ResolveThread != nil, &req)
	if !ok {
		return
	}
	msg := ""
	switch {
	case !nodeIDRe.MatchString(req.ThreadID):
		msg = "invalid threadId"
	case req.Resolved == nil:
		msg = "resolved must be a boolean"
	}
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	res, err := s.o.ResolveThread(r.Context(), key.Repo, key.Number, req.ThreadID, *req.Resolved)
	s.invalidate(key)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
