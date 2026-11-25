// Package session lazily computes and caches reviews per PR, shares one
// computation between concurrent requests and tracks live progress.
package session

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
)

// Key identifies a PR.
type Key struct {
	Repo   string
	Number int
}

func (k Key) String() string { return fmt.Sprintf("%s#%d", k.Repo, k.Number) }

// FileReader returns the content of a repo-relative file at a commit.
type FileReader func(ctx context.Context, sha, path string) (string, error)

// Entry is a computed review and the means to read files for it.
type Entry struct {
	Review model.Review
	Read   FileReader
	// Git is the local clone behind the review (read-only use: interdiff and
	// commit listings). Nil when the entry has none, e.g. in tests.
	Git *gitx.Repo
}

// ComputeFunc computes the review for key, reporting progress through logf.
// meta is whatever the HeadFunc returned for this call (nil without one).
type ComputeFunc func(ctx context.Context, key Key, meta any, logf func(string, ...any)) (Entry, error)

type refreshKey struct{}

// Refreshing reports whether the computation was started by a refresh request
// (so that persistent caches should be bypassed). ctx is the one passed to the ComputeFunc.
func Refreshing(ctx context.Context) bool {
	v, _ := ctx.Value(refreshKey{}).(bool)
	return v
}

// HeadFunc cheaply returns the current head SHA of a PR (the cache version)
// together with opaque metadata that is handed to the ComputeFunc, so that one
// remote call serves both the freshness check and the computation.
type HeadFunc func(ctx context.Context, key Key) (version string, meta any, err error)

// State of a computation.
const (
	StateIdle    = "idle"
	StateRunning = "running"
	StateDone    = "done"
	StateError   = "error"
)

// Status is the progress of the computation for one PR.
type Status struct {
	State   string   `json:"state"`
	Message string   `json:"message"`
	Log     []string `json:"log"`
}

const maxLog = 500

var repoRe = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// ValidRepo reports whether s is a safe "owner/repo" string.
func ValidRepo(s string) bool {
	if !repoRe.MatchString(s) {
		return false
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == "." || seg == ".." || strings.HasPrefix(seg, "-") {
			return false
		}
	}
	return true
}

// ValidKey reports whether the key is usable.
func ValidKey(k Key) error {
	if !ValidRepo(k.Repo) {
		return fmt.Errorf("invalid repo %q: expected owner/repo", k.Repo)
	}
	if k.Number <= 0 {
		return fmt.Errorf("invalid PR number %d", k.Number)
	}
	return nil
}

type cached struct {
	entry   Entry
	version string
}

type flight struct {
	done  chan struct{}
	entry Entry
	err   error
}

// Manager caches reviews keyed by PR and head SHA.
type Manager struct {
	ctx     context.Context
	compute ComputeFunc
	head    HeadFunc

	mu      sync.Mutex
	entries map[Key]cached
	flights map[Key]*flight
	status  map[Key]*Status
}

// NewManager creates a Manager. Computations run on ctx, not on request contexts.
func NewManager(ctx context.Context, compute ComputeFunc, head HeadFunc) *Manager {
	return &Manager{
		ctx: ctx, compute: compute, head: head,
		entries: map[Key]cached{}, flights: map[Key]*flight{}, status: map[Key]*Status{},
	}
}

// Status returns a copy of the progress of key.
func (m *Manager) Status(key Key) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.status[key]
	if st == nil {
		return Status{State: StateIdle, Log: []string{}}
	}
	return Status{State: st.State, Message: st.Message, Log: append([]string{}, st.Log...)}
}

// Peek returns the cached entry, if any, without computing.
func (m *Manager) Peek(key Key) (Entry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[key]
	return c.entry, ok
}

// Review returns the review for key, computing it when missing, stale (the PR
// head moved) or when refresh is set. Concurrent calls share one computation;
// a caller whose ctx ends stops waiting but does not cancel it.
func (m *Manager) Review(ctx context.Context, key Key, refresh bool) (Entry, error) {
	if err := ValidKey(key); err != nil {
		return Entry{}, err
	}
	if f := m.running(key); f != nil {
		return m.wait(ctx, f)
	}
	var version string
	var meta any
	if m.head != nil {
		v, md, err := m.head(ctx, key)
		if err != nil {
			if c, ok := m.cachedEntry(key); ok && !refresh {
				return c.entry, nil // serve the stale review rather than fail
			}
			return Entry{}, err
		}
		version, meta = v, md
	}
	m.mu.Lock()
	if c, ok := m.entries[key]; ok && !refresh && c.version == version {
		m.mu.Unlock()
		return c.entry, nil
	}
	f := m.flights[key]
	if f == nil {
		f = &flight{done: make(chan struct{})}
		m.flights[key] = f
		m.status[key] = &Status{State: StateRunning, Log: []string{}}
		go m.run(key, version, meta, refresh, f)
	}
	m.mu.Unlock()
	return m.wait(ctx, f)
}

func (m *Manager) running(key Key) *flight {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flights[key]
}

func (m *Manager) cachedEntry(key Key) (cached, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[key]
	return c, ok
}

func (m *Manager) wait(ctx context.Context, f *flight) (Entry, error) {
	select {
	case <-f.done:
		return f.entry, f.err
	case <-ctx.Done():
		return Entry{}, ctx.Err()
	}
}

func (m *Manager) logf(key Key, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	m.mu.Lock()
	defer m.mu.Unlock()
	if st := m.status[key]; st != nil {
		st.Message = line
		if len(st.Log) >= maxLog {
			st.Log = st.Log[1:]
		}
		st.Log = append(st.Log, line)
	}
}

func (m *Manager) run(key Key, version string, meta any, refresh bool, f *flight) {
	var (
		entry Entry
		err   error
	)
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic computing review: %v", r)
			}
		}()
		entry, err = m.compute(context.WithValue(m.ctx, refreshKey{}, refresh), key, meta, func(format string, args ...any) { m.logf(key, format, args...) })
	}()
	m.mu.Lock()
	if err != nil {
		if errors.Is(err, context.Canceled) && m.ctx.Err() != nil {
			err = errors.New("server is shutting down")
		}
		st := m.status[key]
		st.State, st.Message = StateError, err.Error()
	} else {
		m.entries[key] = cached{entry: entry, version: version}
		m.status[key].State = StateDone
	}
	delete(m.flights, key)
	f.entry, f.err = entry, err
	m.mu.Unlock()
	close(f.done)
}

// KeyedMutex serialises work per string key (e.g. per cloned repository).
type KeyedMutex struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

// Lock locks key and returns the unlock function.
func (k *KeyedMutex) Lock(key string) func() {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*sync.Mutex{}
	}
	l := k.m[key]
	if l == nil {
		l = &sync.Mutex{}
		k.m[key] = l
	}
	k.mu.Unlock()
	l.Lock()
	return l.Unlock
}
