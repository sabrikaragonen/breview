package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	// EnvNoAuto disables the automatic update at startup (the notice stays).
	EnvNoAuto = "BREVIEW_NO_AUTO_UPDATE"
	// EnvUpdatedFrom is set on the process an update re-execs. It carries the
	// previous version, tells the server it was just updated, and is the loop
	// guard: a process that has it never auto-updates again in the same launch.
	EnvUpdatedFrom = "BREVIEW_UPDATED_FROM"

	// AutoCheckBudget bounds the wait for the release lookup at startup.
	AutoCheckBudget = 2500 * time.Millisecond
	// AutoApplyBudget bounds download, verification and install.
	AutoApplyBudget = 60 * time.Second
)

// AutoGate is everything that decides whether this launch may update itself.
type AutoGate struct {
	Getenv       func(string) string
	ConfigDir    string
	NoUpdateFlag bool   // --no-update
	Current      string // running version
	ExecPath     string // "" = the running executable
}

// AutoEligible reports whether this launch may update itself automatically,
// and if not, why (for tests and debugging; nothing is printed for it).
func AutoEligible(g AutoGate) (bool, string) {
	switch {
	case g.NoUpdateFlag:
		return false, "--no-update"
	case g.Getenv(EnvUpdatedFrom) != "":
		return false, "already updated in this launch"
	case !RestartSupported:
		return false, "cannot restart in place on this platform"
	case !IsRelease(g.Current):
		return false, "development build"
	case !Enabled(g.Getenv, g.ConfigDir):
		return false, "update checks are disabled"
	case envOn(g.Getenv, EnvNoAuto):
		return false, EnvNoAuto
	}
	if cfg := readUserConfig(g.ConfigDir); cfg.AutoUpdate != nil && !*cfg.AutoUpdate {
		return false, `"autoUpdate": false`
	}
	exe, err := resolveExec(g.ExecPath)
	if err != nil {
		return false, "cannot locate the executable"
	}
	if _, _, managed := managedBy(exe); managed {
		return false, "installed by a package manager"
	}
	if err := checkWritable(filepath.Dir(exe)); err != nil {
		return false, "install directory is not writable"
	}
	return true, ""
}

// AutoOutcome is what AutoUpdate did.
type AutoOutcome int

// Outcomes of AutoUpdate. Only AutoUpdated asks the caller to re-exec.
const (
	AutoSkipped    AutoOutcome = iota // not due, or no newer release
	AutoTimedOut                      // the lookup took too long; it continues in the background
	AutoFailed                        // lookup or install failed; the current binary is untouched
	AutoRolledBack                    // the installed binary did not check out and was reverted
	AutoUpdated                       // installed; re-exec Result.Path
)

// AutoUpdate checks for a newer release at startup and installs it. It is
// bounded (AutoCheckBudget for the lookup, AutoApplyBudget for the install)
// and never returns an error: every failure prints one line and leaves the
// running version in charge. At most one lookup per CheckInterval reaches the
// source; a lookup that outlives its budget keeps running and fills the cache.
func (s *Service) AutoUpdate(ctx context.Context) (AutoOutcome, Result) {
	s.mu.Lock()
	s.load()
	due := Due(s.cache.AttemptedAt, s.now())
	s.mu.Unlock()
	if !due {
		return AutoSkipped, Result{}
	}

	type found struct {
		rel Release
		err error
	}
	ch := make(chan found, 1)
	go func() {
		lctx, cancel := context.WithTimeout(context.Background(), CheckTimeout)
		defer cancel()
		rel, err := s.lookup(lctx)
		ch <- found{rel, err}
	}()
	checkBudget, applyBudget := s.CheckBudget, s.ApplyBudget
	if checkBudget == 0 {
		checkBudget = AutoCheckBudget
	}
	if applyBudget == 0 {
		applyBudget = AutoApplyBudget
	}
	timer := time.NewTimer(checkBudget)
	defer timer.Stop()
	var f found
	select {
	case f = <-ch:
	case <-timer.C:
		go func() { // the lookup carries on; tell the user if it finds something
			if f := <-ch; f.err == nil {
				s.announce()
			}
		}()
		return AutoTimedOut, Result{}
	case <-ctx.Done():
		return AutoSkipped, Result{}
	}
	if f.err != nil {
		return AutoSkipped, Result{} // offline or unauthenticated: stay quiet
	}
	if c, ok := CompareStrings(f.rel.Tag, s.Current); !ok || c <= 0 {
		return AutoSkipped, Result{}
	}

	from, to := Normalize(s.Current), f.rel.Version()
	s.logf("%s → %s: downloading…", from, to)
	actx, cancel := context.WithTimeout(ctx, applyBudget)
	defer cancel()
	apply := s.ApplyFunc
	if apply == nil {
		apply = Apply
	}
	res, err := apply(actx, ApplyOptions{Source: pinned{s.Source, f.rel}, Current: s.Current, ExecPath: s.ExecPath, Tag: f.rel.Tag})
	if err != nil {
		s.logf("automatic update to %s failed (%v); starting %s", to, err, from)
		return AutoFailed, Result{}
	}
	verify := s.PostVerify
	if verify == nil {
		verify = runVersion
	}
	if got, err := verify(ctx, res.Path); err != nil || Normalize(got) != to {
		s.logf("the updated binary did not check out (%v, version %q); restoring %s", err, got, from)
		if rerr := Rollback(res.Path); rerr != nil {
			s.logf("could not restore the previous binary: %v (it is at %s)", rerr, res.OldPath)
		}
		return AutoRolledBack, Result{}
	}
	s.mu.Lock()
	s.cache.Latest = res.To
	_ = saveCache(s.Dir, s.cache)
	s.mu.Unlock()
	s.logf("updated to %s, restarting", to)
	return AutoUpdated, res
}

// Rollback puts the previous binary (exe+".old") back in place.
func Rollback(exe string) error {
	old := exe + OldSuffix
	if _, err := os.Stat(old); err != nil {
		return fmt.Errorf("no previous binary: %w", err)
	}
	return os.Rename(old, exe)
}
