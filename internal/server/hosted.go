package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/session"
)

// Hosted configures a server that many people use, each request carrying the
// caller's GitHub token as `Authorization: Bearer <token>`.
type Hosted struct {
	// PublicURL is the address users open. It defines the accepted Host and
	// Origin; nil is for a loopback-only server.
	PublicURL *url.URL
	// Authenticate returns the login of the token in ctx; a *github.StatusError
	// of code 401 means the token is rejected.
	Authenticate func(ctx context.Context) (string, error)
	// CanRead proves that the token in ctx can read repo; a nil error is cached.
	CanRead func(ctx context.Context, repo string) error
	// Rate and Burst limit the API requests of one token (0: the defaults).
	Rate  float64
	Burst int
}

// Machine-readable codes of hosted-mode errors.
const (
	codeAuthRequired = "auth_required"
	codeAuthInvalid  = "auth_invalid"
	codeRateLimited  = "rate_limited"
)

const (
	authTTL       = 5 * time.Minute
	accessTTL     = 5 * time.Minute
	defaultRate   = 10
	defaultBurst  = 60
	maxGateKeys   = 10000
	checkTimeout  = 30 * time.Second
	invalidReason = "GitHub rejected the token; sign in again with a valid one"
)

// Every new token costs a `gh` process before anything is known about it, so
// these are limited for all callers together.
const (
	newTokenRate, newTokenBurst = 5, 30
	newTokenConcurrency         = 8
)

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	// Avatars, and images in GitHub-rendered descriptions and comments, are remote.
	"img-src 'self' data: https:; " +
	"font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]{10,512}$`)

type login struct {
	name string
	at   time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

// take removes one token from a bucket refilled at rate up to burst.
func (b *bucket) take(rate float64, burst int, now time.Time) bool {
	b.tokens = min(float64(burst), b.tokens+now.Sub(b.at).Seconds()*rate)
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// gate is the hosted-mode middleware. All its maps are keyed by token hashes.
type gate struct {
	h       Hosted
	version string

	mu      sync.Mutex
	logins  map[string]login     // token hash
	access  map[string]time.Time // token hash + repo
	buckets map[string]*bucket   // token hash
	fresh   bucket               // shared by not yet verified tokens
	checks  chan struct{}
}

func newGate(h Hosted, version string) *gate {
	if h.Rate <= 0 {
		h.Rate = defaultRate
	}
	if h.Burst <= 0 {
		h.Burst = defaultBurst
	}
	return &gate{
		h: h, version: version,
		logins: map[string]login{}, access: map[string]time.Time{}, buckets: map[string]*bucket{},
		checks: make(chan struct{}, newTokenConcurrency),
	}
}

func (g *gate) handler(port int, next http.Handler) http.Handler {
	guarded := guardWith(guardRules{
		host:    func(h string) bool { return g.allowedHost(h, port) },
		cors:    func(o string) bool { return g.h.PublicURL == nil && allowedOrigins[o] },
		same:    g.sameOrigin,
		headers: "Authorization, Content-Type, " + requestHeader,
	}, g.authenticate(next))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", contentSecurityPolicy)
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("X-Frame-Options", "DENY")
		if isAPI(r) {
			hd.Set("Cache-Control", "no-store")
		}
		guarded.ServeHTTP(w, r)
	})
}

func isAPI(r *http.Request) bool {
	return r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
}

// allowedHost accepts the public URL's host, and loopback names on the listen
// port (health checks from the same machine).
func (g *gate) allowedHost(host string, port int) bool {
	if u := g.h.PublicURL; u != nil && canonicalHost(host, u.Scheme) == canonicalHost(u.Host, u.Scheme) {
		return true
	}
	return allowedHost(host, port, "")
}

// canonicalHost lowercases a host and drops the scheme's default port.
func canonicalHost(host, scheme string) string {
	host = strings.ToLower(host)
	h, p, err := net.SplitHostPort(host)
	if err != nil || (scheme == "https" && p != "443") || (scheme == "http" && p != "80") {
		return host
	}
	if strings.Contains(h, ":") {
		return "[" + h + "]"
	}
	return h
}

func (g *gate) sameOrigin(origin, host string) bool {
	if u := g.h.PublicURL; u != nil {
		o, err := url.Parse(origin)
		if err == nil && o.Scheme == u.Scheme && o.Path == "" && o.RawQuery == "" &&
			canonicalHost(o.Host, o.Scheme) == canonicalHost(u.Host, u.Scheme) {
			return true
		}
	}
	return allowedHost(host, 0, "") && sameOrigin(origin, host)
}

