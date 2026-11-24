// Package appdirs locates breview's cache and config directories and migrates
// the ones left behind by the tool's former name.
package appdirs

import (
	"errors"
	"os"
	"path/filepath"
)

const (
	appName    = "breview"
	legacyName = "review-machine" // the tool's former name, migrated on startup

	// EnvCacheDir and EnvConfigDir override the base directories (the app
	// directory is still appended). Mainly for tests and sandboxes.
	EnvCacheDir  = "BREVIEW_CACHE_DIR"
	EnvConfigDir = "BREVIEW_CONFIG_DIR"
)

func base(env string, std func() (string, error)) (string, error) {
	if d := os.Getenv(env); d != "" {
		return d, nil
	}
	return std()
}

// CacheBase is the directory that holds the cache directory of every app.
func CacheBase() (string, error) { return base(EnvCacheDir, os.UserCacheDir) }

// ConfigBase is the directory that holds the config directory of every app.
func ConfigBase() (string, error) { return base(EnvConfigDir, os.UserConfigDir) }

// Cache returns <cache base>/breview.
func Cache() (string, error) {
	b, err := CacheBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(b, appName), nil
}

// Config returns <config base>/breview.
func Config() (string, error) {
	b, err := ConfigBase()
	if err != nil {
		return "", err
	}
	return filepath.Join(b, appName), nil
}

// MigrateLegacy renames <base>/review-machine to <base>/breview for the cache
// and config bases, when the new directory does not exist and the old one
// does. It is best effort: failures are reported through logf and never
// returned. logf may be nil.
func MigrateLegacy(logf func(string, ...any)) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	for _, b := range []struct {
		kind string
		fn   func() (string, error)
	}{{"cache", CacheBase}, {"config", ConfigBase}} {
		dir, err := b.fn()
		if err != nil {
			continue
		}
		migrate(dir, b.kind, logf)
	}
}

func migrate(baseDir, kind string, logf func(string, ...any)) {
	oldDir, newDir := filepath.Join(baseDir, legacyName), filepath.Join(baseDir, appName)
	if _, err := os.Stat(newDir); err == nil || !errors.Is(err, os.ErrNotExist) {
		return
	}
	if st, err := os.Stat(oldDir); err != nil || !st.IsDir() {
		return
	}
	if err := os.Rename(oldDir, newDir); err != nil {
		logf("could not migrate the %s directory %s to %s: %v", kind, oldDir, newDir, err)
		return
	}
	logf("migrated the %s directory %s to %s", kind, oldDir, newDir)
}
