package update

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// OldSuffix is appended to the executable name for the previous binary.
const OldSuffix = ".old"

// resolveExec resolves a path through symlinks to the real executable.
func resolveExec(p string) (string, error) {
	if p == "" {
		var err error
		if p, err = os.Executable(); err != nil {
			return "", err
		}
	}
	return filepath.EvalSymlinks(p)
}

// managedBy reports package-manager and system locations that must not be
// overwritten behind the manager's back.
func managedBy(p string) (manager, hint string, ok bool) {
	slash := filepath.ToSlash(p)
	for _, m := range []struct{ prefix, manager, hint string }{
		{"/opt/homebrew/Cellar/", "Homebrew", "brew upgrade breview"},
		{"/usr/local/Cellar/", "Homebrew", "brew upgrade breview"},
		{"/home/linuxbrew/.linuxbrew/Cellar/", "Homebrew", "brew upgrade breview"},
		{"/nix/store/", "Nix", "update it through your Nix configuration"},
		{"/snap/", "snap", "snap refresh"},
		{"/usr/bin/", "your system package manager", "use the package manager, or install a copy you own: " + InstallCommand("")},
		{"/usr/sbin/", "your system package manager", "use the package manager, or install a copy you own: " + InstallCommand("")},
		{"/bin/", "your system package manager", "use the package manager, or install a copy you own: " + InstallCommand("")},
	} {
		if strings.HasPrefix(slash, m.prefix) {
			return m.manager, m.hint, true
		}
	}
	if strings.Contains(strings.ToLower(slash), "/scoop/apps/") {
		return "Scoop", "scoop update breview", true
	}
	return "", "", false
}

// checkWritable creates and removes a temp file next to the executable.
func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".breview-write-test-*")
	if err != nil {
		return &NotWritableError{Dir: dir, Err: err}
	}
	_ = f.Close()
	return os.Remove(f.Name())
}

// replaceExecutable installs newPath over exe, keeping the previous binary as
// exe+".old". On Unix it hard-links (or copies) exe to .old and renames the new
// file over exe, which is atomic. With renameAway (Windows, where a running
// executable cannot be overwritten) it renames exe away first and the new file
// in, restoring exe if that fails.
func replaceExecutable(exe, newPath string, renameAway bool) error {
	old := exe + OldSuffix
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the stale %s: %w", old, err)
	}
	if renameAway {
		if err := os.Rename(exe, old); err != nil {
			return fmt.Errorf("move the current binary aside: %w", err)
		}
		if err := os.Rename(newPath, exe); err != nil {
			if rerr := os.Rename(old, exe); rerr != nil {
				return fmt.Errorf("install the new binary: %w (and restoring %s failed: %v)", err, exe, rerr)
			}
			return fmt.Errorf("install the new binary: %w", err)
		}
		return nil
	}
	if err := os.Link(exe, old); err != nil {
		if err := copyFile(exe, old); err != nil {
			return fmt.Errorf("keep the previous binary as %s: %w", old, err)
		}
	}
	if err := os.Rename(newPath, exe); err != nil {
		_ = os.Remove(old)
		return fmt.Errorf("install the new binary: %w", err)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// CleanupOld removes the previous binary left by a successful update. Best
// effort: on Windows the file may still be in use by the process that exited.
func CleanupOld(exe string) {
	if p, err := resolveExec(exe); err == nil {
		_ = os.Remove(p + OldSuffix)
	}
}
