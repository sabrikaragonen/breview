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
	// CheckInterval is the minimum time between two background checks.
	CheckInterval = 24 * time.Hour
	// CheckTimeout bounds a background check.
	CheckTimeout = 5 * time.Second
	// CacheFile is the check cache inside the config directory.
	CacheFile = "update-check.json"
	// EnvNoCheck disables the background check when set to anything but "", "0", "false" or "no".
	EnvNoCheck = "BREVIEW_NO_UPDATE_CHECK"
)

// cacheFile is persisted between runs. AttemptedAt drives the 24 h limit (a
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

// Enabled reports whether background update checks are allowed: not disabled
// by BREVIEW_NO_UPDATE_CHECK, nor by "updateCheck": false in <configDir>/config.json.
func Enabled(getenv func(string) string, configDir string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv(EnvNoCheck))) {
	case "", "0", "false", "no":
	default:
		return false
	}
	if configDir == "" {
		return true
	}
	data, err := os.ReadFile(filepath.Join(configDir, "config.json"))
	if err != nil {
		return true
	}
	var cfg struct {
		UpdateCheck *bool `json:"updateCheck"`
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.UpdateCheck == nil {
		return true
	}
	return *cfg.UpdateCheck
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
