package model

// Column-level review data. Everything here is additive and optional: older
// cached reviews lack it, and every field degrades to "unknown" when the bruin
// column lineage is unavailable for an asset.

// ColumnSource is an upstream column a column derives from, as reported by
// `bruin internal parse-pipeline --column-lineage`. NodeID is nil when the
// upstream table is not an asset of the reviewed graph.
type ColumnSource struct {
	NodeID *string `json:"nodeId"`
	Asset  string  `json:"asset"`
	Column string  `json:"column"`
}

// ColumnFieldChange is one changed attribute of a column.
type ColumnFieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// ColumnView is one column of an asset. For removed columns the values are the
// base side's; otherwise the head side's.
type ColumnView struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	PrimaryKey  bool     `json:"primaryKey"`
	Checks      []string `json:"checks"`
	// Status is added | removed | modified | unchanged against the base side.
	Status  string              `json:"status"`
	Changes []ColumnFieldChange `json:"changes,omitempty"`
	// Declared: present in the asset's `columns:` block.
	Declared bool `json:"declared"`
	// Produced: known output of the query (reported by lineage). Omitted when
	// lineage cannot tell.
	Produced *bool `json:"produced,omitempty"`
	// InferredType is the type bruin guessed from the query; it is a guess and
	// only set when Type is empty.
	InferredType string `json:"inferredType,omitempty"`
	// Sources are the upstream columns this column derives from.
	Sources []ColumnSource `json:"sources,omitempty"`
	// Passthrough is a heuristic: same name, one upstream source, matching
	// types. A transformation of the same name (upper(x) as x) is not detectable.
	Passthrough *bool `json:"passthrough,omitempty"`
	// RenamedFrom / RenamedTo carry a probable rename pairing (always "probable").
	RenamedFrom string `json:"renamedFrom,omitempty"`
	RenamedTo   string `json:"renamedTo,omitempty"`
}

// ColumnAffected is a downstream asset that references a changed column.
type ColumnAffected struct {
	NodeID  string   `json:"nodeId"`
	Columns []string `json:"columns"`
	Direct  bool     `json:"direct"`
}

// ColumnImpact is a removed, renamed or type-changed column of a changed asset
// together with the downstream assets found to use it.
type ColumnImpact struct {
	NodeID string `json:"nodeId"`
	Column string `json:"column"`
	Change string `json:"change"` // removed | type-changed | renamed
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Probable is set for renames, which are inferred from identical sources.
	Probable bool             `json:"probable,omitempty"`
	Affected []ColumnAffected `json:"affected"`
	// Unverified lists downstream assets whose column lineage is unavailable
	// (Python, ingestr, unparsable SQL): they may use the column, we cannot tell.
	Unverified []string `json:"unverified,omitempty"`
}

// BreakingReason says which changed upstream column an asset uses.
type BreakingReason struct {
	FromNodeID string `json:"fromNodeId"`
	Column     string `json:"column"`
	Change     string `json:"change"`
}

// Breaking is set on assets that use a changed column.
type Breaking struct {
	Reasons []BreakingReason `json:"reasons"`
}

// DocIssue is an advisory documentation finding on a column.
type DocIssue struct {
	Column     string `json:"column"`
	Kind       string `json:"kind"`     // undeclared | missing-description | missing-type
	Severity   string `json:"severity"` // warning | info
	Reason     string `json:"reason"`
	Suggestion string `json:"suggestion,omitempty"`
	// SuggestedType is a type guess (only for kind missing-type / undeclared).
	SuggestedType string `json:"suggestedType,omitempty"`
}

// Impact levels of an impacted asset.
const (
	ImpactColumn       = "column"
	ImpactNoneDetected = "none-detected"
	ImpactUnknown      = "unknown"
)

// ColumnLineageInfo says whether column lineage was available for the review.
type ColumnLineageInfo struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}
