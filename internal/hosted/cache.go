package hosted

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Cache looks after the disk cache of a hosted server: the clones under
// <Dir>/repos/<owner>/<name> and the reviews under <Dir>/reviews.
type Cache struct {
	Dir      string
	MaxBytes int64 // 0: unlimited

	mu   sync.Mutex
	busy map[string]int // lowercased "owner/name" in use by a computation
}

func (c *Cache) clone(repo string) string {
	return filepath.Join(c.Dir, "repos", filepath.FromSlash(repo))
}

// Use marks the clone of repo as in use, so that it is not evicted, and as
// recently used. The returned function ends the use.
func (c *Cache) Use(repo string) func() {
	key := strings.ToLower(repo)
	c.mu.Lock()
	if c.busy == nil {
		c.busy = map[string]int{}
	}
	c.busy[key]++
	c.mu.Unlock()
	return func() {
		now := time.Now()
		_ = os.Chtimes(c.clone(repo), now, now)
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.busy[key]--; c.busy[key] == 0 {
			delete(c.busy, key)
		}
	}
}

var errBusy = errors.New("the repository was replaced on GitHub and its old cache is still in use; try again shortly")

// Identify records which GitHub repository (by id) the cache of repo belongs
// to, and deletes the cache when the name now means another repository (deleted
// and re-created, or a namespace taken over).
func (c *Cache) Identify(repo, id string) error {
	marker := filepath.Join(c.Dir, "repo-ids", filepath.FromSlash(repo))
	c.mu.Lock()
	defer c.mu.Unlock()
	old, err := os.ReadFile(marker)
	if err == nil && string(old) == id {
		return nil
	}
	// Another or an unknown origin: nothing cached under this name is trusted.
	reviews := filepath.Join(c.Dir, "reviews", filepath.FromSlash(repo))
	for _, dir := range []string{c.clone(repo), reviews} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if c.busy[strings.ToLower(repo)] > 0 {
			return errBusy
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		return err
	}
	return os.WriteFile(marker, []byte(id), 0o600)
}

type item struct {
	path, repo string // repo is set for clones
	size       int64
	used       time.Time
}

// Sweep deletes the least recently used clones and reviews until the cache is
// within MaxBytes. Clones in use stay. It is best effort.
func (c *Cache) Sweep() {
	if c.MaxBytes <= 0 {
		return
	}
	var items []item
	var total int64
	clones, _ := filepath.Glob(filepath.Join(c.Dir, "repos", "*", "*"))
	for _, p := range clones {
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			continue
		}
		it := item{path: p, size: treeSize(p), used: st.ModTime()}
		// An unfinished clone (".clone-*") counts but is left to its owner.
		if !strings.HasPrefix(st.Name(), ".") {
			it.repo = filepath.Base(filepath.Dir(p)) + "/" + st.Name()
		} else if time.Since(st.ModTime()) < time.Hour {
			total += it.size
			continue
		}
		items = append(items, it)
		total += it.size
	}
	reviews, _ := filepath.Glob(filepath.Join(c.Dir, "reviews", "*", "*", "*.json"))
	for _, p := range reviews {
		if st, err := os.Stat(p); err == nil {
			items = append(items, item{path: p, size: st.Size(), used: st.ModTime()})
			total += st.Size()
		}
	}
	slices.SortFunc(items, func(a, b item) int { return a.used.Compare(b.used) })
	for _, it := range items {
		if total <= c.MaxBytes {
			return
		}
		c.mu.Lock()
		if it.repo == "" || c.busy[strings.ToLower(it.repo)] == 0 {
			if os.RemoveAll(it.path) == nil {
				total -= it.size
			}
		}
		c.mu.Unlock()
	}
}

func treeSize(dir string) (n int64) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			n += info.Size()
		}
		return nil
	})
	return n
}
