package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeout bounds one run.
const DefaultTimeout = 3 * time.Minute

// Settings are the user's choices. They come from the "ai" object of
// <config dir>/breview/config.json and from environment variables, which win:
//
//	{"ai": {"provider": "claude", "claudeCmd": "/path/to/claude", "codexCmd": "",
//	        "claudeModel": "sonnet", "codexModel": "", "timeoutSeconds": 180}}
//
//	BREVIEW_AI_PROVIDER, BREVIEW_AI_CLAUDE_CMD, BREVIEW_AI_CODEX_CMD,
//	BREVIEW_AI_CLAUDE_MODEL, BREVIEW_AI_CODEX_MODEL, BREVIEW_AI_TIMEOUT (seconds or a Go duration)
//
// They cannot be changed through the HTTP API.
type Settings struct {
	Provider string            // preferred provider id, "" = first available
	Cmd      map[string]string // provider id -> executable (name on PATH or a path)
	Model    map[string]string // provider id -> model name passed to the CLI
	Timeout  time.Duration
}

type fileSettings struct {
	AI struct {
		Provider       string `json:"provider"`
		ClaudeCmd      string `json:"claudeCmd"`
		CodexCmd       string `json:"codexCmd"`
		ClaudeModel    string `json:"claudeModel"`
		CodexModel     string `json:"codexModel"`
		TimeoutSeconds int    `json:"timeoutSeconds"`
	} `json:"ai"`
}

// LoadSettings reads configDir/config.json (if any) and the environment.
func LoadSettings(configDir string, getenv func(string) string) Settings {
	var f fileSettings
	if configDir != "" {
		if data, err := os.ReadFile(filepath.Join(configDir, "config.json")); err == nil {
			_ = json.Unmarshal(data, &f)
		}
	}
	pick := func(env, file string) string {
		if v := strings.TrimSpace(getenv(env)); v != "" {
			return v
		}
		return strings.TrimSpace(file)
	}
	s := Settings{
		Provider: strings.ToLower(pick("BREVIEW_AI_PROVIDER", f.AI.Provider)),
		Cmd:      map[string]string{Claude: pick("BREVIEW_AI_CLAUDE_CMD", f.AI.ClaudeCmd), Codex: pick("BREVIEW_AI_CODEX_CMD", f.AI.CodexCmd)},
		Model:    map[string]string{Claude: pick("BREVIEW_AI_CLAUDE_MODEL", f.AI.ClaudeModel), Codex: pick("BREVIEW_AI_CODEX_MODEL", f.AI.CodexModel)},
		Timeout:  DefaultTimeout,
	}
	if _, ok := specOf(s.Provider); !ok {
		s.Provider = ""
	}
	if f.AI.TimeoutSeconds > 0 {
		s.Timeout = time.Duration(f.AI.TimeoutSeconds) * time.Second
	}
	if v := strings.TrimSpace(getenv("BREVIEW_AI_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			s.Timeout = time.Duration(n) * time.Second
		} else if d, err := time.ParseDuration(v); err == nil && d > 0 {
			s.Timeout = d
		}
	}
	return s
}