func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// authenticate requires a valid token on every API request, checks access to
// the repository named in the query and keeps the token in the context.
func (g *gate) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAPI(r) {
			next.ServeHTTP(w, r) // the embedded frontend is public
			return
		}
		token, ok := bearer(r)
		if !ok {
			if r.Method == http.MethodGet && r.URL.Path == "/api/config" {
				writeJSON(w, http.StatusOK, map[string]any{"hosted": true, "authRequired": true, "version": g.version})
				return
			}
			writeCodedErr(w, http.StatusUnauthorized, codeAuthRequired, "a GitHub personal access token is required")
			return
		}
		if !tokenRe.MatchString(token) {
			writeCodedErr(w, http.StatusUnauthorized, codeAuthInvalid, invalidReason)
			return
		}
		hash := auth.Hash(token)
		name, err := g.login(r.Context(), token, hash)
		if err != nil {
			g.fail(w, hash, err)
			return
		}
		if !g.allow(hash) {
			g.fail(w, hash, errTooMany)
			return
		}
		r = r.WithContext(auth.WithCaller(r.Context(), token, name))
		rw := &rejectWriter{ResponseWriter: w, ctx: r.Context(), invalid: func() bool { return g.tokenInvalid(r.Context(), token, hash) }}
		if repo := r.URL.Query().Get("repo"); session.ValidRepo(repo) && !g.canRead(rw, r, repo) {
			return
		}
		next.ServeHTTP(rw, r)
	})
}

var errTooMany = &github.StatusError{Code: http.StatusTooManyRequests, Msg: "too many requests; slow down"}

func (g *gate) fail(w http.ResponseWriter, hash string, err error) {
	var se *github.StatusError
	switch {
	case !errors.As(err, &se):
		writeErr(w, http.StatusBadGateway, "could not reach GitHub")
	case se.Code == http.StatusUnauthorized:
		g.forget(hash)
		writeCodedErr(w, se.Code, codeAuthInvalid, invalidReason)
	case se.Code == http.StatusTooManyRequests:
		w.Header().Set("Retry-After", "5")
		writeCodedErr(w, se.Code, codeRateLimited, se.Msg)
	default:
		writeErr(w, se.Code, se.Msg)
	}
}

// login returns the token's GitHub login, asking GitHub at most every authTTL.
func (g *gate) login(ctx context.Context, token, hash string) (string, error) {
	now := time.Now()
	g.mu.Lock()
	l, ok := g.logins[hash]
	if ok && now.Sub(l.at) < authTTL {
		g.mu.Unlock()
		return l.name, nil
	}
	// A token verified before does not compete with unknown ones, so that a
	// flood of made-up tokens cannot lock existing users out.
	allowed := ok || g.fresh.take(newTokenRate, newTokenBurst, now)
	g.mu.Unlock()
	if !allowed {
		return "", errTooMany
	}
	cctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	select {
	case g.checks <- struct{}{}:
		defer func() { <-g.checks }()
	case <-cctx.Done():
		return "", errTooMany
	}
	name, err := g.h.Authenticate(auth.WithCaller(cctx, token, ""))
	if err != nil {
		return "", err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.logins) >= maxGateKeys {
		clear(g.logins)
	}
	g.logins[hash] = login{name: name, at: time.Now()}
	return name, nil
}

func (g *gate) allow(hash string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	b := g.buckets[hash]
	if b == nil {
		if len(g.buckets) >= maxGateKeys {
			clear(g.buckets)
		}
		b = &bucket{tokens: float64(g.h.Burst), at: now}
		g.buckets[hash] = b
	}
	return b.take(g.h.Rate, g.h.Burst, now)
}

// forget drops everything known about a token.
func (g *gate) forget(hash string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.logins, hash)
	for k := range g.access {
		if strings.HasPrefix(k, hash) {
			delete(g.access, k)
		}
	}
}

// canRead verifies, with the caller's token, that the caller can read repo. It
// has answered the request itself when it returns false.
func (g *gate) canRead(w http.ResponseWriter, r *http.Request, repo string) bool {
	hash := auth.Owner(r.Context())
	key := hash + "\x00" + strings.ToLower(repo)
	g.mu.Lock()
	at, ok := g.access[key]
	g.mu.Unlock()
	if ok && time.Since(at) < accessTTL {
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
	defer cancel()
	if err := g.h.CanRead(ctx, repo); err != nil {
		g.fail(w, hash, err)
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.access) >= maxGateKeys {
		clear(g.access)
	}
	g.access[key] = time.Now()
	return true
}

// tokenInvalid asks GitHub again whether it still accepts the token.
func (g *gate) tokenInvalid(ctx context.Context, token, hash string) bool {
	g.forget(hash)
	_, err := g.login(ctx, token, hash)
	var se *github.StatusError
	return errors.As(err, &se) && se.Code == http.StatusUnauthorized
}

const refusedReason = "GitHub refused this request for your token: it may lack a permission, or an organisation may require SSO authorisation"

// rejectWriter enforces the frontend's contract, which signs the user out on any
// 401: an error is answered 401 auth_invalid only when GitHub, asked again,
// rejects the token itself. Any other refusal that would read as 401 becomes 403.
type rejectWriter struct {
	http.ResponseWriter
	ctx      context.Context
	invalid  func() bool
	replaced bool
}

func (w *rejectWriter) WriteHeader(code int) {
	suspect := code == http.StatusUnauthorized || (code >= 400 && code != http.StatusTooManyRequests && auth.Rejected(w.ctx))
	switch {
	case suspect && w.invalid():
		w.replaced = true
		writeCodedErr(w.ResponseWriter, http.StatusUnauthorized, codeAuthInvalid, invalidReason)
	case code == http.StatusUnauthorized:
		w.replaced = true
		writeErr(w.ResponseWriter, http.StatusForbidden, refusedReason)
	default:
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *rejectWriter) Write(b []byte) (int, error) {
	if w.replaced {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}
