// Command breview serves a local review UI for GitHub PRs on Bruin pipeline repos.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/sabrikaragonen/breview/internal/ai"
	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/gitx"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/preflight"
	"github.com/sabrikaragonen/breview/internal/review"
	"github.com/sabrikaragonen/breview/internal/server"
	"github.com/sabrikaragonen/breview/internal/session"
	"github.com/sabrikaragonen/breview/internal/update"
	"github.com/sabrikaragonen/breview/internal/version"
)

const usage = `Usage:
  breview [flags]                      open the PR picker for the repo of the current directory
  breview [flags] <owner/repo>         open the PR picker for that repo
  breview [flags] <pr>                 open a PR directly
  breview [flags] --repo <path> --base <ref> --head <ref>
  breview update [--check] [--version vX.Y.Z] [--yes]   update breview itself

<pr> is a GitHub PR URL, owner/repo#123, or a bare number (repo taken from the current directory).

Environment:
  BREVIEW_REPO          default repository (owner/repo) for the PR picker
  BREVIEW_BRUIN_PATH    path to the bruin binary to use (default: bruin on PATH)
  BREVIEW_CACHE_DIR     base directory for the cache (default: the OS user cache dir)
  BREVIEW_CONFIG_DIR    base directory for config.json (default: the OS user config dir)
  BREVIEW_AI_PROVIDER   preferred AI summary provider: claude or codex (default: the first installed)
  BREVIEW_AI_CLAUDE_CMD, BREVIEW_AI_CODEX_CMD     path of the claude / codex CLI (default: on PATH)
  BREVIEW_AI_CLAUDE_MODEL, BREVIEW_AI_CODEX_MODEL model passed to the CLI (default: the CLI's own)
  BREVIEW_AI_TIMEOUT    seconds one AI summary may take (default 180)
  BREVIEW_NO_UPDATE_CHECK  set to 1 to disable update checks and automatic updates
  BREVIEW_NO_AUTO_UPDATE   set to 1 to keep the update notice but not update on start
  BREVIEW_HOSTED, BREVIEW_PUBLIC_URL, PORT   hosted mode, see docs/hosting.md

Flags:
`

