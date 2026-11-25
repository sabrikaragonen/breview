package github

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func capture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodeChecksFailureFixture(t *testing.T) {
	c, err := DecodeChecks(capture(t, "checks-failure"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Overall != model.ChecksFailure || c.Mergeable != "MERGEABLE" || c.ReviewDecision != "REVIEW_REQUIRED" || len(c.Checks) != 9 {
		t.Fatalf("overall=%s mergeable=%s decision=%s n=%d", c.Overall, c.Mergeable, c.ReviewDecision, len(c.Checks))
	}
	// failing first (failure then cancelled by workflow/name), skipped before success.
	var order []string
	for _, ck := range c.Checks[:3] {
		order = append(order, ck.Name+"="+ck.Conclusion)
	}
	if got := strings.Join(order, "|"); got != "test (blacksmith-4vcpu-ubuntu-2404)=failure|test (blacksmith-4vcpu-windows-2025)=cancelled|Docker Build=skipped" {
		t.Errorf("order = %s", got)
	}
	first := c.Checks[0]
	if first.Status != "completed" || first.Workflow != "CI Checks" || !strings.HasPrefix(first.URL, "https://github.com/bruin-data/bruin/actions/runs/") ||
		first.StartedAt == "" || first.CompletedAt == "" || first.IsRequired {
		t.Errorf("first = %+v", first)
	}
	for _, ck := range c.Checks {
		if ck.Name == "Greptile Review" && ck.Workflow != "Greptile Apps" {
			t.Errorf("a check run without a workflow falls back to its app: %+v", ck)
		}
	}
}

func TestDecodeChecksSuccessAndNone(t *testing.T) {
	c, err := DecodeChecks(capture(t, "checks-success"))
	if err != nil || c.Overall != model.ChecksSuccess {
		t.Fatalf("%v %+v", err, c.Overall)
	}
	if c.Checks[len(c.Checks)-1].Conclusion != "success" || c.ReviewDecision != "APPROVED" {
		t.Errorf("%+v", c.Checks)
	}
	c, err = DecodeChecks(capture(t, "checks-none"))
	if err != nil || c.Overall != model.ChecksNone || c.Checks == nil || len(c.Checks) != 0 {
		t.Fatalf("%v %+v", err, c)
	}
}

// A hand-written page (no real PR had a pending run or a legacy status when
// this was written) in the exact shape of the live schema.
const pendingPage = `{"data":{"repository":{"pullRequest":{"mergeable":"CONFLICTING","reviewDecision":null,"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":false,"endCursor":"x"},"nodes":[
 {"__typename":"CheckRun","name":"build","status":"IN_PROGRESS","conclusion":null,"detailsUrl":"https://example.test/1","startedAt":"2026-01-01T00:00:00Z","completedAt":null,"isRequired":true,"checkSuite":{"app":{"name":"GitHub Actions"},"workflowRun":{"workflow":{"name":"CI"}}}},
 {"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"https://example.test/2","startedAt":"2026-01-01T00:00:00Z","completedAt":"2026-01-01T00:01:00Z","isRequired":false,"checkSuite":{"app":{"name":"GitHub Actions"},"workflowRun":{"workflow":{"name":"CI"}}}},
 {"__typename":"StatusContext","context":"ci/legacy","state":"PENDING","targetUrl":"https://example.test/3","createdAt":"2026-01-01T00:00:00Z","isRequired":false},
 {"__typename":"StatusContext","context":"ci/old","state":"ERROR","targetUrl":null,"createdAt":"2026-01-01T00:00:00Z","isRequired":false},
 {"__typename":"SomethingNew","name":"ignored"}
]}}}}]}}}}}`

func TestDecodeChecksStatusContextAndPending(t *testing.T) {
	c, err := DecodeChecks([]byte(pendingPage))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Checks) != 4 || c.Mergeable != "CONFLICTING" || c.ReviewDecision != "" {
		t.Fatalf("%+v", c)
	}
	if c.Overall != model.ChecksFailure {
		t.Errorf("a legacy ERROR status fails the PR: %s", c.Overall)
	}
	by := map[string]model.Check{}
	for _, ck := range c.Checks {
		by[ck.Name] = ck
	}
	if ck := by["ci/legacy"]; ck.Status != "pending" || ck.Conclusion != "" || ck.URL == "" || ck.Workflow != "" {
		t.Errorf("legacy pending: %+v", ck)
	}
	if ck := by["ci/old"]; ck.Status != "completed" || ck.Conclusion != "failure" {
		t.Errorf("legacy error: %+v", ck)
	}
	if ck := by["build"]; ck.Status != "in_progress" || ck.Conclusion != "" || !ck.IsRequired || ck.CompletedAt != "" {
		t.Errorf("running build: %+v", ck)
	}
}

func TestOverall(t *testing.T) {
	ck := func(status, conclusion string) model.Check {
		return model.Check{Status: status, Conclusion: conclusion}
	}
	done := func(conclusion string) model.Check { return ck("completed", conclusion) }
	for name, tc := range map[string]struct {
		in   []model.Check
		want string
	}{
		"none":                 {nil, model.ChecksNone},
		"success":              {[]model.Check{done("success"), done("skipped")}, model.ChecksSuccess},
		"only skipped":         {[]model.Check{done("skipped"), done("neutral")}, model.ChecksNeutral},
		"pending":              {[]model.Check{done("success"), ck("queued", "")}, model.ChecksPending},
		"failure beats":        {[]model.Check{ck("in_progress", ""), done("failure"), done("success")}, model.ChecksFailure},
		"cancelled is failing": {[]model.Check{done("success"), done("cancelled")}, model.ChecksFailure},
		"timed out":            {[]model.Check{done("timed_out")}, model.ChecksFailure},
		"action required":      {[]model.Check{done("action_required")}, model.ChecksFailure},
	} {
		if got := Overall(tc.in); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestDecodeChecksErrors(t *testing.T) {
	for name, in := range map[string]string{
		"graphql error": `{"errors":[{"message":"Could not resolve to a PullRequest"}],"data":{"repository":{"pullRequest":null}}}`,
		"not found":     `{"data":{"repository":null}}`,
		"garbage":       `nope`,
	} {
		if _, err := DecodeChecks([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestGetChecksFollowsCursorsAndPassesVariables(t *testing.T) {
	page := func(name string, more bool) []byte {
		next := "false"
		if more {
			next = "true"
		}
		return []byte(`{"data":{"repository":{"pullRequest":{"mergeable":"MERGEABLE","reviewDecision":"APPROVED","commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{"hasNextPage":` + next + `,"endCursor":"c1"},"nodes":[{"__typename":"CheckRun","name":"` + name + `","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"u","startedAt":"s","completedAt":"e","isRequired":false,"checkSuite":null}]}}}}]}}}}}`)
	}
	var seen []map[string]string
	run := func(_ context.Context, q string, vars map[string]string) ([]byte, error) {
		if !strings.Contains(q, "statusCheckRollup") || strings.Contains(q, "mutation") {
			t.Errorf("unexpected query: %s", q)
		}
		cp := map[string]string{}
		for k, v := range vars {
			cp[k] = v
		}
		seen = append(seen, cp)
		if len(seen) == 1 {
			return page("a", true), nil
		}
		return page("b", false), nil
	}
	c, err := GetChecks(context.Background(), run, "o/r", 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Checks) != 2 || len(seen) != 2 || seen[0]["owner"] != "o" || seen[0]["name"] != "r" || seen[0]["number"] != "7" ||
		seen[0]["cc"] != "" || seen[1]["cc"] != "c1" {
		t.Errorf("checks=%d vars=%v", len(c.Checks), seen)
	}
	boom := func(context.Context, string, map[string]string) ([]byte, error) { return nil, errors.New("gh down") }
	if _, err := GetChecks(context.Background(), boom, "o/r", 1); err == nil || !strings.Contains(err.Error(), "gh down") {
		t.Errorf("err = %v", err)
	}
	if _, err := GetChecks(context.Background(), boom, "bad", 1); err == nil {
		t.Error("invalid repo")
	}
}
