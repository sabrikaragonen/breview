package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sabrikaragonen/breview/internal/appdirs"
	"github.com/sabrikaragonen/breview/internal/auth"
	"github.com/sabrikaragonen/breview/internal/github"
	"github.com/sabrikaragonen/breview/internal/hosted"
	"github.com/sabrikaragonen/breview/internal/preflight"
	"github.com/sabrikaragonen/breview/internal/review"
	"github.com/sabrikaragonen/breview/internal/server"
	"github.com/sabrikaragonen/breview/internal/session"
	"github.com/sabrikaragonen/breview/internal/version"
)

type hostedFlags struct {
	host      string
	port      int
	portSet   bool
	publicURL string
}

// hostedSettings are the flags and environment of a hosted server, validated.
type hostedSettings struct {
	host                                        string
	port                                        int
	publicURL                                   *url.URL
	maxReviews, maxReviewsPerToken              int
	rateBurst                                   int
	rate                                        float64
	subprocessTimeout, cloneTimeout, runTimeout time.Duration
	cacheMaxBytes                               int64
}

func loadHostedSettings(f hostedFlags, getenv func(string) string) (hostedSettings, error) {
	s := hostedSettings{host: f.host, port: f.port}
	var errs []error
	num := func(name string, def int) int {
		v := getenv(name)
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			errs = append(errs, fmt.Errorf("%s must be a positive integer, not %q", name, v))
			return def
		}
		return n
	}
	seconds := func(name string, def int) time.Duration { return time.Duration(num(name, def)) * time.Second }
	if !f.portSet {
		s.port = num("PORT", f.port)
	}
	s.maxReviews = num("BREVIEW_MAX_REVIEWS", 4)
	s.maxReviewsPerToken = num("BREVIEW_MAX_REVIEWS_PER_TOKEN", 2)
	s.rate = float64(num("BREVIEW_RATE_LIMIT", 10))
	s.rateBurst = num("BREVIEW_RATE_BURST", 60)
	s.subprocessTimeout = seconds("BREVIEW_SUBPROCESS_TIMEOUT", 120)
	s.cloneTimeout = seconds("BREVIEW_CLONE_TIMEOUT", 900)
	s.runTimeout = seconds("BREVIEW_REVIEW_TIMEOUT", 1200)
	s.cacheMaxBytes = int64(num("BREVIEW_CACHE_MAX_MB", 5120)) << 20
	if f.publicURL != "" {
		u, err := url.Parse(f.publicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			errs = append(errs, fmt.Errorf("--public-url must look like https://breview.example.com (no path), not %q", f.publicURL))
		} else {
			s.publicURL = u
		}
	} else if !isLoopbackHost(f.host) {
		errs = append(errs, fmt.Errorf("--hosted on %q needs --public-url (or BREVIEW_PUBLIC_URL): the URL users open, used to accept Host and Origin headers", f.host))
	}
	return s, errors.Join(errs...)
}

// hostedOptions builds the server options of hosted mode. It switches the
// process to hosted mode; cleanup undoes that and removes its temp directory.
func hostedOptions(ctx context.Context, cfg hostedSettings, logf func(string, ...any)) (opts server.Options, cleanup func(), err error) {
	home, err := os.MkdirTemp("", "breview-home-*")
	if err != nil {
		return opts, nil, fmt.Errorf("create the empty home directory: %w", err)
	}
	restore := auth.EnableHosted(auth.Hosted{Home: home, Timeout: cfg.subprocessTimeout, CloneTimeout: cfg.cloneTimeout})
	cleanup = func() { restore(); _ = os.RemoveAll(home) }

	dir, err := appdirs.Cache()
	if err != nil {
		cleanup()
		return opts, nil, fmt.Errorf("locate cache dir: %w", err)
	}
	cache := &hosted.Cache{Dir: dir, MaxBytes: cfg.cacheMaxBytes}
	slots := hosted.NewSlots(cfg.maxReviews, cfg.maxReviewsPerToken)
	var repoLocks session.KeyedMutex
	compute := newComputePR(&repoLocks, review.DiskCache{Dir: filepath.Join(dir, "reviews")}, true)
	limited := func(ctx context.Context, key session.Key, meta any, logf func(string, ...any)) (session.Entry, error) {
		ctx, cancel := context.WithTimeout(ctx, cfg.runTimeout)
		defer cancel()
		release, err := slots.Acquire(ctx, auth.Owner(ctx), func() { logf("waiting for a free slot") })
		if err != nil {
			return session.Entry{}, err
		}
		defer release()
		done := cache.Use(key.Repo)
		defer func() {
			done()
			go cache.Sweep()
		}()
		return compute(ctx, key, meta, logf)
	}

	opts.Config.Version = version.Version
	wireGitHub(ctx, &opts, limited)
	opts.ReposCacheFile, opts.Viewer = "", nil
	opts.Sessions.Isolate(session.Isolation{
		Owner: auth.Owner,
		Carry: auth.Carry,
		Valid: func(e session.Entry) bool {
			if e.Git == nil {
				return true
			}
			_, err := os.Stat(filepath.Join(e.Git.Dir, ".git"))
			return err == nil // evicted clones are rebuilt
		},
		MaxEntries: 200,
		MaxStatus:  1000,
	})
	opts.Hosted = &server.Hosted{
		PublicURL:    cfg.publicURL,
		Authenticate: github.AuthUser,
		CanRead: func(ctx context.Context, repo string) error {
			id, err := github.CheckRepo(ctx, repo)
			if err != nil {
				return err
			}
			return cache.Identify(repo, id)
		},
		Rate:  cfg.rate,
		Burst: cfg.rateBurst,
	}
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			cache.Sweep()
			select {
			case <-t.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return opts, cleanup, nil
}

// runHosted serves breview for many users. There is no machine login, no AI
// summary, no self-update and no default repository.
func runHosted(ctx context.Context, f hostedFlags, logf func(string, ...any)) error {
	cfg, err := loadHostedSettings(f, os.Getenv)
	if err != nil {
		return err
	}
	problems := preflight.Check(ctx, preflight.DefaultEnv(os.Getenv), false)
	if _, err := exec.LookPath("gh"); err != nil {
		problems = append(problems, "gh (GitHub CLI) was not found on PATH: install it from https://cli.github.com")
	}
	if err := preflight.Error(problems); err != nil {
		return err
	}
	opts, cleanup, err := hostedOptions(ctx, cfg, logf)
	if err != nil {
		return err
	}
	defer cleanup()
	static, err := staticFS()
	if err != nil {
		return fmt.Errorf("load embedded frontend: %w", err)
	}
	opts.Static = static
	opts.Host, opts.Port = cfg.host, cfg.port
	return server.Serve(ctx, net.JoinHostPort(cfg.host, strconv.Itoa(cfg.port)), server.New(opts), func(a net.Addr) {
		at := "http://" + a.String()
		if cfg.publicURL != nil {
			at = cfg.publicURL.String() + " (listening on " + a.String() + ")"
		}
		logf("hosted mode, serving at %s", at)
	})
}
