package github

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func TestDecodeConversationFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/conversation.json")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := DecodeConversation(raw)
	if err != nil {
		t.Fatal(err)
	}
	if conv.Description.Author != "user-1" || conv.Description.CreatedAt == "" || conv.Description.HTML == "" || conv.Truncated {
		t.Errorf("description/truncated: %+v", conv)
	}
	// approved review (empty body, kept), issue comment, bot review summary; the empty COMMENTED review is dropped.
	var kinds, states []string
	for _, c := range conv.Comments {
		kinds = append(kinds, c.Kind)
		states = append(states, c.ReviewState)
	}
	if got := strings.Join(kinds, ","); got != "review,comment,review" {
		t.Errorf("kinds = %s", got)
	}
	if got := strings.Join(states, ","); got != "APPROVED,,COMMENTED" {
		t.Errorf("states = %q", got)
	}
	if a := conv.Comments[0]; a.HTML != "" || a.IsBot || a.Author != "user-2" {
		t.Errorf("approval: %+v", a)
	}
	if c := conv.Comments[1]; !c.IsBot || c.Author != "greptile-apps" || c.AvatarURL == "" || c.URL == "" {
		t.Errorf("bot comment: %+v", c)
	}
	if len(conv.Threads) != 3 {
		t.Fatalf("threads = %d", len(conv.Threads))
	}
	// same path: lines ascending, null (outdated) last.
	var lines []string
	for _, th := range conv.Threads {
		lines = append(lines, fmt.Sprintf("%v/%v/%v/%v", th.Line != nil, th.IsOutdated, th.IsResolved, th.Side))
		if len(th.Comments) == 0 || th.DiffHunk == "" || th.Comments[0].Kind != model.KindInline {
			t.Errorf("thread %s: %+v", th.ID, th)
		}
	}
	if got := strings.Join(lines, " "); got != "true/false/true/RIGHT true/false/true/RIGHT false/true/true/RIGHT" {
		t.Errorf("threads = %s", got)
	}
	if *conv.Threads[0].Line != 157 || *conv.Threads[0].StartLine != 150 || *conv.Threads[1].Line != 388 {
		t.Errorf("line ordering: %d %d", *conv.Threads[0].Line, *conv.Threads[1].Line)
	}
}

func page(pr string) []byte {
	return []byte(`{"data":{"repository":{"pullRequest":` + pr + `}}}`)
}

