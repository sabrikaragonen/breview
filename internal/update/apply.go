package update

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Stage is a step of Apply, reported through ApplyOptions.Progress.
type Stage string

// Stages of an update, in order. The server adds StageRestarting afterwards.
const (
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageInstalling  Stage = "installing"
	StageRestarting  Stage = "restarting"
)

// ApplyOptions configures Apply. Only Source and Current are required.
type ApplyOptions struct {
	Source  Source
	Current string // running version; development builds are refused
	Tag     string // release to install; "" means the latest
	// ExecPath is the executable to replace; "" means the running one.
	ExecPath string
	// GOOS and GOARCH select the archive; "" means this platform.
	GOOS, GOARCH string
	Progress     func(Stage)
	// Verify runs the extracted binary and returns the version it reports;
	// nil runs `<binary> --version`.
	Verify func(ctx context.Context, path string) (string, error)
	// RenameAway forces the Windows replace strategy (always on for GOOS=windows).
	RenameAway bool
}

// Result describes a completed update.
type Result struct {
	From, To string
	Path     string // the executable that was replaced
	OldPath  string // the previous binary, removed on the next start
}

// Apply downloads the release archive for this platform, verifies its checksum,
// extracts the executable, checks that it reports the expected version and
// replaces the running executable.
func Apply(ctx context.Context, o ApplyOptions) (Result, error) {
	if !IsRelease(o.Current) {
		return Result{}, fmt.Errorf("%w: refusing to replace a development build (%q)", ErrDevBuild, o.Current)
	}
	goos, goarch := o.GOOS, o.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	progress := func(s Stage) {
		if o.Progress != nil {
			o.Progress(s)
		}
	}

	exe, err := resolveExec(o.ExecPath)
	if err != nil {
		return Result{}, fmt.Errorf("locate the running executable: %w", err)
	}
	if m, hint, ok := managedBy(exe); ok {
		return Result{}, &ManagedError{Path: exe, Manager: m, Hint: hint}
	}
	dir := filepath.Dir(exe)
	if err := checkWritable(dir); err != nil {
		return Result{}, err
	}

	progress(StageDownloading)
	rel, err := o.release(ctx)
	if err != nil {
		return Result{}, err
	}
	if _, ok := ParseVersion(rel.Tag); !ok {
		return Result{}, fmt.Errorf("release tag %q is not a version", rel.Tag)
	}
	archive := ArchiveName(rel.Tag, goos, goarch)
	if _, ok := rel.Asset(archive); !ok {
		return Result{}, fmt.Errorf("%w: %s has no %s/%s build (%s)", ErrUnsupported, rel.Tag, goos, goarch, archive)
	}
	if _, ok := rel.Asset(ChecksumsName); !ok {
		return Result{}, fmt.Errorf("%s has no %s; refusing to install an unverifiable build", rel.Tag, ChecksumsName)
	}
	tmp, err := os.MkdirTemp("", "breview-update-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)
	archivePath, err := o.Source.Download(ctx, rel, archive, tmp)
	if err != nil {
		return Result{}, fmt.Errorf("download %s: %w", archive, err)
	}
	sumsPath, err := o.Source.Download(ctx, rel, ChecksumsName, tmp)
	if err != nil {
		return Result{}, fmt.Errorf("download %s: %w", ChecksumsName, err)
	}

	progress(StageVerifying)
	if err := verifyChecksum(archivePath, sumsPath); err != nil {
		return Result{}, err
	}
	binName := "breview"
	if goos == "windows" {
		binName = "breview.exe"
	}
	staged, err := os.CreateTemp(dir, ".breview-new-*"+filepath.Ext(exe))
	if err != nil {
		return Result{}, &NotWritableError{Dir: dir, Err: err}
	}
	stagedPath := staged.Name()
	cleanup := func() { _ = os.Remove(stagedPath) }
	if err := extractBinary(archivePath, staged, binName); err != nil {
		_ = staged.Close()
		cleanup()
		return Result{}, err
	}
	if err := staged.Close(); err != nil {
		cleanup()
		return Result{}, err
	}
	mode := os.FileMode(0o755)
	if st, err := os.Stat(exe); err == nil {
		mode = st.Mode().Perm() | 0o111
	}
	if err := os.Chmod(stagedPath, mode); err != nil {
		cleanup()
		return Result{}, err
	}
	verify := o.Verify
	if verify == nil {
		verify = runVersion
	}
	got, err := verify(ctx, stagedPath)
	if err != nil {
		cleanup()
		return Result{}, fmt.Errorf("the downloaded binary does not run: %w", err)
	}
	if Normalize(got) != rel.Version() {
		cleanup()
		return Result{}, fmt.Errorf("the downloaded binary reports version %q, expected %q; refusing to install it", got, rel.Version())
	}

	progress(StageInstalling)
	if err := replaceExecutable(exe, stagedPath, o.RenameAway || runtime.GOOS == "windows"); err != nil {
		cleanup()
		return Result{}, err
	}
	return Result{From: Normalize(o.Current), To: rel.Version(), Path: exe, OldPath: exe + OldSuffix}, nil
}

func (o ApplyOptions) release(ctx context.Context) (Release, error) {
	if o.Tag == "" {
		return o.Source.Latest(ctx)
	}
	if _, ok := ParseVersion(o.Tag); !ok {
		return Release{}, fmt.Errorf("%q is not a release version (expected vX.Y.Z)", o.Tag)
	}
	return o.Source.Get(ctx, Tag(o.Tag))
}

// runVersion runs `<path> --version` and returns the version it prints
// ("breview 0.3.0 (commit ..., built ...)" -> "0.3.0").
func runVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = append(os.Environ(), "BREVIEW_NO_UPDATE_CHECK=1")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(out))
	if len(f) < 2 || f[0] != "breview" {
		return "", fmt.Errorf("unexpected --version output %q", strings.TrimSpace(string(out)))
	}
	return f[1], nil
}
