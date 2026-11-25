package model

// Review events accepted when submitting a review.
const (
	EventApprove        = "APPROVE"
	EventRequestChanges = "REQUEST_CHANGES"
	EventComment        = "COMMENT"
)

// ReviewComment is one inline comment of a review being submitted.
// StartLine is set for multi-line comments (Line is the end of the range, on the same Side).
type ReviewComment struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Side      string `json:"side"`
	StartLine *int   `json:"startLine,omitempty"`
	Body      string `json:"body"`
}

// ReviewSubmission is a whole review: a verdict, an optional summary and a batch of inline comments.
type ReviewSubmission struct {
	Event    string          `json:"event"`
	Body     string          `json:"body"`
	Comments []ReviewComment `json:"comments"`
	// InDiff, when set, tells whether a comment target exists in the diff of the PR head headOID.
	// known is false when it cannot tell (then GitHub decides). Never serialised.
	InDiff func(headOID, path, side string, line int) (ok, known bool) `json:"-"`
}

// ReviewResult is what GitHub made of a submitted review.
type ReviewResult struct {
	URL   string `json:"url"`
	State string `json:"state"` // APPROVED | CHANGES_REQUESTED | COMMENTED
	// Threads are the inline threads the review created, in the order of the submitted comments.
	Threads []Thread `json:"threads"`
}

// ViewerReview is the viewer's latest submitted review of a PR.
type ViewerReview struct {
	State       string `json:"state"`
	SubmittedAt string `json:"submittedAt"`
	URL         string `json:"url"`
}
