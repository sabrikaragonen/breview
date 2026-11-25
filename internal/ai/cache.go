package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/model"
)

// CacheVersion identifies the layout and the prompt contract of stored
// summaries. Bump it when the prompt or the output schema changes in a way that
// makes old answers misleading; entries with another version are ignored.
const CacheVersion = 1

// Cache stores finished summaries on disk, keyed by PR, head commit, scope,
// node and provider, so that reopening a PR shows its summary instantly.
// Layout: <Dir>/<repo>/<number>-<head>-<scope>-<hash of node>-<provider>.json.
type Cache struct{ Dir string }

// DefaultCache returns the cache under <cache dir>/breview/ai.
func DefaultCache() (Cache, error) {
	d, err := appdirs.Cache()
	if err != nil {
		return Cache{}, err
	}
	return Cache{Dir: filepath.Join(d, "ai")}, nil
}

type cacheEntry struct {
	Version int             `json:"version"`
	Summary model.AISummary `json:"summary"`
}

func (k jobKey) file() string {
	node := "-"
	if k.node != "" {
		sum := sha256.Sum256([]byte(k.node))
		node = hex.EncodeToString(sum[:])[:12]
	}
	return fmt.Sprintf("%d-%s-%s-%s-%s.json", k.number, k.head, k.scope, node, k.provider)
}

func (c Cache) path(k jobKey) string {
	return filepath.Join(c.Dir, filepath.FromSlash(k.repo), k.file())
}

// safeKey reports whether the key can be turned into a path inside Dir.
func safeKey(k jobKey) bool {
	ok := func(s string) bool { return s != "" && !strings.ContainsAny(s, `/\.`) }
	for _, seg := range strings.Split(k.repo, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `\`+"\x00") {
			return false
		}
	}
	return ok(k.head) && ok(k.scope) && ok(k.provider)
}

// Load returns the stored summary, if any.
func (c Cache) Load(k jobKey) (model.AISummary, bool) {
	if c.Dir == "" || !safeKey(k) {
		return model.AISummary{}, false
	}
	data, err := os.ReadFile(c.path(k))
	if err != nil {
		return model.AISummary{}, false
	}
	var e cacheEntry
	if json.Unmarshal(data, &e) != nil || e.Version != CacheVersion {
		return model.AISummary{}, false
	}
	return e.Summary, true
}

// Store writes the summary atomically and removes the entries of the same PR
// that belong to another head commit.
func (c Cache) Store(k jobKey, s model.AISummary) error {
	if c.Dir == "" || !safeKey(k) {
		return nil
	}
	p := c.path(k)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(cacheEntry{Version: CacheVersion, Summary: s})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	prefix := fmt.Sprintf("%d-", k.number)
	keep := prefix + k.head + "-"
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(p), prefix+"*.json"))
	for _, m := range matches {
		if b := filepath.Base(m); !strings.HasPrefix(b, keep) {
			_ = os.Remove(m)
		}
	}
	return nil
}
