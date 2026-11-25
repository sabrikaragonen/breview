// Package model holds the JSON contract shared between the Go backend and the web frontend.
package model

type Status string

const (
	Added     Status = "added"
	Removed   Status = "removed"
	Modified  Status = "modified"
	Unchanged Status = "unchanged"
)

type PR struct {
	Number       int    `json:"number"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	Author       string `json:"author"`
	Repo         string `json:"repo"`
	State        string `json:"state"`
	Body         string `json:"body"`
	BaseRef      string `json:"baseRef"`
	HeadRef      string `json:"headRef"`
	BaseSha      string `json:"baseSha"`
	HeadSha      string `json:"headSha"`
	MergeBaseSha string `json:"mergeBaseSha"`
}

type AssetCounts struct {
	Added    int `json:"added"`
	Removed  int `json:"removed"`
	Modified int `json:"modified"`
	Impacted int `json:"impacted"`
	// RenderedOnly counts unchanged-source assets whose rendered query changed.
	RenderedOnly int `json:"renderedOnly"`
}

type Summary struct {
	Assets       AssetCounts `json:"assets"`
	FilesChanged int         `json:"filesChanged"`
	// Validation totals (additive; omitted when validation did not run).
	Validation *ValidationSummary `json:"validation,omitempty"`
}

type Review struct {
	PR         PR         `json:"pr"`
	Summary    Summary    `json:"summary"`
	Pipelines  []Pipeline `json:"pipelines"`
	Nodes      []Node     `json:"nodes"`
	Edges      []Edge     `json:"edges"`
	OtherFiles []FileDiff `json:"otherFiles"`
	// Column-level review (additive, see columns.go).
	ColumnImpacts []ColumnImpact     `json:"columnImpacts,omitempty"`
	ColumnLineage *ColumnLineageInfo `json:"columnLineage,omitempty"`
	// Validation is the `bruin validate` result (additive; omitted when it did not run).
	Validation *Validation `json:"validation,omitempty"`
}

type ParseErrors struct {
	Base string `json:"base,omitempty"`
	Head string `json:"head,omitempty"`
}

type Pipeline struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Path           string       `json:"path"`
	Status         Status       `json:"status"`
	DefinitionFile *FileDiff    `json:"definitionFile,omitempty"`
	ParseErrors    *ParseErrors `json:"parseErrors,omitempty"`
}

type Node struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	PipelineID *string       `json:"pipelineId"`
	Type       string        `json:"type"`
	Status     Status        `json:"status"`
	Impacted   bool          `json:"impacted"`
	External   bool          `json:"external"`
	Path       string        `json:"path,omitempty"`
	Files      []FileDiff    `json:"files"`
	Changes    *AssetChanges `json:"changes,omitempty"`
	Before     *AssetInfo    `json:"before,omitempty"`
	After      *AssetInfo    `json:"after,omitempty"`
	// Column-level review (additive, see columns.go).
	Columns                 []ColumnView `json:"columns,omitempty"`
	ColumnLineage           string       `json:"columnLineage,omitempty"` // known | unknown
	Breaking                *Breaking    `json:"breaking,omitempty"`
	ImpactLevel             string       `json:"impactLevel,omitempty"`
	DocIssues               []DocIssue   `json:"docIssues,omitempty"`
	PreExistingUndocumented int          `json:"preExistingUndocumented,omitempty"`
	// Rendered is the rendered-SQL diff (additive; see Rendered).
	Rendered *Rendered `json:"rendered,omitempty"`
	// RenderedOnly marks an asset whose file did not change but whose
	// rendered query did. Its Status stays "unchanged".
	RenderedOnly bool `json:"renderedOnly,omitempty"`
	// Issues are the validation counts of this asset (additive).
	Issues *NodeIssues `json:"issues,omitempty"`
	// Fingerprint identifies what a reviewer reviews for this node; see
	// internal/review/fingerprint.go. Empty for external and unaffected nodes
	// (and in reviews cached before it existed).
	Fingerprint string `json:"fingerprint,omitempty"`
}

type AssetInfo struct {
	Description     string   `json:"description"`
	Connection      string   `json:"connection"`
	Owner           string   `json:"owner"`
	Materialization string   `json:"materialization"`
	Columns         int      `json:"columns"`
	Checks          int      `json:"checks"`
	Upstreams       []string `json:"upstreams"`
}

type FieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

type ColumnInfo struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Checks      []string `json:"checks"`
}

type ColumnChange struct {
	Name   string        `json:"name"`
	Fields []FieldChange `json:"fields"`
}

type ColumnChanges struct {
	Added    []ColumnInfo   `json:"added"`
	Removed  []ColumnInfo   `json:"removed"`
	Modified []ColumnChange `json:"modified"`
}

type CheckChanges struct {
	Added    []string `json:"added"`
	Removed  []string `json:"removed"`
	Modified []string `json:"modified"`
}

type UpstreamChanges struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

type AssetChanges struct {
	Fields       []FieldChange   `json:"fields"`
	Columns      ColumnChanges   `json:"columns"`
	CustomChecks CheckChanges    `json:"customChecks"`
	Upstreams    UpstreamChanges `json:"upstreams"`
}

type Edge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Status Status `json:"status"` // added | removed | unchanged
}

type FileDiff struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"` // added | removed | modified | renamed
	Patch     string `json:"patch"`
	Binary    bool   `json:"binary"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	// Sections splits the patch of an asset file with an embedded @bruin
	// definition block into code and definition parts. Omitted otherwise.
	Sections []DiffSection `json:"sections,omitempty"`
	// Fingerprint is a short hash of the content of the change, stable across
	// PR head commits that do not touch it (additive; see internal/review/fingerprint.go).
	Fingerprint string `json:"fingerprint,omitempty"`
	// BlobIDs is the `index a..b` line of a binary file (which has no patch);
	// input to its fingerprint, never serialised.
	BlobIDs string `json:"-"`
}

// DiffSection is the part of a FileDiff that touches either the embedded
// definition block ("definition") or the rest of the file ("code"). Patch is a
// complete unified diff for the same file with correct original line numbers.
type DiffSection struct {
	Kind      string `json:"kind"` // code | definition
	Patch     string `json:"patch"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// PRSummary is one row of the PR picker.
type PRSummary struct {
	Repo           string   `json:"repo"` // "owner/name"
	Number         int      `json:"number"`
	Title          string   `json:"title"`
	URL            string   `json:"url"`
	Author         string   `json:"author"`
	State          string   `json:"state"`
	IsDraft        bool     `json:"isDraft"`
	BaseRef        string   `json:"baseRef"`
	HeadRef        string   `json:"headRef"`
	UpdatedAt      string   `json:"updatedAt"`
	Additions      int      `json:"additions"`
	Deletions      int      `json:"deletions"`
	ChangedFiles   int      `json:"changedFiles"`
	ReviewDecision string   `json:"reviewDecision"`
	Labels         []string `json:"labels"`
}

// RepoSummary is one repository the viewer can access (GET /api/repos).
type RepoSummary struct {
	NameWithOwner    string `json:"nameWithOwner"`
	Owner            string `json:"owner"`
	Name             string `json:"name"`
	IsPrivate        bool   `json:"isPrivate"`
	IsFork           bool   `json:"isFork"`
	IsArchived       bool   `json:"isArchived"`
	Description      string `json:"description"`
	PushedAt         string `json:"pushedAt"` // ISO 8601, "" if never pushed
	OpenPRs          int    `json:"openPRs"`
	ViewerPermission string `json:"viewerPermission"`
}

// RepoList is the response of GET /api/repos.
type RepoList struct {
	Viewer    string        `json:"viewer"`
	Repos     []RepoSummary `json:"repos"`
	Truncated bool          `json:"truncated"`
	// FetchedAt is when the list was read from GitHub (RFC 3339). Stale is set
	// when an older list is served while a refresh runs in the background.
	FetchedAt string `json:"fetchedAt"`
	Stale     bool   `json:"stale,omitempty"`
	// Orgs are the logins of the organisations the viewer belongs to; used to
	// build the "all" PR search, not part of the response.
	Orgs []string `json:"-"`
}

// PRSearchResult is the response of GET /api/search/prs.
type PRSearchResult struct {
	PRs       []PRSummary `json:"prs"`
	Truncated bool        `json:"truncated"`
	Scope     string      `json:"scope"`
	// StatsIncomplete (additive, omitted when false) is set when GitHub timed
	// out computing additions/deletions/changedFiles/reviewDecision for some
	// PRs, which then show zeros/"".
	StatsIncomplete bool `json:"statsIncomplete,omitempty"`
}

// Conversation is the PR description, its timeline comments and inline review threads.
type Conversation struct {
	Description Description `json:"description"`
	Comments    []Comment   `json:"comments"`
	Threads     []Thread    `json:"threads"`
	Truncated   bool        `json:"truncated"`
}

// Description is the PR body; HTML is empty when the PR has none.
type Description struct {
	HTML      string `json:"html"`
	Author    string `json:"author"`
	CreatedAt string `json:"createdAt"`
}

// Comment kinds.
const (
	KindComment = "comment"
	KindReview  = "review"
	KindInline  = "inline"
)

// Comment is one issue comment, review summary or inline review comment.
type Comment struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Author      string `json:"author"`
	IsBot       bool   `json:"isBot"`
	AvatarURL   string `json:"avatarUrl"`
	CreatedAt   string `json:"createdAt"`
	URL         string `json:"url"`
	HTML        string `json:"html"`
	ReviewState string `json:"reviewState,omitempty"` // only for kind "review"
}

// Thread is an inline review-comment thread. Line/StartLine are null when outdated or file-level.
type Thread struct {
	ID         string    `json:"id"`
	Path       string    `json:"path"`
	Line       *int      `json:"line"`
	StartLine  *int      `json:"startLine"`
	Side       string    `json:"side"`
	IsResolved bool      `json:"isResolved"`
	IsOutdated bool      `json:"isOutdated"`
	DiffHunk   string    `json:"diffHunk"`
	Comments   []Comment `json:"comments"`
}

// NewThread is a request to start an inline review thread on the PR's head commit.
// StartLine is set for multi-line comments (Line is the end of the range, on the same Side).
type NewThread struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine *int   `json:"startLine,omitempty"`
	Body      string `json:"body"`
}

// ThreadResolution is the result of resolving or unresolving a review thread.
type ThreadResolution struct {
	ID         string `json:"id"`
	IsResolved bool   `json:"isResolved"`
}