func main() {
	if err := run(); err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "update" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runUpdate(ctx, os.Args[2:])
	}
	fs := flag.NewFlagSet("breview", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	host := fs.String("host", "127.0.0.1", "address to listen on (the API can write to GitHub as you: keep it loopback)")
	port := fs.Int("port", 7878, "port to serve on")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	asJSON := fs.Bool("json", false, "print the review JSON to stdout and exit")
	repoPath := fs.String("repo", "", "local mode: path to a git repository")
	baseRef := fs.String("base", "", "local mode: base ref")
	headRef := fs.String("head", "", "local mode: head ref")
	noUpdate := fs.Bool("no-update", false, "do not update breview automatically on this launch")
	hostedMode := fs.Bool("hosted", os.Getenv("BREVIEW_HOSTED") == "1", "serve many users, each sending their own GitHub token (see docs/hosting.md)")
	publicURL := fs.String("public-url", os.Getenv("BREVIEW_PUBLIC_URL"), "hosted mode: the URL users open (required unless --host is loopback)")
	showVersion := fs.Bool("version", false, "print version information and exit")
	// Parse flags interspersed with positional args (`breview <pr> --no-open`).
	var positional []string
	args := os.Args[1:]
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}

	if *showVersion {
		fmt.Println(version.String())
		return nil
	}
	if os.Getenv(update.EnvRestarted) != "" { // re-exec'd by an update: the tab is already open
		*noOpen = true
		_ = os.Unsetenv(update.EnvRestarted)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, "breview: "+f+"\n", a...) }

	if *hostedMode {
		if *repoPath != "" || *baseRef != "" || *headRef != "" || *asJSON || len(positional) > 0 {
			return errors.New("--hosted takes no PR or repository argument and no --repo, --base, --head or --json")
		}
		portSet := false
		fs.Visit(func(f *flag.Flag) { portSet = portSet || f.Name == "port" })
		return runHosted(ctx, hostedFlags{host: *host, port: *port, portSet: portSet, publicURL: *publicURL}, logf)
	}

	local := *repoPath != ""
	if local && (*baseRef == "" || *headRef == "" || len(positional) > 0) {
		return errors.New("local mode needs --repo, --base and --head (and no PR argument)")
	}
	if len(positional) > 1 {
		fs.Usage()
		return errors.New("expected at most one argument")
	}
	if *asJSON && !local && len(positional) != 1 {
		return errors.New("--json needs a PR argument")
	}
	su := newSelfUpdate(logf)
	if !*asJSON {
		su.auto(ctx, *noUpdate)
	}
	if err := preflight.Error(preflight.Check(ctx, preflight.DefaultEnv(os.Getenv), !local)); err != nil {
		return err
	}
	appdirs.MigrateLegacy(logf)

	var repoLocks session.KeyedMutex
	diskCache, cacheErr := review.DefaultDiskCache()
	if cacheErr != nil {
		logf("persistent review cache disabled (%v)", cacheErr)
	}
	computePR := newComputePR(&repoLocks, diskCache, cacheErr == nil)

	opts := server.Options{}
	opts.Config.Version = version.Version
	var initial *session.Key
	switch {
	case local:
		repo, pr, err := localPR(ctx, *repoPath, *baseRef, *headRef)
		if err != nil {
			return err
		}
		rev, err := review.Run(ctx, repo, pr, logf)
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(rev)
		}
		opts.Config.Local = true
		opts.Local = &session.Entry{Review: rev, Read: repo.Show, Git: &repo}
	default:
		if len(positional) == 1 && session.ValidRepo(positional[0]) {
			opts.Config.DefaultRepo = positional[0]
		} else if len(positional) == 1 {
			ref, err := github.ParseRef(positional[0])
			if err != nil {
				return err
			}
			if ref.Repo == "" {
				if ref.Repo, err = github.CurrentRepo(ctx); err != nil {
					return err
				}
			}
			initial = &session.Key{Repo: ref.Repo, Number: ref.Number}
			opts.Config.DefaultRepo = ref.Repo
			opts.Config.Initial = &server.Initial{Repo: ref.Repo, Number: ref.Number}
		} else if r := configuredRepo(); r != "" {
			opts.Config.DefaultRepo = r
		} else {
			cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			if r, err := github.CurrentRepo(cctx); err == nil {
				opts.Config.DefaultRepo = r
			} else {
				logf("no default repo (%v)", err)
			}
			cancel()
		}
		if *asJSON {
			e, err := computePR(ctx, *initial, nil, logf)
			if err != nil {
				return err
			}
			return printJSON(e.Review)
		}
		wireGitHub(ctx, &opts, computePR)
	}

	static, err := staticFS()
	if err != nil {
		return fmt.Errorf("load embedded frontend: %w", err)
	}
	opts.Static = static
	opts.AI = newAIService(ctx, logf)
	opts.Host, opts.Port = *host, *port
	if !isLoopbackHost(*host) {
		logf("warning: listening on %s; anyone who can reach it can comment on GitHub as you", *host)
	}
	if initial != nil {
		go func() { _, _ = opts.Sessions.Review(ctx, *initial, false) }() // warm up
	}
	serveCtx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	su.cancel = stopServing
	su.pinPort = *port == 0
	opts.Update, opts.Restart = su.svc, su.restart
	err = server.Serve(serveCtx, net.JoinHostPort(*host, strconv.Itoa(*port)), server.New(opts), func(a net.Addr) {
		url := "http://" + a.String()
		if initial != nil {
			url += "/?repo=" + initial.Repo + "&pr=" + strconv.Itoa(initial.Number)
		}
		logf("serving at %s (Ctrl+C to stop)", url)
		if !*noOpen {
			openBrowser(url)
		}
		su.started(ctx, a)
	})
	if err != nil && !su.restarting() { // a slow connection must not block a requested restart
		return err
	}
	return su.reexec()
}

// newComputePR returns the computation behind one review in PR mode.
func newComputePR(repoLocks *session.KeyedMutex, diskCache review.DiskCache, useDisk bool) session.ComputeFunc {
	// computePR does not hold a repo-wide lock: the clone-mutating git steps
	// (fetch, worktree add/remove) lock individually, so parsing of different
	// PRs of one repo runs concurrently in their own worktree directories.
	return func(ctx context.Context, key session.Key, meta any, logf func(string, ...any)) (session.Entry, error) {
		info, ok := meta.(github.PRInfo)
		if !ok {
			t0 := time.Now()
			var err error
			if info, err = github.GetPR(ctx, github.PRRef{Repo: key.Repo, Number: key.Number}); err != nil {
				return session.Entry{}, err
			}
			logf("loaded PR metadata (%.2fs)", time.Since(t0).Seconds())
		}
		lock := func() func() { return repoLocks.Lock(key.Repo) }
		repo, pr, err := github.Prepare(ctx, info, lock, logf)
		if err != nil {
			return session.Entry{}, err
		}
		if useDisk && !session.Refreshing(ctx) {
			if mb, err := repo.MergeBase(ctx, pr.BaseSha, pr.HeadSha); err == nil {
				if rev, ok := diskCache.Load(key.Repo, key.Number, pr.HeadSha, mb); ok {
					logf("loaded review from the disk cache")
					return session.Entry{Review: rev, Read: repo.Show, Git: &repo}, nil
				}
			}
		}
		rev, err := review.Run(ctx, repo, pr, logf)
		if err != nil {
			return session.Entry{}, err
		}
		if useDisk {
			if err := diskCache.Store(key.Repo, key.Number, rev.PR.HeadSha, rev.PR.MergeBaseSha, rev); err != nil {
				logf("could not write the disk cache: %v", err)
			}
		}
		return session.Entry{Review: rev, Read: repo.Show, Git: &repo}, nil
	}
}

