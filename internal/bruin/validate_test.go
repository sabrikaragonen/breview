package bruin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "validate", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodeValidateFixtures(t *testing.T) {
	tests := []struct {
		file string
		want []ValidateIssue
	}{
		{"clean.json", []ValidateIssue{}},
		{"nested-pipelines.json", []ValidateIssue{}},
		{"missing-upstream.json", []ValidateIssue{{
			Pipeline: "integration_test_missing", Asset: "nonexistent",
			Description: "Dependency 'non_existent' does not exist", Context: []string{}, Severity: SeverityCritical,
		}}},
		{"malformed-sql.json", []ValidateIssue{{
			Pipeline: "integration_test_malformed", Asset: "malformed",
			Description: "failed to get missing dependencies: failed to get used tables: Error tokenizing 'S_ELECT_ !! 1 GROUP BY'",
			Context:     []string{}, Severity: SeverityWarning,
		}}},
		{"cycle.json", []ValidateIssue{{
			Pipeline: "cyc", Asset: PipelineLevelAsset,
			Description: "The pipeline has a cycle with dependencies, make sure there are no cyclic dependencies",
			Context:     []string{"y ➜ x", "x ➜ y"}, Severity: SeverityCritical,
		}}},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			got, err := DecodeValidate(fixture(t, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d issues, want %d: %+v", len(got), len(tc.want), got)
			}
			for i := range got {
				g, w := got[i], tc.want[i]
				if g.Pipeline != w.Pipeline || g.Asset != w.Asset || g.Description != w.Description ||
					g.Severity != w.Severity || !slices.Equal(g.Context, w.Context) {
					t.Errorf("issue %d: got %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestDecodeValidateMultipleIssuesAndContext(t *testing.T) {
	got, err := DecodeValidate(fixture(t, "context.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	var warn *ValidateIssue
	for i := range got {
		if got[i].Severity == SeverityWarning {
			warn = &got[i]
		}
	}
	if warn == nil || warn.Asset != "ds.b" || !slices.Equal(warn.Context, []string{"ds.a"}) {
		t.Errorf("warning: %+v", warn)
	}

	got, err = DecodeValidate(fixture(t, "time-interval.json"))
	if err != nil || len(got) != 2 {
		t.Fatalf("time-interval: %v %+v", err, got)
	}
}

func TestDecodeValidateErrors(t *testing.T) {
	_, err := DecodeValidate(fixture(t, "load-error.json"))
	if err == nil || !strings.Contains(err.Error(), "error creating asset from file") {
		t.Errorf("load error: %v", err)
	}
	for name, in := range map[string]string{"empty": "", "garbage": "not json", "object without error": "{}", "truncated": "[{"} {
		if _, err := DecodeValidate([]byte(in)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestInferRule(t *testing.T) {
	for desc, want := range map[string]string{
		"Dependency 'non_existent' does not exist":                                                       "dependency-exists",
		"The pipeline has a cycle with dependencies, make sure there are none":                           "acyclic-pipeline",
		"There are some tables that are referenced in the query but not included in the 'depends' list.": "used-tables-in-depends",
		"start date 2026-11-25 is after end date 2026-11-23 for asset x":                                 "valid-time-interval",
		"Hooks are currently supported only for SQL assets. Hooks defined on Python assets are ignored.": "script-hooks-unsupported",
		"something nobody has seen": "validate",
	} {
		if got := InferRule(desc); got != want {
			t.Errorf("InferRule(%q) = %q, want %q", desc, got, want)
		}
	}
}

func TestValidateArgsAvoidNetworkAndCredentials(t *testing.T) {
	args := ValidateArgs("/w/p", "/tmp/c.yml")
	for _, must := range []string{"--fast", "--config-file", "/tmp/c.yml", "json"} {
		if !slices.Contains(args, must) {
			t.Errorf("args %v lack %q", args, must)
		}
	}
}

// fake returns a ValidateRunner keyed by the last path element of the directory.
func fake(m map[string]func(ctx context.Context) ([]byte, error)) ValidateRunner {
	return func(ctx context.Context, _ string, args []string, dir string) ([]byte, error) {
		return m[filepath.Base(dir)](ctx)
	}
}

func TestValidateDirsFakeRunner(t *testing.T) {
	root := t.TempDir()
	missing := string(fixture(t, "missing-upstream.json"))
	run := fake(map[string]func(context.Context) ([]byte, error){
		"ok": func(context.Context) ([]byte, error) { return []byte(missing), nil },
		"loaderr": func(context.Context) ([]byte, error) {
			return fixture(t, "load-error.json"), errors.New("exit status 1")
		},
		"crash": func(context.Context) ([]byte, error) { return nil, errors.New("signal: killed") },
		"panic": func(context.Context) ([]byte, error) { panic("boom") },
		"hang": func(ctx context.Context) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"abs": func(context.Context) ([]byte, error) {
			return []byte(`{"error":"cannot read ` + root + `/abs/assets/a.sql"}`), errors.New("exit status 1")
		},
	})
	dirs := []string{"ok", "loaderr", "crash", "panic", "hang", "abs"}
	got := ValidateDirs(context.Background(), root, dirs, ValidateOpts{
		Bin: "bruin", Run: run, Timeout: 100 * time.Millisecond, Workers: 2,
	})
	if len(got) != len(dirs) {
		t.Fatalf("got %d results", len(got))
	}
	by := map[string]ValidateResult{}
	for _, r := range got {
		by[r.Dir] = r
	}
	if r := by["ok"]; r.Err != "" || len(r.Issues) != 1 {
		t.Errorf("ok: %+v", r)
	}
	if r := by["loaderr"]; !strings.Contains(r.Err, "error creating asset") {
		t.Errorf("loaderr: %+v", r)
	}
	if r := by["crash"]; !strings.Contains(r.Err, "signal: killed") || len(r.Issues) != 0 {
		t.Errorf("crash: %+v", r)
	}
	if r := by["panic"]; !strings.Contains(r.Err, "crashed") {
		t.Errorf("panic: %+v", r)
	}
	if r := by["hang"]; !strings.Contains(r.Err, "timed out") {
		t.Errorf("hang: %+v", r)
	}
	if r := by["abs"]; strings.Contains(r.Err, root) || !strings.Contains(r.Err, "abs/assets/a.sql") {
		t.Errorf("temp dir not stripped: %q", r.Err)
	}
}

func TestValidateDirsBoundsConcurrency(t *testing.T) {
	var cur, peak int32
	var mu = make(chan struct{}, 1)
	run := func(ctx context.Context, _ string, _ []string, _ string) ([]byte, error) {
		mu <- struct{}{}
		cur++
		peak = max(peak, cur)
		<-mu
		time.Sleep(10 * time.Millisecond)
		mu <- struct{}{}
		cur--
		<-mu
		return []byte("[]"), nil
	}
	dirs := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	got := ValidateDirs(context.Background(), t.TempDir(), dirs, ValidateOpts{Bin: "bruin", Run: run, Workers: 3})
	for _, r := range got {
		if r.Err != "" {
			t.Fatalf("%+v", r)
		}
	}
	if peak > 3 || peak < 2 {
		t.Errorf("peak concurrency %d, want 2..3", peak)
	}
}

func TestValidateDirsNoBinary(t *testing.T) {
	t.Setenv(EnvPath, "/definitely/not/bruin")
	got := ValidateDirs(context.Background(), t.TempDir(), []string{"a"}, ValidateOpts{})
	if got[0].Err == "" {
		t.Error("expected a per-pipeline error when bruin cannot be resolved")
	}
}
