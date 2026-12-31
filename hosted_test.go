package main

import (
	"context"
	"encoding/base64"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/server"
)

const testToken = "ghp_TESTTOKENTESTTOKEN123456"

// The fake tools record their arguments and environment. git fails its clone
// and echoes the credential, as a worst case for error messages.
const fakeGH = `#!/bin/sh
echo "gh $*" >> "$FAKE_LOG.argv"
env >> "$FAKE_LOG.env.gh"
case "$*" in
  "api user") echo '{"login":"alice"}' ;;
  "api repos/acme/data") echo '{"id":42,"full_name":"acme/data"}' ;;
  "api repos/acme/data/commits?per_page=1") echo '[]' ;;
  "api repos/acme/data/pulls/1") echo '{"number":1,"state":"open","head":{"sha":"1111111","ref":"f"},"base":{"sha":"2222222","ref":"main"}}' ;;
  *) echo "gh: Not Found (HTTP 404)" >&2; exit 1 ;;
esac
`

const fakeGit = `#!/bin/sh
echo "git $*" >> "$FAKE_LOG.argv"
env >> "$FAKE_LOG.env.git"
echo "fatal: unable to access: $GH_TOKEN $GIT_CONFIG_VALUE_4" >&2
exit 128
`

func TestHostedTokenOnlyTravelsInEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	bin, logs, cacheBase := t.TempDir(), t.TempDir(), t.TempDir()
	log := filepath.Join(logs, "log")
	// FAKE_LOG is not passed through in hosted mode, so it is baked in.
	for name, script := range map[string]string{"gh": fakeGH, "git": fakeGit} {
		script = strings.Replace(script, "\n", "\nFAKE_LOG='"+log+"'\n", 1)
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(appdirs.EnvCacheDir, cacheBase)
	t.Setenv("GH_TOKEN", "ghp_HOSTMACHINETOKEN")
	t.Setenv("SERVER_SECRET", "do-not-pass-on")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg, err := loadHostedSettings(hostedFlags{host: "127.0.0.1", port: 7878}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var serverLog strings.Builder
	opts, cleanup, err := hostedOptions(ctx, cfg, func(f string, _ ...any) { serverLog.WriteString(f) })
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	h := server.New(opts)
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil)
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	review := get("/api/review?repo=acme/data&number=1")
	if review.Code != http.StatusBadGateway || !strings.Contains(review.Body.String(), "[redacted]") {
		t.Fatalf("review: %d %s", review.Code, review.Body)
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + testToken))
	secrets := []string{testToken, basic}
	clean := func(what, s string) {
		t.Helper()
		for _, secret := range secrets {
			if strings.Contains(s, secret) {
				t.Errorf("the token appears in %s: %s", what, s)
			}
		}
	}
	clean("the error body", review.Body.String())
	clean("the status", get("/api/status?repo=acme/data&number=1").Body.String())
	clean("the server log", serverLog.String())
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	argv := read(log + ".argv")
	clean("argv", argv)
	if !strings.Contains(argv, "clone --quiet -- https://github.com/acme/data.git") {
		t.Errorf("argv: %s", argv)
	}
	ghEnv, gitEnv := read(log+".env.gh"), read(log+".env.git")
	if !strings.Contains(ghEnv, "GH_TOKEN="+testToken+"\n") || !strings.Contains(ghEnv, "GH_CONFIG_DIR=") {
		t.Errorf("gh env lacks the token or config dir")
	}
	for _, want := range []string{
		"GIT_CONFIG_KEY_4=http.https://github.com/.extraheader", "GIT_CONFIG_VALUE_4=AUTHORIZATION: basic " + basic,
		"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_KEY_1=core.symlinks",
	} {
		if !strings.Contains(gitEnv, want) {
			t.Errorf("git env lacks %q", want)
		}
	}
	for _, env := range []string{ghEnv, gitEnv} {
		for _, leak := range []string{"ghp_HOSTMACHINETOKEN", "do-not-pass-on", "HOME=" + os.Getenv("HOME") + "\n"} {
			if strings.Contains(env, leak) {
				t.Errorf("the host's %q reached a subprocess", leak)
			}
		}
	}
	// Nothing on disk holds the token.
	_ = filepath.WalkDir(cacheBase, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			clean(p, read(p))
		}
		return nil
	})
}

func TestHostedSettings(t *testing.T) {
	env := map[string]string{"PORT": "9000", "BREVIEW_MAX_REVIEWS": "7"}
	get := func(k string) string { return env[k] }
	if _, err := loadHostedSettings(hostedFlags{host: "0.0.0.0", port: 7878}, get); err == nil || !strings.Contains(err.Error(), "--public-url") {
		t.Errorf("non-loopback without a public URL: %v", err)
	}
	s, err := loadHostedSettings(hostedFlags{host: "0.0.0.0", port: 7878, publicURL: "https://b.example.com/"}, get)
	if err != nil || s.port != 9000 || s.maxReviews != 7 || s.publicURL.Host != "b.example.com" {
		t.Errorf("%+v %v", s, err)
	}
	if s, _ := loadHostedSettings(hostedFlags{host: "127.0.0.1", port: 1234, portSet: true}, get); s.port != 1234 {
		t.Errorf("--port must win over PORT: %d", s.port)
	}
	for _, bad := range []hostedFlags{
		{host: "0.0.0.0", publicURL: "b.example.com"},
		{host: "0.0.0.0", publicURL: "https://b.example.com/sub"},
	} {
		if _, err := loadHostedSettings(bad, get); err == nil {
			t.Errorf("accepted %q", bad.publicURL)
		}
	}
}
