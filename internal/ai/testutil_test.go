package ai

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

func ptr[T any](v T) *T { return &v }

// sampleReview has two changed assets (one with a code/definition split), one impacted and one unchanged neighbour.
func sampleReview() model.Review {
	return model.Review{
		PR:        model.PR{Number: 7, Title: "Fix revenue join", Author: "ada", Body: "Joins orders to customers on the right key.", BaseRef: "main", HeadRef: "fix-join", HeadSha: "abc123"},
		Summary:   model.Summary{Assets: model.AssetCounts{Modified: 2, Impacted: 1}, FilesChanged: 4},
		Pipelines: []model.Pipeline{{ID: "p1", Name: "sales", Path: "pipelines/sales", Status: model.Modified}},
		Nodes: []model.Node{
			{
				ID: "n_orders", Name: "sales.orders", PipelineID: ptr("p1"), Type: "bq.sql", Status: model.Modified, Path: "pipelines/sales/assets/orders.sql",
				After:   &model.AssetInfo{Description: "All orders", Connection: "bq", Materialization: "table", Columns: 3, Checks: 1},
				Changes: &model.AssetChanges{Fields: []model.FieldChange{{Field: "materialization", Before: "view", After: "table"}}, Upstreams: model.UpstreamChanges{Added: []string{"raw.customers"}}},
				Files: []model.FileDiff{{
					Path: "pipelines/sales/assets/orders.sql", Status: "modified", Additions: 2, Deletions: 1, Patch: "full patch",
					Sections: []model.DiffSection{
						{Kind: "code", Patch: "@@ -1 +1 @@\n-select 1\n+select 2\n", Additions: 1, Deletions: 1},
						{Kind: "definition", Patch: "@@ -10 +10 @@\n-  type: view\n+  type: table\n", Additions: 1, Deletions: 1},
					},
				}},
			},
			{
				ID: "n_cust", Name: "sales.customers", PipelineID: ptr("p1"), Type: "bq.sql", Status: model.Modified, Path: "pipelines/sales/assets/customers.sql",
				Files: []model.FileDiff{{Path: "pipelines/sales/assets/customers.sql", Status: "modified", Patch: "@@ -1 +1 @@\n-a\n+b\n"}},
			},
			{ID: "n_rev", Name: "sales.revenue", PipelineID: ptr("p1"), Type: "bq.sql", Status: model.Unchanged, Impacted: true},
			{ID: "n_raw", Name: "raw.events", Type: "bq.source", Status: model.Unchanged, External: true},
		},
		Edges: []model.Edge{
			{ID: "e1", Source: "n_orders", Target: "n_rev", Status: model.Unchanged},
			{ID: "e2", Source: "n_cust", Target: "n_orders", Status: model.Added},
			{ID: "e3", Source: "n_raw", Target: "n_orders", Status: model.Unchanged},
		},
		OtherFiles: []model.FileDiff{{Path: "README.md", Status: "modified", Additions: 1, Patch: "@@ -1 +1 @@\n-x\n+y\n"}},
	}
}

func bigPatch(lines int) string {
	var b strings.Builder
	b.WriteString("@@ -1,1 +1,1 @@\n")
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&b, "+line number %05d of a long generated diff\n", i)
	}
	return b.String()
}

// fakeRunner is a Runner that replays lines, optionally blocking until released or cancelled.
type fakeRunner struct {
	calls   atomic.Int32
	mu      sync.Mutex
	last    Invocation
	lines   []string
	stderr  string
	err     error
	block   chan struct{} // when non-nil the run waits for it (or ctx)
	started chan struct{}
}

func newFakeRunner(lines ...string) *fakeRunner {
	return &fakeRunner{lines: lines, started: make(chan struct{}, 8)}
}

func (f *fakeRunner) run(ctx context.Context, inv Invocation, onLine func([]byte)) (string, error) {
	f.calls.Add(1)
	f.mu.Lock()
	f.last = inv
	f.mu.Unlock()
	f.started <- struct{}{}
	for _, l := range f.lines {
		onLine([]byte(l))
	}
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return f.stderr, f.err
}

func (f *fakeRunner) invocation() Invocation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

func testEnv(run Runner) Env {
	var n atomic.Int64
	return Env{
		LookPath: func(c string) (string, error) { return "/fake/" + c, nil },
		Version:  func(context.Context, string) (string, error) { return "1.2.3 (fake)", nil },
		Run:      run,
		Now:      time.Now,
		NewID:    func() string { return fmt.Sprintf("id%04d", n.Add(1)) },
		TempDir:  func() (string, error) { return "", nil }, // replaced per test when a dir is needed
	}
}

const goodAnswer = `{"overview":"Changes the join key.","riskLevel":"medium","risks":[{"title":"Key change","detail":"Check dupes.","nodeIds":["n_orders","bogus"]}],"reviewOrder":[{"nodeId":"n_cust","why":"upstream first"},{"nodeId":"zzz","why":"unknown"}],"questions":[{"text":"Why a table?","nodeId":"n_orders"}],"perNode":{"n_orders":"Now a table."}}`

// claudeLines wraps a final answer the way `claude -p --output-format stream-json` prints it.
func claudeLines(answer string) []string {
	enc := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace
	esc := enc(answer)
	half := len(answer) / 2
	first, second := enc(answer[:half]), enc(answer[half:])
	return []string{
		`{"type":"system","subtype":"init","tools":[]}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + first + `"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + second + `"}}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"` + esc + `","total_cost_usd":0.0123,"usage":{"input_tokens":10,"output_tokens":20,"cache_creation_input_tokens":5,"cache_read_input_tokens":7}}`,
	}
}
