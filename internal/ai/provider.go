// Package ai summarises a review with an agent CLI the reviewer already has
// installed and is logged into (Claude Code or Codex). breview never talks to a
// model API itself and holds no key: it starts the CLI in an empty temporary
// directory with every tool and every project or user customisation switched
// off, sends the prompt on stdin and reads the machine-readable output.
package ai

import (
	"encoding/json"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Provider ids.
const (
	Claude = "claude"
	Codex  = "codex"
)

// Spec describes one supported CLI.
type Spec struct {
	ID      string
	Name    string
	Command string // looked up on PATH unless overridden in the settings
}

// Specs lists the supported providers, in the order they are preferred.
var Specs = []Spec{
	{ID: Claude, Name: "Claude Code", Command: "claude"},
	{ID: Codex, Name: "Codex", Command: "codex"},
}

func specOf(id string) (Spec, bool) {
	for _, s := range Specs {
		if s.ID == id {
			return s, true
		}
	}
	return Spec{}, false
}

const claudeRole = "You are a careful assistant that summarises code review material and replies only in the requested format. You have no tools."

// Args returns the command line (without the executable) that runs provider id
// non-interactively on a prompt read from stdin, with no tool use, no file
// access beyond an empty working directory dir, and no project or user
// instructions. model is optional.
//
// claude -p: --tools "" removes every built-in tool (the --disallowedTools list
// repeats the dangerous ones as a second line of defence), --safe-mode turns off
// CLAUDE.md files, hooks, skills, plugins and MCP, --strict-mcp-config ignores any
// MCP configuration, --permission-mode dontAsk plus --permission-prompts none
// deny anything that would still ask, --no-session-persistence leaves no
// session on disk. The default system prompt (which describes a coding agent
// with tools) is replaced. There is no --max-turns in the installed version: with
// no tools a run is a single turn anyway.
//
// codex exec: the read-only sandbox with approvals set to never, an ephemeral
// session, the user's config, rules and project docs ignored, and the shell,
// code-mode, apps, plugins, memories, hooks and multi-agent features disabled.
// Codex cannot be made completely tool-less, so these are layers: with them the
// model has no working way to run anything and nothing it could run may write.
func Args(id, model, dir string) []string {
	switch id {
	case Claude:
		a := []string{
			"-p",
			"--output-format", "stream-json", "--include-partial-messages", "--verbose",
			"--tools", "",
			"--disallowedTools", "Bash,Edit,Write,Read,Glob,Grep,WebFetch,WebSearch,Task,NotebookEdit",
			"--safe-mode", "--strict-mcp-config", "--disable-slash-commands",
			"--permission-mode", "dontAsk", "--permission-prompts", "none",
			"--no-session-persistence",
			"--system-prompt", claudeRole,
		}
		if model != "" {
			a = append(a, "--model", model)
		}
		return a
	case Codex:
		a := []string{
			"exec", "--json",
			"--sandbox", "read-only", "--skip-git-repo-check", "--ephemeral",
			"--ignore-user-config", "--ignore-rules",
			"-C", dir,
			"-c", `approval_policy="never"`,
			"-c", "project_doc_max_bytes=0",
			"-c", `web_search="disabled"`,
		}
		for _, f := range []string{"shell_tool", "unified_exec", "code_mode_host", "apps", "plugins", "memories", "hooks", "multi_agent", "computer_use", "browser_use", "goals", "skill_search"} {
			a = append(a, "--disable", f)
		}
		if model != "" {
			a = append(a, "-m", model)
		}
		return append(a, "-") // the prompt is read from stdin
	}
	return nil
}

// stream accumulates the machine-readable output of a CLI. It is not safe for
// concurrent use: the job guards it.
type stream struct {
	id      string
	partial strings.Builder // claude: text deltas so far
	last    string          // the latest complete assistant message
	final   string          // claude: the result event's text
	failure string
	usage   *model.AIUsage
	done    bool
}

func newStream(id string) *stream { return &stream{id: id} }

type claudeEvent struct {
	Type  string `json:"type"`
	Event struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
	} `json:"event"`
	Message struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
	Subtype string  `json:"subtype"`
	Result  string  `json:"result"`
	IsError bool    `json:"is_error"`
	Cost    float64 `json:"total_cost_usd"`
	Usage   struct {
		In      int `json:"input_tokens"`
		Out     int `json:"output_tokens"`
		Created int `json:"cache_creation_input_tokens"`
		Read    int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

type codexEvent struct {
	Type string `json:"type"`
	Item struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Message string `json:"message"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage struct {
		In     int `json:"input_tokens"`
		Cached int `json:"cached_input_tokens"`
		Out    int `json:"output_tokens"`
	} `json:"usage"`
}

// feed consumes one line of the CLI's stdout. Lines that are not JSON are ignored.
func (s *stream) feed(line []byte) {
	if len(line) == 0 || line[0] != '{' {
		return
	}
	switch s.id {
	case Claude:
		s.feedClaude(line)
	case Codex:
		s.feedCodex(line)
	}
}

func (s *stream) feedClaude(line []byte) {
	var e claudeEvent
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Type {
	case "stream_event":
		if e.Event.Type == "content_block_delta" && e.Event.Delta.Type == "text_delta" {
			s.partial.WriteString(e.Event.Delta.Text)
		}
	case "assistant":
		var b strings.Builder
		for _, c := range e.Message.Content {
			if c.Type == "text" {
				b.WriteString(c.Text)
			}
		}
		if b.Len() > 0 {
			s.last = b.String()
		}
	case "result":
		s.done = true
		s.final = e.Result
		u := &model.AIUsage{InputTokens: e.Usage.In + e.Usage.Created, CachedTokens: e.Usage.Read, OutputTokens: e.Usage.Out, CostUSD: e.Cost}
		s.usage = u
		if e.IsError || (e.Subtype != "" && e.Subtype != "success") {
			s.failure = firstNonEmpty(e.Result, "the run ended with "+e.Subtype)
		}
	}
}

func (s *stream) feedCodex(line []byte) {
	var e codexEvent
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Type {
	case "item.completed":
		if e.Item.Type == "agent_message" && e.Item.Text != "" {
			s.last = e.Item.Text
		}
	case "turn.completed":
		s.done = true
		s.usage = &model.AIUsage{InputTokens: e.Usage.In, CachedTokens: e.Usage.Cached, OutputTokens: e.Usage.Out}
	case "turn.failed":
		s.failure = firstNonEmpty(e.Error.Message, e.Message, "the turn failed")
	case "error":
		if s.failure == "" {
			s.failure = e.Message // only fatal when no answer follows; see Final
		}
	}
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// Partial is the text received so far.
func (s *stream) Partial() string {
	if s.last != "" && s.partial.Len() == 0 {
		return s.last
	}
	if s.partial.Len() > 0 && !s.done {
		return s.partial.String()
	}
	return firstNonEmpty(s.final, s.last, s.partial.String())
}

// Final returns the complete answer, the usage and a failure message ("" when
// the run succeeded).
func (s *stream) Final() (text string, usage *model.AIUsage, failure string) {
	text = firstNonEmpty(s.final, s.last, s.partial.String())
	if s.id == Codex {
		text = s.last
	}
	// a codex "error" event that was followed by a normal turn is not fatal
	if s.failure != "" && (s.id == Claude || text == "") {
		return text, s.usage, s.failure
	}
	return text, s.usage, ""
}

// PartialText extracts what to show while a JSON answer is still arriving: the
// overview written so far, or the text itself when the model is not writing JSON.
func PartialText(partial string) string {
	t := strings.TrimSpace(partial)
	t = strings.TrimPrefix(t, "```json")
	t = strings.TrimPrefix(t, "```")
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "{") {
		return partial
	}
	i := strings.Index(t, `"overview"`)
	if i < 0 {
		return ""
	}
	rest := t[i+len(`"overview"`):]
	j := strings.Index(rest, `"`)
	if j < 0 || strings.TrimSpace(rest[:j]) != ":" {
		return ""
	}
	var b strings.Builder
	rs := []rune(rest[j+1:])
	for k := 0; k < len(rs); k++ {
		switch c := rs[k]; c {
		case '"':
			return b.String()
		case '\\':
			if k+1 >= len(rs) {
				return b.String()
			}
			k++
			switch rs[k] {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			case 'u':
				if k+4 < len(rs) {
					var v rune
					ok := true
					for _, h := range rs[k+1 : k+5] {
						v <<= 4
						switch {
						case h >= '0' && h <= '9':
							v |= h - '0'
						case h >= 'a' && h <= 'f':
							v |= h - 'a' + 10
						case h >= 'A' && h <= 'F':
							v |= h - 'A' + 10
						default:
							ok = false
						}
					}
					if ok {
						b.WriteRune(v)
					}
					k += 4
				} else {
					return b.String()
				}
			default:
				b.WriteRune(rs[k])
			}
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}
