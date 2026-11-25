package ai

import (
	"slices"
	"strings"
	"testing"
)

// pair reports whether flag is immediately followed by value.
func pair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func TestClaudeArgsDisableTools(t *testing.T) {
	a := Args(Claude, "", "/tmp/x")
	for _, want := range [][2]string{{"--tools", ""}, {"--permission-mode", "dontAsk"}, {"--permission-prompts", "none"}, {"--output-format", "stream-json"}} {
		if !pair(a, want[0], want[1]) {
			t.Errorf("missing %v in %q", want, a)
		}
	}
	for _, f := range []string{"-p", "--safe-mode", "--strict-mcp-config", "--no-session-persistence", "--disable-slash-commands", "--include-partial-messages"} {
		if !slices.Contains(a, f) {
			t.Errorf("missing %s", f)
		}
	}
	for i, x := range a {
		if x == "--disallowedTools" {
			for _, tool := range []string{"Bash", "Edit", "Write", "Read", "WebFetch"} {
				if !strings.Contains(a[i+1], tool) {
					t.Errorf("%s not disallowed", tool)
				}
			}
		}
		if strings.Contains(x, "dangerously") || x == "--allowedTools" || x == "--allow-dangerously-skip-permissions" || x == "--add-dir" {
			t.Errorf("forbidden flag %s", x)
		}
	}
	if slices.Contains(a, "--model") {
		t.Error("no model flag without a configured model")
	}
	if !pair(Args(Claude, "sonnet", ""), "--model", "sonnet") {
		t.Error("model not passed")
	}
}

func TestCodexArgsSandbox(t *testing.T) {
	a := Args(Codex, "", "/tmp/empty")
	for _, want := range [][2]string{{"--sandbox", "read-only"}, {"-C", "/tmp/empty"}, {"-c", `approval_policy="never"`}, {"--disable", "shell_tool"}, {"--disable", "code_mode_host"}, {"--disable", "hooks"}} {
		if !pair(a, want[0], want[1]) {
			t.Errorf("missing %v in %q", want, a)
		}
	}
	for _, f := range []string{"exec", "--json", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--skip-git-repo-check"} {
		if !slices.Contains(a, f) {
			t.Errorf("missing %s", f)
		}
	}
	if a[len(a)-1] != "-" {
		t.Errorf("prompt must come from stdin: %q", a)
	}
	for _, x := range a {
		if strings.Contains(x, "bypass") || x == "danger-full-access" || x == "workspace-write" || x == "--add-dir" || x == "--full-auto" {
			t.Errorf("forbidden flag %s", x)
		}
	}
	if b := Args(Codex, "gpt-x", "/d"); !pair(b, "-m", "gpt-x") || b[len(b)-1] != "-" {
		t.Errorf("model must precede the stdin marker: %q", b)
	}
}

func TestClaudeStream(t *testing.T) {
	s := newStream(Claude)
	lines := claudeLines(`{"overview":"Hello world"}`)
	s.feed([]byte("not json at all"))
	s.feed([]byte(lines[0]))
	s.feed([]byte(lines[1]))
	if got := PartialText(s.Partial()); got == "" && !strings.Contains(s.Partial(), "overview") {
		t.Errorf("partial = %q", s.Partial())
	}
	s.feed([]byte(lines[2]))
	s.feed([]byte(lines[3]))
	text, usage, failure := s.Final()
	if failure != "" || text != `{"overview":"Hello world"}` {
		t.Fatalf("text=%q failure=%q", text, failure)
	}
	if usage == nil || usage.OutputTokens != 20 || usage.InputTokens != 15 || usage.CachedTokens != 7 || usage.CostUSD != 0.0123 {
		t.Errorf("usage = %+v", usage)
	}
}

func TestClaudeStreamError(t *testing.T) {
	s := newStream(Claude)
	s.feed([]byte(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"Not logged in · Please run /login"}`))
	if _, _, failure := s.Final(); !strings.Contains(failure, "Not logged in") {
		t.Errorf("failure = %q", failure)
	}
}

func TestCodexStream(t *testing.T) {
	s := newStream(Codex)
	for _, l := range []string{
		`{"type":"thread.started","thread_id":"t"}`,
		`{"type":"item.completed","item":{"id":"i0","type":"error","message":"clamping hook timeout"}}`,
		`{"type":"turn.started"}`,
		`{"type":"error","message":"Reconnecting... 1/5"}`,
		`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"{\"overview\":\"ok\"}"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":9,"reasoning_output_tokens":0}}`,
	} {
		s.feed([]byte(l))
	}
	text, usage, failure := s.Final()
	if failure != "" || text != `{"overview":"ok"}` {
		t.Fatalf("text=%q failure=%q (a transient error followed by an answer is not a failure)", text, failure)
	}
	if usage == nil || usage.InputTokens != 100 || usage.CachedTokens != 40 || usage.OutputTokens != 9 {
		t.Errorf("usage = %+v", usage)
	}

	f := newStream(Codex)
	f.feed([]byte(`{"type":"turn.failed","error":{"message":"You exceeded your usage limit"}}`))
	if _, _, failure := f.Final(); !strings.Contains(failure, "usage limit") {
		t.Errorf("failure = %q", failure)
	}
}

func TestLoadSettings(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		t.Helper()
		if err := writeFile(dir+"/config.json", s); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"defaultRepo":"a/b","ai":{"provider":"codex","claudeCmd":"/opt/claude","codexModel":"m1","timeoutSeconds":90}}`)
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	s := LoadSettings(dir, get)
	if s.Provider != Codex || s.Cmd[Claude] != "/opt/claude" || s.Model[Codex] != "m1" || s.Timeout.Seconds() != 90 {
		t.Errorf("%+v", s)
	}
	env["BREVIEW_AI_PROVIDER"], env["BREVIEW_AI_CLAUDE_CMD"], env["BREVIEW_AI_TIMEOUT"] = "claude", "/env/claude", "30s"
	s = LoadSettings(dir, get)
	if s.Provider != Claude || s.Cmd[Claude] != "/env/claude" || s.Timeout.Seconds() != 30 {
		t.Errorf("env must win: %+v", s)
	}
	env = map[string]string{"BREVIEW_AI_PROVIDER": "gpt"}
	if s = LoadSettings("", get); s.Provider != "" || s.Timeout != DefaultTimeout {
		t.Errorf("unknown provider ignored, defaults: %+v", s)
	}
}
