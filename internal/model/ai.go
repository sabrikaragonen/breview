package model

// AI summary API types (see package internal/ai). All fields are additive; the
// frontend treats every optional field as possibly missing.

// AI job states.
const (
	AIStateNone      = "none" // lookup only: nothing running and nothing cached
	AIStateRunning   = "running"
	AIStateDone      = "done"
	AIStateError     = "error"
	AIStateCancelled = "cancelled"
)

// AI summary scopes.
const (
	AIScopePR   = "pr"
	AIScopeNode = "node"
)

// AIProvider is one agent CLI breview can drive.
type AIProvider struct {
	ID        string `json:"id"`   // "claude" | "codex"
	Name      string `json:"name"` // "Claude Code" | "Codex"
	Command   string `json:"command"`
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
}

// AIProviders is the response of GET /api/ai/providers.
type AIProviders struct {
	Providers []AIProvider `json:"providers"`
	// Default is the provider to preselect ("" when none is available).
	Default string `json:"default"`
}

// AIRisk is one risk the model sees; NodeIDs are validated against the review.
type AIRisk struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	NodeIDs []string `json:"nodeIds"`
}

// AIStep is one stop of the suggested review order.
type AIStep struct {
	NodeID string `json:"nodeId"`
	Why    string `json:"why"`
}

// AIQuestion is an open question for the author.
type AIQuestion struct {
	Text   string `json:"text"`
	NodeID string `json:"nodeId,omitempty"`
}

// AIUsage is what the CLI reported about the run, when it reports anything.
type AIUsage struct {
	InputTokens  int     `json:"inputTokens,omitempty"`
	OutputTokens int     `json:"outputTokens,omitempty"`
	CachedTokens int     `json:"cachedTokens,omitempty"`
	CostUSD      float64 `json:"costUsd,omitempty"`
}

// AISummary is the parsed model answer plus how it was made. When the model's
// output could not be parsed as the expected JSON, Raw holds its text (shown as
// markdown) and the structured fields are empty.
type AISummary struct {
	Overview    string            `json:"overview"`
	RiskLevel   string            `json:"riskLevel"` // low | medium | high | "" (unknown)
	Risks       []AIRisk          `json:"risks"`
	ReviewOrder []AIStep          `json:"reviewOrder"`
	Questions   []AIQuestion      `json:"questions"`
	PerNode     map[string]string `json:"perNode,omitempty"`
	Omitted     []string          `json:"omitted"`
	Raw         string            `json:"raw,omitempty"`

	Scope       string   `json:"scope"`
	NodeID      string   `json:"nodeId,omitempty"`
	Provider    string   `json:"provider"`
	Model       string   `json:"model,omitempty"`
	HeadSha     string   `json:"headSha"`
	GeneratedAt string   `json:"generatedAt"` // RFC 3339
	DurationMs  int64    `json:"durationMs"`
	Usage       *AIUsage `json:"usage,omitempty"`
	Cached      bool     `json:"cached,omitempty"`
}

// AIJob is the response of POST/GET /api/ai/summary.
type AIJob struct {
	JobID     string     `json:"jobId,omitempty"`
	State     string     `json:"state"`
	Provider  string     `json:"provider"`
	Scope     string     `json:"scope"`
	NodeID    string     `json:"nodeId,omitempty"`
	StartedAt string     `json:"startedAt,omitempty"` // RFC 3339
	Partial   string     `json:"partial,omitempty"`
	Result    *AISummary `json:"result,omitempty"`
	Error     string     `json:"error,omitempty"`
}
