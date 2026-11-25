package review

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/model"
)

// SchemaVersion identifies the layout and semantics of a persisted review.
// Bump it whenever model.Review or the way it is computed changes; entries
// written with another version are ignored.
const SchemaVersion = 3

// DiskCache persists computed reviews under
// <Dir>/<owner>/<repo>/<number>-<headSha>-<mergeBaseSha>.json.
type DiskCache struct{ Dir string }

// DefaultDiskCache returns the cache under <UserCacheDir>/breview/reviews
// (see package appdirs for the override).
func DefaultDiskCache() (DiskCache, error) {
	d, err := appdirs.Cache()
	if err != nil {
		return DiskCache{}, err
	}
	return DiskCache{Dir: filepath.Join(d, "reviews")}, nil
}

type diskEntry struct {
	Schema int          `json:"schema"`
	Review model.Review `json:"review"`
}

func (c DiskCache) path(repo string, number int, head, mergeBase string) string {
	return filepath.Join(c.Dir, filepath.FromSlash(repo), fmt.Sprintf("%d-%s-%s.json", number, head, mergeBase))
}

// Load returns the stored review, if present and written with the current schema.
func (c DiskCache) Load(repo string, number int, head, mergeBase string) (model.Review, bool) {
	data, err := os.ReadFile(c.path(repo, number, head, mergeBase))
	if err != nil {
		return model.Review{}, false
	}
	var e diskEntry
	if json.Unmarshal(data, &e) != nil || e.Schema != SchemaVersion {
		return model.Review{}, false
	}
	return e.Review, true
}

// Store writes the review atomically and removes the other entries of the same PR.
func (c DiskCache) Store(repo string, number int, head, mergeBase string, rev model.Review) error {
	p := c.path(repo, number, head, mergeBase)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(diskEntry{Schema: SchemaVersion, Review: rev})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := firstErr(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	// Prune older entries (other head or merge-base) of this PR.
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(p), fmt.Sprintf("%d-*.json", number)))
	for _, m := range matches {
		if m != p && strings.HasPrefix(filepath.Base(m), fmt.Sprintf("%d-", number)) {
			_ = os.Remove(m)
		}
	}
	return nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
