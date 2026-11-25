package ai

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Invocation is one run of a CLI.
type Invocation struct {
	Path  string
	Args  []string
	Stdin string
	Dir   string // empty temporary directory used as the working directory
}

// Runner runs an Invocation to completion, calling onLine for every line of
// stdout as it arrives. It returns the tail of stderr and the run's error. A
// Runner must stop when ctx ends. Tests inject a fake.
type Runner func(ctx context.Context, inv Invocation, onLine func([]byte)) (stderr string, err error)

const (
	maxLineBytes  = 16 << 20
	maxStderrTail = 2048
	killGrace     = 3 * time.Second
)

// ExecRunner runs the real process. Credentials that give access to GitHub are
// removed from its environment; everything else (HOME, the CLI's own login) is kept.
func ExecRunner(ctx context.Context, inv Invocation, onLine func([]byte)) (string, error) {
	cmd := exec.CommandContext(ctx, inv.Path, inv.Args...)
	cmd.Dir = inv.Dir
	cmd.Stdin = strings.NewReader(inv.Stdin)
	cmd.Env = cleanEnv(os.Environ())
	cmd.WaitDelay = killGrace
	setProcessGroup(cmd)
	var errBuf tailBuffer
	cmd.Stderr = &errBuf
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), maxLineBytes)
	for sc.Scan() {
		onLine(sc.Bytes())
	}
	scanErr := sc.Err()
	if scanErr != nil {
		_, _ = io.Copy(io.Discard, out) // let the process finish writing
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return errBuf.String(), ctx.Err()
	}
	if waitErr == nil && scanErr != nil {
		waitErr = fmt.Errorf("read output: %w", scanErr)
	}
	return errBuf.String(), waitErr
}

func cleanEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// tailBuffer keeps the last maxStderrTail bytes written to it.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > maxStderrTail {
		t.b = t.b[len(t.b)-maxStderrTail:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(bytes.TrimSpace(t.b)) }

// versionOf runs `path --version` and returns its first line.
func versionOf(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line), nil
}
