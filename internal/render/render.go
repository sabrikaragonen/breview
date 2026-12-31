// Package render renders Bruin SQL assets (Jinja applied) with `bruin render`
// and diffs the result between two checkouts.
//
// Rendering needs no credentials and no network: `bruin render` only expands
// templates (variables, macros, includes) and, unless --raw-query is given,
// wraps the query in the materialization statements of the asset's platform.
package render

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sabrikaragonen/breview/internal/auth"
)

// Fixed render window. Using the same dates on both sides keeps the output
// deterministic and keeps date-only differences out of the diff.
const (
	StartDate = "2024-01-01 00:00:00"
	EndDate   = "2024-01-01 23:59:59.999999"
)

// Mode selects what is rendered.
type Mode int

const (
	// Query is the user's query with Jinja applied (`bruin render --raw-query`).
	Query Mode = iota
	// Statement is the final statement bruin would send: the query wrapped in
	// the materialization boilerplate (MERGE, CREATE TABLE ...).
	Statement
)

// Asset renders the SQL asset whose definition file is assetPath (absolute).
// It is run from the pipeline directory pipelineDir (absolute). The error text
// is the message bruin reported.
func Asset(ctx context.Context, bin, pipelineDir, assetPath string, mode Mode, timeout time.Duration) (string, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	args := []string{"render", "--output", "json", "--start-date", StartDate, "--end-date", EndDate}
	if mode == Query {
		args = append(args, "--raw-query")
	}
	args = append(args, assetPath)
	cmd, done := auth.Command(ctx, auth.Bruin, bin, args...)
	defer done()
	cmd.Dir = pipelineDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("render timed out after %s", timeout)
		}
		return "", ctx.Err()
	}
	var out struct {
		Query string `json:"query"`
		Error string `json:"error"`
	}
	if jerr := json.Unmarshal(stdout.Bytes(), &out); jerr == nil {
		if out.Error != "" {
			return "", errors.New(cleanError(out.Error, pipelineDir))
		}
		if runErr == nil {
			return Normalize(out.Query), nil
		}
	}
	msg := strings.TrimSpace(stderr.String())
	if msg == "" {
		msg = strings.TrimSpace(stdout.String())
	}
	if msg == "" && runErr != nil {
		msg = runErr.Error()
	}
	return "", errors.New(cleanError(msg, pipelineDir))
}

// cleanError keeps the first lines of a render error and hides the temporary
// checkout path.
func cleanError(msg, dir string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		msg = strings.ReplaceAll(msg, resolved, ".")
	}
	msg = strings.ReplaceAll(msg, dir, ".")
	msg = strings.TrimSpace(msg)
	const maxLen = 1200
	if len(msg) > maxLen {
		msg = msg[:maxLen] + "…"
	}
	return msg
}

var tmpNameRe = regexp.MustCompile(`__bruin_[a-z_]*?tmp_([a-z0-9]{8})\b`)

// Normalize replaces the random identifier bruin puts in temporary table and
// variable names of materialization statements, so two renders of the same
// asset are identical.
func Normalize(sql string) string {
	for _, m := range tmpNameRe.FindAllStringSubmatch(sql, -1) {
		sql = strings.ReplaceAll(sql, m[1], "xxxxxxxx")
	}
	return sql
}
