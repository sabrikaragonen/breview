package update

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// Sentinel errors, matched with errors.Is.
var (
	ErrNotAuthenticated = errors.New("not authenticated with GitHub")
	ErrNoNetwork        = errors.New("cannot reach GitHub")
	ErrNotFound         = errors.New("release not found")
	ErrUnsupported      = errors.New("no build for this platform")
	ErrDevBuild         = errors.New("development build")
	ErrBusy             = errors.New("an update is already in progress")
)

// InstallCommand is the sudo-free way to (re)install breview into dir.
func InstallCommand(dir string) string {
	if dir == "" {
		dir = "$HOME/.local/bin"
	}
	return fmt.Sprintf(`gh api -H "Accept: application/vnd.github.raw" repos/%s/contents/install.sh | BREVIEW_INSTALL_DIR=%s sh`, Repo, dir)
}

// ManagedError reports a binary that something else owns.
type ManagedError struct{ Path, Manager, Hint string }

func (e *ManagedError) Error() string {
	return fmt.Sprintf("%s is managed by %s; update it there instead (%s)", e.Path, e.Manager, e.Hint)
}

// NotWritableError reports an install location breview cannot write to.
type NotWritableError struct {
	Dir string
	Err error
}

func (e *NotWritableError) Error() string {
	return fmt.Sprintf("cannot write to %s (%v); install a copy you own instead: %s", e.Dir, e.Err, InstallCommand(""))
}
func (e *NotWritableError) Unwrap() error { return e.Err }

// classify maps a transport or CLI failure onto a sentinel, keeping the original text.
func classify(err error, detail string) error {
	if err == nil {
		return nil
	}
	low := strings.ToLower(detail + " " + err.Error())
	var ne net.Error
	switch {
	case strings.Contains(low, "gh auth login"), strings.Contains(low, "not logged in"), strings.Contains(low, "authentication"), strings.Contains(low, "bad credentials"), strings.Contains(low, "http 401"):
		return fmt.Errorf("%w: run `gh auth login`: %s", ErrNotAuthenticated, firstLine(detail))
	case strings.Contains(low, "release not found"), strings.Contains(low, "http 404"), strings.Contains(low, "not found"):
		return fmt.Errorf("%w: %s", ErrNotFound, firstLine(detail))
	case errors.As(err, &ne), strings.Contains(low, "dial tcp"), strings.Contains(low, "no such host"), strings.Contains(low, "could not resolve"), strings.Contains(low, "network is unreachable"), strings.Contains(low, "connection refused"):
		return fmt.Errorf("%w: %v", ErrNoNetwork, err)
	}
	if d := firstLine(detail); d != "" {
		return fmt.Errorf("%w: %s", err, d)
	}
	return err
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