func TestDecodeConversationCases(t *testing.T) {
	tests := []struct {
		name  string
		pages []string
		check func(t *testing.T, c model.Conversation)
		err   string
	}{
		{
			name:  "empty PR has non-nil arrays and no description",
			pages: []string{`{"bodyHTML":"","createdAt":"2026-01-01T00:00:00Z","author":null,"comments":{"pageInfo":{"hasNextPage":false},"nodes":[]},"reviews":{"nodes":[]},"reviewThreads":{"nodes":[]}}`},
			check: func(t *testing.T, c model.Conversation) {
				b, _ := json.Marshal(c)
				if !strings.Contains(string(b), `"comments":[]`) || !strings.Contains(string(b), `"threads":[]`) {
					t.Errorf("null arrays: %s", b)
				}
				if c.Description.HTML != "" || c.Description.Author != "ghost" || c.Truncated {
					t.Errorf("%+v", c)
				}
			},
		},
		{
			name: "ghost author and [bot] login",
			pages: []string{`{"bodyHTML":"x","createdAt":"t","author":{"login":"a"},
				"comments":{"pageInfo":{"hasNextPage":false},"nodes":[
					{"id":"1","bodyHTML":"b","createdAt":"2026-01-02T00:00:00Z","url":"u","author":null},
					{"id":"2","bodyHTML":"b","createdAt":"2026-01-01T00:00:00Z","url":"u","author":{"login":"dependabot[bot]","avatarUrl":"a","__typename":"User"}}]}}`},
			check: func(t *testing.T, c model.Conversation) {
				if len(c.Comments) != 2 || c.Comments[0].Author != "dependabot[bot]" || !c.Comments[0].IsBot ||
					c.Comments[1].Author != "ghost" || c.Comments[1].IsBot || c.Comments[1].AvatarURL != "" {
					t.Errorf("%+v", c.Comments)
				}
			},
		},
		{
			name: "review states with empty bodies",
			pages: []string{`{"bodyHTML":"","createdAt":"t","author":{"login":"a"},"reviews":{"pageInfo":{"hasNextPage":false},"nodes":[
				{"id":"1","bodyHTML":"","createdAt":"1","state":"COMMENTED","author":{"login":"a","__typename":"User"}},
				{"id":"2","bodyHTML":"  \n","createdAt":"2","state":"DISMISSED","author":{"login":"a","__typename":"User"}},
				{"id":"3","bodyHTML":"","createdAt":"3","state":"CHANGES_REQUESTED","author":{"login":"a","__typename":"User"}},
				{"id":"4","bodyHTML":"","createdAt":"4","state":"APPROVED","author":{"login":"a","__typename":"User"}},
				{"id":"5","bodyHTML":"<p>x</p>","createdAt":"5","state":"PENDING","author":{"login":"a","__typename":"User"}}]}}`},
			check: func(t *testing.T, c model.Conversation) {
				var ids []string
				for _, r := range c.Comments {
					ids = append(ids, r.ID+r.ReviewState)
				}
				if got := strings.Join(ids, ","); got != "3CHANGES_REQUESTED,4APPROVED,5PENDING" {
					t.Errorf("got %s", got)
				}
			},
		},
		{
			name: "threads: left side, empty thread dropped, comments sorted, hunk from first, truncation",
			pages: []string{`{"bodyHTML":"","createdAt":"t","author":{"login":"a"},"reviewThreads":{"pageInfo":{"hasNextPage":false},"nodes":[
				{"id":"t1","isResolved":false,"isOutdated":false,"path":"b.sql","line":3,"startLine":null,"diffSide":"LEFT","comments":{"pageInfo":{"hasNextPage":true},"nodes":[
					{"id":"c2","bodyHTML":"r","createdAt":"2","diffHunk":"H2","author":{"login":"a","__typename":"User"}},
					{"id":"c1","bodyHTML":"q","createdAt":"1","diffHunk":"H1","author":{"login":"a","__typename":"User"}}]}},
				{"id":"t2","path":"a.sql","comments":{"nodes":[]}},
				{"id":"t3","path":"a.sql","line":9,"diffSide":"RIGHT","comments":{"nodes":[{"id":"c3","createdAt":"1","author":null}]}},
				{"id":"t4","path":"a.sql","line":2,"diffSide":"RIGHT","comments":{"nodes":[{"id":"c4","createdAt":"1","author":null}]}}]}}`},
			check: func(t *testing.T, c model.Conversation) {
				if len(c.Threads) != 3 || c.Threads[0].ID != "t4" || c.Threads[1].ID != "t3" || c.Threads[2].ID != "t1" {
					t.Fatalf("order: %+v", c.Threads)
				}
				th := c.Threads[2]
				if th.Side != "LEFT" || th.DiffHunk != "H2" || th.Comments[0].ID != "c1" || th.StartLine != nil || !c.Truncated {
					t.Errorf("%+v truncated=%v", th, c.Truncated)
				}
			},
		},
		{
			name: "pages are merged and sorted, truncation only from the last page",
			pages: []string{
				`{"bodyHTML":"d","createdAt":"t","author":{"login":"a"},"comments":{"pageInfo":{"hasNextPage":true,"endCursor":"X"},"nodes":[{"id":"2","createdAt":"2","author":null}]}}`,
				`{"bodyHTML":"ignored","createdAt":"t","author":{"login":"zz"},"comments":{"pageInfo":{"hasNextPage":true,"endCursor":"Y"},"nodes":[{"id":"1","createdAt":"1","author":null}]}}`,
			},
			check: func(t *testing.T, c model.Conversation) {
				if c.Comments[0].ID != "1" || c.Comments[1].ID != "2" || c.Description.HTML != "d" || c.Description.Author != "a" || !c.Truncated {
					t.Errorf("%+v", c)
				}
			},
		},
		{name: "unknown PR", pages: []string{`null`}, err: "not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var raws [][]byte
			for _, p := range tt.pages {
				if p == "null" {
					raws = append(raws, []byte(`{"data":{"repository":{"pullRequest":null}},"errors":[{"message":"Could not resolve to a PullRequest with the number of 9."}]}`))
					continue
				}
				raws = append(raws, page(p))
			}
			c, err := DecodeConversation(raws...)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), "Could not resolve") {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, c)
		})
	}
}

func TestGetConversationPaginates(t *testing.T) {
	var calls []map[string]string
	run := func(_ context.Context, _ string, vars map[string]string) ([]byte, error) {
		cp := map[string]string{}
		for k, v := range vars {
			cp[k] = v
		}
		calls = append(calls, cp)
		if len(calls) == 1 {
			return page(`{"bodyHTML":"d","createdAt":"t","author":{"login":"a"},
				"comments":{"pageInfo":{"hasNextPage":true,"endCursor":"C1"},"nodes":[{"id":"1","createdAt":"1","author":null}]},
				"reviews":{"pageInfo":{"hasNextPage":false},"nodes":[]},
				"reviewThreads":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`), nil
		}
		return page(`{"bodyHTML":"d","createdAt":"t","author":{"login":"a"},"comments":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"2","createdAt":"2","author":null}]}}`), nil
	}
	conv, err := GetConversation(context.Background(), run, "o/r", 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || len(conv.Comments) != 2 || conv.Truncated {
		t.Fatalf("calls=%d conv=%+v", len(calls), conv)
	}
	c0, c1 := calls[0], calls[1]
	if c0["owner"] != "o" || c0["name"] != "r" || c0["number"] != "7" || c0["wc"] != "true" || c0["cc"] != "" {
		t.Errorf("first call: %v", c0)
	}
	if c1["cc"] != "C1" || c1["wc"] != "true" || c1["wr"] != "false" || c1["wt"] != "false" {
		t.Errorf("second call: %v", c1)
	}
}

func TestGetConversationRoundCap(t *testing.T) {
	n := 0
	run := func(context.Context, string, map[string]string) ([]byte, error) {
		n++
		return page(`{"bodyHTML":"","createdAt":"t","author":null,"comments":{"pageInfo":{"hasNextPage":true,"endCursor":"C"},"nodes":[]}}`), nil
	}
	conv, err := GetConversation(context.Background(), run, "o/r", 1)
	if err != nil || n != maxConversationRounds || !conv.Truncated {
		t.Errorf("n=%d truncated=%v err=%v", n, conv.Truncated, err)
	}
	if _, err := GetConversation(context.Background(), run, "bad", 1); err == nil {
		t.Error("expected invalid repo error")
	}
}
