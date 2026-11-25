package model

// Validation severities.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Issue is one finding of `bruin validate`. NodeID is the asset it belongs to,
// or nil for a pipeline-level issue. IsNew is true when the issue is present on
// the head side but not on the base side (matched by rule + asset + message).
type Issue struct {
	Severity string  `json:"severity"` // error | warning
	Rule     string  `json:"rule"`
	Message  string  `json:"message"`
	NodeID   *string `json:"nodeId"`
	Path     string  `json:"path,omitempty"`
	IsNew    bool    `json:"isNew"`
}

// PipelineValidation is the validation result of one touched pipeline.
type PipelineValidation struct {
	PipelineID string `json:"pipelineId"`
	RanMs      int64  `json:"ranMs"`
	// Error is set when validating the head side failed (crash, timeout, a
	// pipeline that cannot be loaded). Issues is empty then.
	Error string `json:"error,omitempty"`
	// BaseError is set when the base side failed; issues are then all reported
	// as not new because there is nothing to compare with.
	BaseError string  `json:"baseError,omitempty"`
	Issues    []Issue `json:"issues"`
}

// Validation is the additive Review.validation field.
type Validation struct {
	Pipelines []PipelineValidation `json:"pipelines"`
}

// NodeIssues are the per-asset counts shown on the graph (Node.issues).
type NodeIssues struct {
	Errors      int `json:"errors"`
	Warnings    int `json:"warnings"`
	NewErrors   int `json:"newErrors"`
	NewWarnings int `json:"newWarnings"`
}

// ValidationSummary is Summary.validation: totals over all pipelines.
type ValidationSummary struct {
	Errors      int `json:"errors"`
	Warnings    int `json:"warnings"`
	NewErrors   int `json:"newErrors"`
	NewWarnings int `json:"newWarnings"`
}