// wireGitHub connects the PR-mode endpoints to GitHub.
func wireGitHub(ctx context.Context, opts *server.Options, computePR session.ComputeFunc) {
	opts.Sessions = session.NewManager(ctx, computePR, func(ctx context.Context, k session.Key) (string, any, error) {
		info, err := github.GetPR(ctx, github.PRRef{Repo: k.Repo, Number: k.Number})
		return info.HeadSha, info, err
	})
	opts.ListPRs = github.ListPRs
	opts.Checks = func(ctx context.Context, repo string, number int) (model.Checks, error) {
		return github.GetChecks(ctx, github.RunGraphQL, repo, number)
	}
	opts.Conversation = func(ctx context.Context, repo string, number int) (model.Conversation, error) {
		return github.GetConversation(ctx, github.RunGraphQL, repo, number)
	}
	gql := github.RunGraphQL
	opts.Repos = func(ctx context.Context) (model.RepoList, error) { return github.ListRepos(ctx, gql) }
	if d, err := appdirs.Cache(); err == nil {
		opts.ReposCacheFile = filepath.Join(d, "repos.json")
	}
	opts.SearchPRs = func(ctx context.Context, p github.SearchParams, repos model.RepoList) (model.PRSearchResult, error) {
		return github.SearchPRs(ctx, gql, p, repos)
	}
	opts.AddComment = func(ctx context.Context, repo string, n int, body string) (model.Comment, error) {
		return github.AddComment(ctx, gql, repo, n, body)
	}
	opts.AddThread = func(ctx context.Context, repo string, n int, t model.NewThread) (model.Thread, error) {
		return github.AddThread(ctx, gql, repo, n, t)
	}
	opts.ReplyThread = func(ctx context.Context, repo string, n int, threadID, body string) (model.Comment, error) {
		return github.ReplyToThread(ctx, gql, repo, n, threadID, body)
	}
	opts.ResolveThread = func(ctx context.Context, _ string, _ int, threadID string, resolved bool) (model.ThreadResolution, error) {
		return github.ResolveThread(ctx, gql, threadID, resolved)
	}
	opts.SubmitReview = func(ctx context.Context, repo string, n int, in model.ReviewSubmission) (model.ReviewResult, error) {
		return github.SubmitReview(ctx, gql, repo, n, in)
	}
	opts.Viewer = func(ctx context.Context) (string, error) { return github.Viewer(ctx, gql) }
}

// newAIService wires the AI summary feature: the agent CLIs found on PATH and
// the "ai" settings of config.json / BREVIEW_AI_* variables.
func newAIService(ctx context.Context, logf func(string, ...any)) *ai.Service {
	cfgDir, _ := appdirs.Config()
	cache, err := ai.DefaultCache()
	if err != nil {
		logf("AI summary cache disabled (%v)", err)
	}
	return ai.New(ctx, ai.LoadSettings(cfgDir, os.Getenv), cache, ai.DefaultEnv())
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func localPR(ctx context.Context, path, base, head string) (gitx.Repo, model.PR, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	repo := gitx.Repo{Dir: path}
	baseSha, err := repo.Rev(ctx, base)
	if err != nil {
		return repo, model.PR{}, fmt.Errorf("resolve --base: %w", err)
	}
	headSha, err := repo.Rev(ctx, head)
	if err != nil {
		return repo, model.PR{}, fmt.Errorf("resolve --head: %w", err)
	}
	return repo, model.PR{
		Title: fmt.Sprintf("%s...%s", base, head), Repo: path, State: "LOCAL",
		BaseRef: base, HeadRef: head, BaseSha: baseSha, HeadSha: headSha,
	}, nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

// configuredRepo returns the user's preferred default repository: the
// BREVIEW_REPO environment variable, or "defaultRepo" in
// <UserConfigDir>/breview/config.json. It returns "" when neither is
// set or the value is not a valid "owner/repo".
func configuredRepo() string {
	if r := os.Getenv("BREVIEW_REPO"); session.ValidRepo(r) {
		return r
	}
	dir, err := appdirs.Config()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		DefaultRepo string `json:"defaultRepo"`
	}
	if json.Unmarshal(data, &cfg) != nil || !session.ValidRepo(cfg.DefaultRepo) {
		return ""
	}
	return cfg.DefaultRepo
}
