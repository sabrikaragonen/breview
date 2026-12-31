// Package auth carries a hosted-mode caller's GitHub token through a request
// and builds the environment of every subprocess breview starts.
//
// In local mode (the default) nothing here changes anything: subprocesses
// inherit the server's environment and the machine's gh / git logins.
//
// In hosted mode (see EnableHosted) subprocesses get an allow-listed
// environment, the caller's token travels to gh and git in environment
// variables only, and the host's own credentials are unreachable.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Hosted is the process-wide hosted-mode configuration.
type Hosted struct {
	// Home is an empty directory used as HOME and GH_CONFIG_DIR of gh and git,
	// so that no credential of the host is found.
	Home string
	// Timeout bounds one gh, git or bruin subprocess; CloneTimeout one clone.
	Timeout, CloneTimeout time.Duration
	// GitProtocols is GIT_ALLOW_PROTOCOL; "https" when empty. Tests add "file".
	GitProtocols string
}

var hosted atomic.Pointer[Hosted]

// EnableHosted switches the process to hosted mode. The returned function
// restores the previous mode (for tests).
func EnableHosted(c Hosted) (restore func()) {
	if c.Timeout <= 0 {
		c.Timeout = 2 * time.Minute
	}
	if c.CloneTimeout <= 0 {
		c.CloneTimeout = 15 * time.Minute
	}
	if c.GitProtocols == "" {
		c.GitProtocols = "https"
	}
	old := hosted.Swap(&c)
	return func() { hosted.Store(old) }
}

// IsHosted reports whether the process is in hosted mode.
func IsHosted() bool { return hosted.Load() != nil }

type ctxKey struct{}

type caller struct {
	token, login string
	rejected     atomic.Bool
}

// WithCaller attaches the caller's token and GitHub login to ctx.
func WithCaller(ctx context.Context, token, login string) context.Context {
	return context.WithValue(ctx, ctxKey{}, &caller{token: token, login: login})
}

func from(ctx context.Context) *caller {
	c, _ := ctx.Value(ctxKey{}).(*caller)
	return c
}

// Token returns the caller's token, "" without one.
func Token(ctx context.Context) string {
	if c := from(ctx); c != nil {
		return c.token
	}
	return ""
}

// Login returns the caller's GitHub login, "" when unknown.
func Login(ctx context.Context) string {
	if c := from(ctx); c != nil {
		return c.login
	}
	return ""
}

// Hash identifies a token without holding it: the hex SHA-256.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Owner is the Hash of the caller's token, "" without one (local mode). Every
// per-user cache is keyed by it.
func Owner(ctx context.Context) string {
	if t := Token(ctx); t != "" {
		return Hash(t)
	}
	return ""
}

// Carry returns base with the caller of from, for work that outlives a request.
func Carry(base, caller context.Context) context.Context {
	if c := from(caller); c != nil {
		return context.WithValue(base, ctxKey{}, c)
	}
	return base
}

// Rejected reports whether a subprocess run for this caller found that GitHub
// no longer accepts the token.
func Rejected(ctx context.Context) bool {
	c := from(ctx)
	return c != nil && c.rejected.Load()
}

var rejectedRe = regexp.MustCompile(`(?i)HTTP 401|bad credentials|authentication failed for|invalid username or password|could not read (username|password)`)

// IsRejection reports whether a gh or git error output says the token is invalid.
func IsRejection(stderr string) bool { return rejectedRe.MatchString(stderr) }

// Note records a failed subprocess's stderr, see Rejected.
func Note(ctx context.Context, stderr string) {
	if c := from(ctx); c != nil && IsRejection(stderr) {
		c.rejected.Store(true)
	}
}

// Redact removes the caller's token, in every form it is handed to a
// subprocess, from s.
func Redact(ctx context.Context, s string) string {
	t := Token(ctx)
	if t == "" {
		return s
	}
	return strings.NewReplacer(t, "[redacted]", basic(t), "[redacted]").Replace(s)
}

func basic(token string) string {
	return base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
}

// Tool is the kind of subprocess, which decides its environment and timeout.
type Tool int

// The kinds of subprocess.
const (
	Gh Tool = iota
	Git
	GitClone
	Bruin
)

// Command is exec.CommandContext with the environment and timeout of tool. In
// local mode it is exactly exec.CommandContext (Env stays nil). The caller must
// call cancel once the command finished.
func Command(ctx context.Context, tool Tool, name string, args ...string) (*exec.Cmd, context.CancelFunc) {
	h := hosted.Load()
	if h == nil {
		return exec.CommandContext(ctx, name, args...), func() {}
	}
	d := h.Timeout
	if tool == GitClone {
		d = h.CloneTimeout
	}
	tctx, cancel := context.WithTimeout(ctx, d)
	cmd := exec.CommandContext(tctx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = environ(h, tool, Token(ctx))
	return cmd, cancel
}

// passThrough are the only variables of the server's environment that reach a
// subprocess in hosted mode.
var passThrough = []string{
	"PATH", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL", "LC_CTYPE", "TZ",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "SystemRoot",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
}

func environ(h *Hosted, tool Tool, token string) []string {
	var env []string
	for _, k := range passThrough {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	if tool == Bruin {
		// No token and no credential setting. HOME is kept: bruin installs its
		// SQL parser under it.
		return append(env, "HOME="+os.Getenv("HOME"), "TELEMETRY_OPTOUT=1")
	}
	env = append(env,
		"HOME="+h.Home, "XDG_CONFIG_HOME="+h.Home,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=", "GIT_SSH_COMMAND=false",
		"GIT_ALLOW_PROTOCOL="+h.GitProtocols,
	)
	config := [][2]string{
		{"credential.helper", ""}, // an empty value clears the helper list
		// A repository's symlinks are checked out as plain files: a link could
		// otherwise point bruin at another user's clone or a file of the host.
		{"core.symlinks", "false"},
		{"core.hooksPath", os.DevNull},
		{"core.fsmonitor", "false"},
	}
	if token != "" {
		config = append(config, [2]string{"http.https://github.com/.extraheader", "AUTHORIZATION: basic " + basic(token)})
	}
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(config)))
	for i, kv := range config {
		n := strconv.Itoa(i)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+kv[0], "GIT_CONFIG_VALUE_"+n+"="+kv[1])
	}
	if tool == Gh {
		if token == "" {
			// Never let gh look further (it would try the system keyring).
			token = "no-token"
		}
		env = append(env, "GH_TOKEN="+token, "GH_CONFIG_DIR="+h.Home, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	}
	return env
}
