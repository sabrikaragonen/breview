package model

// Rendered statuses of Node.Rendered.
const (
	RenderedChanged = "changed" // both sides rendered and the queries differ
	RenderedSame    = "same"    // both sides rendered and the queries are identical
	RenderedError   = "error"   // rendering failed on at least one side
	RenderedSkipped = "skipped" // not a SQL asset (Python, ingestr, sensor, ...)
)

// Rendered is the diff of the query an asset actually runs, after Jinja
// (variables, macros, includes), computed with `bruin render` on both sides
// with fixed dates (StartDate / EndDate).
//
// Patch, Additions and Deletions describe the rendered user query (the
// "query" view). Statement is the same for the final statement bruin sends to
// the warehouse, i.e. including materialization boilerplate (MERGE / DDL).
// Status aggregates both views: "changed" when either differs.
type Rendered struct {
	Status string `json:"status"`
	// Patch is a unified diff base to head, valid for diff2html, with a diff
	// header that uses the asset path.
	Patch     string `json:"patch,omitempty"`
	Additions int    `json:"additions,omitempty"`
	Deletions int    `json:"deletions,omitempty"`
	// Statement is the diff of the final statement; omitted when it was not rendered.
	Statement *RenderedStatement `json:"statement,omitempty"`
	Error     *RenderError       `json:"error,omitempty"`
	// SourceChanged is true when the asset's own files or definition changed.
	SourceChanged bool `json:"sourceChanged"`
	// Causes lists the changed non-asset files of the pipeline that can affect
	// rendering (macros, pipeline.yml, included SQL, ...). Set for assets whose
	// source did not change.
	Causes []string `json:"causes,omitempty"`
	// Note explains a "skipped" status.
	Note      string `json:"note,omitempty"`
	StartDate string `json:"startDate,omitempty"`
	EndDate   string `json:"endDate,omitempty"`
}

// RenderedStatement is the diff of the final (materialized) statement.
type RenderedStatement struct {
	Status    string `json:"status"` // changed | same | error
	Patch     string `json:"patch,omitempty"`
	Additions int    `json:"additions,omitempty"`
	Deletions int    `json:"deletions,omitempty"`
}

// RenderError holds the render error of each side that failed.
type RenderError struct {
	Base string `json:"base,omitempty"`
	Head string `json:"head,omitempty"`
}
