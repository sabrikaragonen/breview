package model

// Overall CI states of Checks.Overall.
const (
	ChecksSuccess = "success"
	ChecksFailure = "failure"
	ChecksPending = "pending"
	ChecksNeutral = "neutral"
	ChecksNone    = "none"
)

// Check is one check run or commit status on the head commit of a PR.
// Status is "completed", "in_progress", "queued", "waiting", "requested" or
// "pending"; Conclusion is empty until the check completed, then e.g.
// "success", "failure", "cancelled", "skipped", "neutral", "timed_out".
type Check struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	URL         string `json:"url"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt"`
	Workflow    string `json:"workflow,omitempty"`
	IsRequired  bool   `json:"isRequired"`
}

// Checks is the response of GET /api/checks.
type Checks struct {
	Overall        string  `json:"overall"` // success | failure | pending | neutral | none
	Checks         []Check `json:"checks"`
	Mergeable      string  `json:"mergeable,omitempty"`
	ReviewDecision string  `json:"reviewDecision,omitempty"`
}
