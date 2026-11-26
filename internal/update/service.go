package update

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Status is the progress of an update started with Service.Start
// (GET /api/update/status).
type Status struct {
	// State is idle, downloading, verifying, installing, restarting or error.
	State   string `json:"state"`
	Version string `json:"version,omitempty"` // the version being installed
	Error   string `json:"error,omitempty"`
	// RestartRequired is set when the binary was replaced but the server cannot
	// restart itself (Windows): the user restarts breview.
	RestartRequired bool   `json:"restartRequired,omitempty"`
	Message         string `json:"message,omitempty"`
}

// RestartSupported reports whether the running server can re-exec itself.
var RestartSupported = runtime.GOOS != "windows"

// Service is the update state of a running server: the cached release check
// and the progress of an in-flight update.
type Service struct {
	Source   Source
	Current  string // the running version
	ExecPath string // "" = the running executable
	Dir      string // config directory holding the check cache; "" disables caching
	// CheckEnabled turns the background check (and the update notice) on.
	CheckEnabled bool
	Now          func() time.Time
	Logf         func(string, ...any)
	// Apply replaces the executable; nil uses the package's Apply. Tests inject fakes.
	ApplyFunc func(context.Context, ApplyOptions) (Result, error)
	// CanRestart reports whether to restart after an update; nil uses RestartSupported.
	CanRestart *bool
	// PostVerify re-runs the installed binary after an automatic update; nil runs `--version`.
	PostVerify func(context.Context, string) (string, error)
	// CheckBudget and ApplyBudget override AutoCheckBudget and AutoApplyBudget (tests).
	CheckBudget, ApplyBudget time.Duration
	// UpdatedFrom is the version this launch was updated from ("" if none).
	UpdatedFrom string

	mu     sync.Mutex
	cache  cacheFile
	loaded bool
	// checking is set while a release lookup is in flight.
	checking bool
	status   Status
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logf(f string, a ...any) {
	if s.Logf != nil {
		s.Logf(f, a...)
	}
}

func (s *Service) load() {
	if !s.loaded {
		s.cache = loadCache(s.Dir)
		s.loaded = true
	}
}

// Info returns the last known release check, or nil when checks are disabled,
// this is a development build or nothing has been checked yet.
func (s *Service) Info() *model.UpdateInfo {
	if !s.CheckEnabled || !IsRelease(s.Current) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	info := infoFrom(s.Current, s.cache)
	if info != nil {
		info.JustUpdatedFrom = Normalize(s.UpdatedFrom)
	}
	return info
}

// lookup queries the source and records the attempt in the cache.
func (s *Service) lookup(ctx context.Context) (Release, error) {
	s.mu.Lock()
	s.load()
	s.checking = true
	s.mu.Unlock()
	rel, err := s.Source.Latest(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checking = false
	if err != nil {
		s.cache.AttemptedAt = s.now()
		_ = saveCache(s.Dir, s.cache)
		return Release{}, err
	}
	s.cache = cacheFromRelease(rel, s.now())
	if err := saveCache(s.Dir, s.cache); err != nil {
		s.logf("could not save the update check: %v", err)
	}
	return rel, nil
}

// Check queries the source now and caches the result.
func (s *Service) Check(ctx context.Context) (*model.UpdateInfo, error) {
	if _, err := s.lookup(ctx); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return infoFrom(s.Current, s.cache), nil
}

// Periodic re-checks every PeriodicInterval until ctx ends. It only refreshes
// the notice: a running server is never restarted by it, since the user may
// be mid-review with unsent comments.
func (s *Service) Periodic(ctx context.Context, every time.Duration) {
	if !s.CheckEnabled || !IsRelease(s.Current) {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cctx, cancel := context.WithTimeout(ctx, CheckTimeout)
			wasAvailable := false
			if i := s.Info(); i != nil {
				wasAvailable = i.Available
			}
			if _, err := s.Check(cctx); err == nil && !wasAvailable {
				s.announce()
			}
			cancel()
		}
	}
}

// CheckIfDue runs a check when background checks are enabled, this is a
// release build and the last attempt is over an hour old. It blocks for at most
// CheckTimeout; call it from a goroutine.
func (s *Service) CheckIfDue(ctx context.Context) {
	if !s.CheckEnabled || !IsRelease(s.Current) {
		return
	}
	s.mu.Lock()
	s.load()
	due := Due(s.cache.AttemptedAt, s.now()) && !s.checking // a startup check may still be in flight
	busy := s.checking
	s.mu.Unlock()
	if busy {
		return
	}
	if !due {
		s.announce()
		return
	}
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	if _, err := s.Check(ctx); err != nil {
		return // offline or unauthenticated: stay quiet, retry in an hour
	}
	s.announce()
}

func (s *Service) announce() {
	if info := s.Info(); info != nil && info.Available {
		s.logf("update available: %s (you have %s); run `breview update`", info.Latest, info.Current)
	}
}

// Status returns the progress of the current or last update.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.State == "" {
		return Status{State: "idle"}
	}
	return s.status
}

func (s *Service) setStatus(st Status) {
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
}

func (s *Service) canRestart() bool {
	if s.CanRestart != nil {
		return *s.CanRestart
	}
	return RestartSupported
}

// Start applies the latest release in the background and, when the server can
// restart itself, calls restart with the replaced executable's path. It
// returns ErrBusy while another update runs and ErrDevBuild for development builds.
func (s *Service) Start(restart func(exe string)) error {
	if !IsRelease(s.Current) {
		return fmt.Errorf("%w: self-update only works for release builds", ErrDevBuild)
	}
	s.mu.Lock()
	switch s.status.State {
	case string(StageDownloading), string(StageVerifying), string(StageInstalling), string(StageRestarting):
		s.mu.Unlock()
		return ErrBusy
	}
	s.status = Status{State: string(StageDownloading)}
	s.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		apply := s.ApplyFunc
		if apply == nil {
			apply = Apply
		}
		res, err := apply(ctx, ApplyOptions{Source: s.Source, Current: s.Current, ExecPath: s.ExecPath, Progress: func(st Stage) {
			s.setStatus(Status{State: string(st)})
		}})
		if err != nil {
			s.logf("update failed: %v", err)
			s.setStatus(Status{State: "error", Error: err.Error()})
			return
		}
		s.mu.Lock()
		s.load()
		s.cache.Latest = res.To
		s.cache.CheckedAt = s.now()
		_ = saveCache(s.Dir, s.cache)
		s.mu.Unlock()
		s.logf("updated %s -> %s (%s)", res.From, res.To, res.Path)
		if !s.canRestart() || restart == nil {
			s.setStatus(Status{State: "idle", Version: res.To, RestartRequired: true, Message: "Updated to " + res.To + ". Restart breview to finish."})
			return
		}
		s.setStatus(Status{State: string(StageRestarting), Version: res.To})
		restart(res.Path)
	}()
	return nil
}
