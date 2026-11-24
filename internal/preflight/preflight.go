// Package preflight checks, once at startup, that the external tools breview
// shells out to are present, and turns each gap into one actionable line.
package preflight

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/sabrikaragonen/breview/internal/bruin"
)

// Env holds the injectable lookups.
type Env struct {
	LookPath func(string) (string, error)
	Getenv   func(string) string
	// GHAuth reports whether `gh auth status` succeeds.
	GHAuth func(ctx context.Context) error
}

// DefaultEnv uses the real PATH and a `gh auth status` subprocess.
func DefaultEnv(getenv func(string) string) Env {
	return Env{
		LookPath: exec.LookPath,
		Getenv:   getenv,
		GHAuth: func(ctx context.Context) error {
			return exec.CommandContext(ctx, "gh", "auth", "status").Run()
		},
	}
}

// Timeout bounds the whole check.
const Timeout = 5 * time.Second

// Check returns one message per problem, in a stable order (git, gh, bruin).
// gh (and its login) is only required when needGH is true (PR mode).
func Check(ctx context.Context, env Env, needGH bool) []string {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()

	var git, gh, bru string
	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	run(func() {
		if _, err := env.LookPath("git"); err != nil {
			git = "git was not found on PATH: install it from https://git-scm.com/downloads"
		}
	})
	if needGH {
		run(func() {
			if _, err := env.LookPath("gh"); err != nil {
				gh = "gh (GitHub CLI) was not found on PATH: install it from https://cli.github.com, then run `gh auth login`"
				return
			}
			if err := env.GHAuth(ctx); err != nil {
				if ctx.Err() != nil {
					gh = "`gh auth status` timed out: run it yourself to check your login (`gh auth login` if needed)"
				} else {
					gh = "gh is not authenticated: run `gh auth login`"
				}
			}
		})
	}
	run(func() {
		if _, err := bruin.ResolveBinary(env.Getenv, env.LookPath); err != nil {
			bru = err.Error()
		}
	})
	wg.Wait()

	var out []string
	for _, m := range []string{git, gh, bru} {
		if m != "" {
			out = append(out, m)
		}
	}
	return out
}

// Error formats the problems for display, or returns nil when there are none.
func Error(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("missing requirements:\n  - %s", strings.Join(problems, "\n  - "))
}
