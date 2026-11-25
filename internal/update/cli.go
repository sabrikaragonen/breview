package update

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// CLIOptions configures RunCLI (`breview update`).
type CLIOptions struct {
	ApplyOptions // Source, Current, ExecPath, GOOS/GOARCH, Verify; Tag is set from Pin

	Pin       string // --version: install this release (also a downgrade)
	CheckOnly bool   // --check: only report
	Yes       bool   // --yes: do not ask
	CacheDir  string // where to record the result so a running server's notice clears; "" skips
	In        io.Reader
	Out       io.Writer
	TTY       bool // stdin is a terminal: ask for confirmation
	Now       func() time.Time
}

// RunCLI implements `breview update`.
func RunCLI(ctx context.Context, o CLIOptions) error {
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	p := func(f string, a ...any) { fmt.Fprintf(out, f+"\n", a...) }
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}

	if !IsRelease(o.Current) {
		p("breview %s is a development build; it does not self-update.", o.Current)
		p("Install a release build with:\n  %s", InstallCommand(""))
		return nil
	}
	var (
		rel Release
		err error
	)
	if o.Pin != "" {
		if _, ok := ParseVersion(o.Pin); !ok {
			return fmt.Errorf("--version %q is not a release version (expected vX.Y.Z)", o.Pin)
		}
		rel, err = o.Source.Get(ctx, Tag(o.Pin))
	} else {
		rel, err = o.Source.Latest(ctx)
	}
	if err != nil {
		return explain(fmt.Errorf("look up the release: %w", err))
	}
	if o.Pin == "" && o.CacheDir != "" {
		_ = saveCache(o.CacheDir, cacheFromRelease(rel, now()))
	}
	cmp, ok := CompareStrings(rel.Tag, o.Current)
	if !ok {
		return fmt.Errorf("release tag %q is not a version", rel.Tag)
	}
	switch {
	case cmp == 0 && o.Pin != "":
		p("breview %s is already installed.", Normalize(o.Current))
		return nil
	case cmp <= 0 && o.Pin == "":
		p("breview %s is up to date (latest release is %s).", Normalize(o.Current), rel.Version())
		return nil
	}

	kind := "available"
	if cmp < 0 {
		kind = "downgrade"
	}
	p("breview %s -> %s (%s)", Normalize(o.Current), rel.Version(), kind)
	if !rel.PublishedAt.IsZero() {
		p("published %s", rel.PublishedAt.UTC().Format("2006-01-02"))
	}
	for _, l := range FirstLines(rel.Notes, 8) {
		p("  %s", l)
	}
	if rel.URL != "" {
		p("release notes: %s", rel.URL)
	}
	if o.CheckOnly {
		if cmp > 0 {
			p("Run `breview update` to install it.")
		}
		return nil
	}
	if !o.Yes {
		if !o.TTY {
			return errors.New("not a terminal: pass --yes to update without confirmation")
		}
		fmt.Fprint(out, "Update now? [y/N] ")
		line, _ := bufio.NewReader(o.In).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			p("Cancelled.")
			return nil
		}
	}

	ao := o.ApplyOptions
	ao.Tag = rel.Tag
	ao.Source = pinned{o.Source, rel}
	labels := map[Stage]string{StageDownloading: "Downloading...", StageVerifying: "Verifying checksum...", StageInstalling: "Installing..."}
	ao.Progress = func(s Stage) {
		if l := labels[s]; l != "" {
			p("%s", l)
		}
	}
	res, err := Apply(ctx, ao)
	if err != nil {
		return explain(err)
	}
	if o.CacheDir != "" {
		c := loadCache(o.CacheDir)
		c.Latest, c.CheckedAt, c.AttemptedAt = res.To, now(), now()
		_ = saveCache(o.CacheDir, c)
	}
	p("Updated breview %s -> %s (%s).", res.From, res.To, res.Path)
	p("Previous version kept as %s until the next start.", res.OldPath)
	return nil
}

// pinned serves one already-resolved release, so Apply installs exactly what
// the user was shown instead of looking up "latest" a second time.
type pinned struct {
	Source
	rel Release
}

func (p pinned) Latest(context.Context) (Release, error)      { return p.rel, nil }
func (p pinned) Get(context.Context, string) (Release, error) { return p.rel, nil }

// explain adds the next step to errors users can act on.
func explain(err error) error {
	switch {
	case errors.Is(err, ErrNotAuthenticated):
		return fmt.Errorf("%w\nThe repository is private: run `gh auth login` (the GitHub CLI) and try again", err)
	case errors.Is(err, ErrNoNetwork):
		return fmt.Errorf("%w\nCheck your internet connection and try again", err)
	}
	return err
}
