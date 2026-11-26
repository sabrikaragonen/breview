package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

const (
	// CheckInterval is the minimum time between two checks at startup (the
	// automatic update and the passive notice share it and one timestamp).
	CheckInterval = time.Hour
	// PeriodicInterval is how often a running server re-checks for the notice.
	PeriodicInterval = 6 * time.Hour
	// CheckTimeout bounds a background check.
	CheckTimeout = 5 * time.Second
	// CacheFile is the check cache inside the config directory.
	CacheFile = "update-check.json"
	// EnvNoCheck disables the background check when set to anything but "", "0", "false" or "no".
	EnvNoCheck = "BREVIEW_NO_UPDATE_CHECK"
)

// cacheFile is the one cache of release checks, shared by the startup
// auto-update, the update notice and the periodic re-check. AttemptedAt is the
// single timestamp that drives the hourly limit (a
// failed attempt counts, so an offline machine is not retried on every start);
// CheckedAt is the last successful check.
type cacheFile struct {
	AttemptedAt time.Time `json:"attemptedAt"`
	CheckedAt   time.Time `json:"checkedAt"`
	Latest      string    `json:"latest,omitempty"`
	PublishedAt string    `json:"publishedAt,omitempty"`
	NotesURL    string    `json:"notesUrl,omitempty"`
}

func loadCache(dir string) cacheFile {
	var c cacheFile
	if dir == "" {
		return c
	}
	if data, err := os.ReadFile(filepath.Join(dir, CacheFile)); err == nil {
		if json.Unmarshal(data, &c) != nil {
			return cacheFile{}
		}
	}
	return c
}

func saveCache(dir string, c cacheFile) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, CacheFile+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, CacheFile))
}

// Due reports whether a background check should run: never attempted, or the
// last attempt is at least CheckInterval old (or far in the future: a clock change).
func Due(attemptedAt, now time.Time) bool {
	if attemptedAt.IsZero() {
		return true
	}
	d := now.Sub(attemptedAt)
	return d >= CheckInterval || d < -time.Hour
}

func envOn(getenv func(string) string, key string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv(key))) {
	case "", "0", "false", "no":
		return false
	}
	return true
}

type userConfig struct {
	UpdateCheck *bool `json:"updateCheck"`
	AutoUpdate  *bool `json:"autoUpdate"`
}

func readUserConfig(dir string) userConfig {
	var cfg userConfig
	if dir == "" {
		return cfg
	}
	if data, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil && json.Unmarshal(data, &cfg) != nil {
		return userConfig{}
	}
	return cfg
}

// Enabled reports whether update checks are allowed: not disabled by
// BREVIEW_NO_UPDATE_CHECK, nor by "updateCheck": false in <configDir>/config.json.
// This switch disables everything, including the automatic update.
func Enabled(getenv func(string) string, configDir string) bool {
	if envOn(getenv, EnvNoCheck) {
		return false
	}
	cfg := readUserConfig(configDir)
	return cfg.UpdateCheck == nil || *cfg.UpdateCheck
}

// infoFrom turns cached check data into the API shape; nil when nothing is known.
func infoFrom(current string, c cacheFile) *model.UpdateInfo {
	if c.Latest == "" {
		return nil
	}
	info := &model.UpdateInfo{Current: Normalize(current), Latest: Normalize(c.Latest), PublishedAt: c.PublishedAt, NotesURL: c.NotesURL, CheckedAt: c.CheckedAt}
	if cmp, ok := CompareStrings(c.Latest, current); ok && IsRelease(current) && cmp > 0 {
		info.Available = true
	}
	return info
}

func cacheFromRelease(rel Release, now time.Time) cacheFile {
	c := cacheFile{AttemptedAt: now, CheckedAt: now, Latest: rel.Version(), NotesURL: rel.URL}
	if !rel.PublishedAt.IsZero() {
		c.PublishedAt = rel.PublishedAt.UTC().Format(time.RFC3339)
	}
	return c
}
