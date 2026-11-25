package update

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Repo is the GitHub repository releases are published to. `make set-owner`
// rewrites this literal along with every other mention of it.
const Repo = "sabrikaragonen/breview"

// Asset is a downloadable file of a release.
type Asset struct {
	Name string
	Size int64
	// URL is the anonymous download URL (used by the HTTPS source only).
	URL string
}

// Release describes one published release.
type Release struct {
	Tag         string
	Notes       string
	URL         string // the release page
	PublishedAt time.Time
	Assets      []Asset
}

// Version is the release version without the leading "v".
func (r Release) Version() string { return Normalize(r.Tag) }

// Asset returns the named asset.
func (r Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Source finds releases and downloads their assets. Implementations: the gh
// CLI, anonymous HTTPS, and a Chain of sources. Tests inject fakes.
type Source interface {
	// Latest returns the newest published (non-draft, non-prerelease) release.
	Latest(ctx context.Context) (Release, error)
	// Get returns the release with the given tag.
	Get(ctx context.Context, tag string) (Release, error)
	// Download saves the named asset of the release into dir and returns its path.
	Download(ctx context.Context, rel Release, asset, dir string) (string, error)
}

// Chain tries each source in order and returns the first success. When all
// fail, the error joins every source's error.
type Chain []Source

func (c Chain) try(f func(Source) error) error {
	var errs []error
	for _, s := range c {
		err := f(s)
		if err == nil {
			return nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return errors.New("no release source configured")
	}
	return errors.Join(errs...)
}

// Latest implements Source.
func (c Chain) Latest(ctx context.Context) (rel Release, err error) {
	err = c.try(func(s Source) (e error) { rel, e = s.Latest(ctx); return })
	return
}

// Get implements Source.
func (c Chain) Get(ctx context.Context, tag string) (rel Release, err error) {
	err = c.try(func(s Source) (e error) { rel, e = s.Get(ctx, tag); return })
	return
}

// Download implements Source.
func (c Chain) Download(ctx context.Context, rel Release, asset, dir string) (p string, err error) {
	err = c.try(func(s Source) (e error) { p, e = s.Download(ctx, rel, asset, dir); return })
	return
}

// DefaultSource is the gh CLI, then anonymous HTTPS.
func DefaultSource() Source {
	return Chain{NewGH(Repo, nil), NewHTTP(Repo, "", nil)}
}

// ArchiveName is the release archive for a version and platform, as produced by scripts/release.sh.
func ArchiveName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("breview_%s_%s_%s%s", Normalize(version), goos, goarch, ext)
}

// ChecksumsName is the checksum file name in every release.
const ChecksumsName = "checksums.txt"

// FirstLines returns up to n non-empty lines of release notes, each at most 120 runes.
func FirstLines(notes string, n int) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(notes, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > 120 {
			l = string(r[:119]) + "…"
		}
		out = append(out, l)
		if len(out) == n {
			break
		}
	}
	return out
}

// EnvAPI overrides the release source with a GitHub-API-compatible base URL
// (GitHub Enterprise, or a local fake in end-to-end tests). When set, only the
// anonymous HTTPS source is used.
const EnvAPI = "BREVIEW_UPDATE_API"

// EnvRestarted is set on the process an update re-execs, so it does not open another browser tab.
const EnvRestarted = "BREVIEW_RESTARTED"

// SourceFromEnv returns DefaultSource, or the HTTPS source at $BREVIEW_UPDATE_API.
func SourceFromEnv(getenv func(string) string) Source {
	if api := getenv(EnvAPI); api != "" {
		return NewHTTP(Repo, api, nil)
	}
	return DefaultSource()
}
