package model

// CommitInfo is one commit of the range between two heads of a PR
// (GET /api/commits).
type CommitInfo struct {
	Sha         string `json:"sha"`
	ShortSha    string `json:"shortSha"`
	Message     string `json:"message"` // first line
	Author      string `json:"author"`
	CommittedAt string `json:"committedAt"` // ISO 8601
}
