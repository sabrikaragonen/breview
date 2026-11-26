package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"sync/atomic"

	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/update"
	"github.com/sabrikaragonen/breview/internal/version"
)

const updateUsage = `Usage: breview update [flags]

Replaces this breview with the latest release (checksum-verified).

Flags:
`

// runUpdate implements `breview update`.
func runUpdate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("breview update", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, updateUsage); fs.PrintDefaults() }
	check := fs.Bool("check", false, "only report whether an update is available")
	pin := fs.String("version", "", "install this release (vX.Y.Z), also to downgrade")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	dir, _ := appdirs.Config()
	return update.RunCLI(ctx, update.CLIOptions{
		ApplyOptions: update.ApplyOptions{Source: update.SourceFromEnv(os.Getenv), Current: version.Version},
		Pin:          *pin,
		CheckOnly:    *check,
		Yes:          *yes,
		CacheDir:     dir,
		In:           os.Stdin,
		Out:          os.Stdout,
		TTY:          stdinIsTerminal(),
	})
}

// selfUpdate wires the update service into the server and re-execs the new
// binary when an update asks for it.
type selfUpdate struct {
	svc    *update.Service
	cancel context.CancelFunc // stops the server
	exe    atomic.Pointer[string]
	port   atomic.Int32
	// pinPort re-passes the bound port on restart; needed only when the user
	// asked for port 0 (any free port), so the restarted server keeps its URL.
	pinPort bool
}

func newSelfUpdate(logf func(string, ...any)) *selfUpdate {
	dir, _ := appdirs.Config()
	return &selfUpdate{
		svc: &update.Service{
			Source:       update.SourceFromEnv(os.Getenv),
			Current:      version.Version,
			Dir:          dir,
			CheckEnabled: update.Enabled(os.Getenv, dir),
			Logf:         logf,
		},
	}
}

// auto updates this binary at startup when allowed (see update.AutoEligible)
// and re-execs the new one with the same arguments. It returns when nothing
// was installed or anything failed: the caller then just starts normally. The
// browser is not opened yet, so the final process opens it exactly once.
func (u *selfUpdate) auto(ctx context.Context, noUpdate bool) {
	dir, _ := appdirs.Config()
	from := os.Getenv(update.EnvUpdatedFrom)
	u.svc.UpdatedFrom = from
	ok, _ := update.AutoEligible(update.AutoGate{Getenv: os.Getenv, ConfigDir: dir, NoUpdateFlag: noUpdate, Current: version.Version})
	_ = os.Unsetenv(update.EnvUpdatedFrom) // do not leak into child processes
	if !ok {
		return
	}
	outcome, res := u.svc.AutoUpdate(ctx)
	if outcome != update.AutoUpdated {
		return
	}
	// Does not return when the new binary starts.
	err := update.Restart(res.Path, append([]string{res.Path}, os.Args[1:]...), append(os.Environ(), update.EnvUpdatedFrom+"="+version.Version))
	u.svc.Logf("could not restart into the new version (%v); restoring %s", err, version.Version)
	if rerr := update.Rollback(res.Path); rerr != nil {
		u.svc.Logf("could not restore the previous binary: %v (it is at %s)", rerr, res.OldPath)
	}
}

// restart asks the server to shut down; reexec then starts exe.
func (u *selfUpdate) restart(exe string) {
	u.exe.Store(&exe)
	u.cancel()
}

func (u *selfUpdate) restarting() bool { return u.exe.Load() != nil }

// started runs once the listener is up: it removes the previous binary left by
// an update and, without delaying anything, checks for a new release when due.
func (u *selfUpdate) started(ctx context.Context, a net.Addr) {
	if tcp, ok := a.(*net.TCPAddr); ok {
		u.port.Store(int32(tcp.Port))
	}
	if update.IsRelease(version.Version) {
		go update.CleanupOld("")
	}
	go u.svc.CheckIfDue(ctx)
	go u.svc.Periodic(ctx, update.PeriodicInterval)
}

// reexec replaces this process with the installed update, if one was requested.
// The listener is already closed. The new process gets the same arguments and
// port, and does not open the browser again.
func (u *selfUpdate) reexec() error {
	exe := u.exe.Load()
	if exe == nil {
		return nil
	}
	args := append([]string{*exe}, os.Args[1:]...)
	if p := u.port.Load(); u.pinPort && p != 0 {
		args = append(args, fmt.Sprintf("--port=%d", p)) // the last --port wins
	}
	env := append(os.Environ(), update.EnvRestarted+"=1", update.EnvUpdatedFrom+"="+version.Version)
	if err := update.Restart(*exe, args, env); err != nil {
		return fmt.Errorf("the update is installed but breview could not restart itself (%w); start it again", err)
	}
	return nil
}

// stdinIsTerminal reports whether stdin is an interactive terminal: a
// character device that is not /dev/null.
func stdinIsTerminal() bool {
	st, err := os.Stdin.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(st, null)
}
