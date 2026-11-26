package model

import "time"

// UpdateInfo is the result of the last release check (GET /api/config "update").
type UpdateInfo struct {
	Current     string    `json:"current"`
	Latest      string    `json:"latest"`
	Available   bool      `json:"available"`
	PublishedAt string    `json:"publishedAt,omitempty"`
	NotesURL    string    `json:"notesUrl,omitempty"`
	CheckedAt   time.Time `json:"checkedAt"`
	// JustUpdatedFrom is the previous version when this launch is the result of an update (additive).
	JustUpdatedFrom string `json:"justUpdatedFrom,omitempty"`
}
