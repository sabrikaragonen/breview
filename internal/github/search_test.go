package github

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
)

func TestSearchQueryScopeByState(t *testing.T) {
	states := map[string]string{"open": "is:open", "merged": "is:merged", "closed": "is:closed is:unmerged", "all": ""}
	scopes := map[string]string{"review-requested": "review-requested:@me", "authored": "author:@me", "involved": "involves:@me"}
	for scope, sq := range scopes {
		for state, stq := range states {
			want := strings.Join(nonEmpty("is:pr", sq, stq, "sort:updated-desc"), " ")
			got, dropped := BuildSearchQueries(SearchParams{Scope: scope, State: state, Limit: 50}, model.RepoList{})
			if dropped || len(got) != 1 || got[0] != want {
				t.Errorf("%s/%s: %q (want %q)", scope, state, got, want)
			}
		}
	}
	got, _ := BuildSearchQueries(SearchParams{Scope: "authored", State: "open", Text: "  fix   bug\nlabel:data ", Limit: 5}, model.RepoList{})
	if got[0] != "is:pr author:@me is:open fix bug label:data sort:updated-desc" {
		t.Errorf("free text: %q", got[0])
	}
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, v := range s {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func repoList() model.RepoList {
	return model.RepoList{
		Viewer: "jdoe", Orgs: []string{"acme-data"},
		Repos: []model.RepoSummary{
			{NameWithOwner: "outside/zeta", Owner: "outside"},
			{NameWithOwner: "acme-data/a", Owner: "acme-data"},
			{NameWithOwner: "jdoe/mine", Owner: "jdoe"},
			{NameWithOwner: "acme-data/b", Owner: "acme-data"},
			{NameWithOwner: "outside/old", Owner: "outside", IsArchived: true},
			{NameWithOwner: "Other/Shared", Owner: "Other"},
			{NameWithOwner: "empty-org/x", Owner: "empty-org", IsArchived: true},
		},
	}
}

func TestAccessQualifiers(t *testing.T) {
	got := strings.Join(accessQualifiers(repoList()), " ")
	if want := "user:acme-data user:jdoe repo:outside/zeta repo:Other/Shared"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	q, dropped := BuildSearchQueries(SearchParams{Scope: "all", State: "closed", Limit: 10}, repoList())
	want := "is:pr is:closed is:unmerged archived:false user:acme-data user:jdoe repo:outside/zeta repo:Other/Shared sort:updated-desc"
	if dropped || len(q) != 1 || q[0] != want {
		t.Errorf("all: %q", q)
	}
	if q, _ := BuildSearchQueries(SearchParams{Scope: "all", State: "open", Limit: 10}, model.RepoList{}); len(q) != 0 {
		t.Errorf("no repos must build no query: %q", q)
	}
}

func manyRepos(owners, outside int) model.RepoList {
	l := model.RepoList{Viewer: "jdoe"}
	for i := range owners {
		o := fmt.Sprintf("org%03d", i)
		l.Orgs = append(l.Orgs, o)
		l.Repos = append(l.Repos, model.RepoSummary{NameWithOwner: o + "/r", Owner: o})
	}
	for i := range outside {
		o := fmt.Sprintf("ext%03d", i)
		l.Repos = append(l.Repos, model.RepoSummary{NameWithOwner: o + "/some-long-repository-name", Owner: o})
	}
	return l
}

func TestChunking(t *testing.T) {
	for _, tc := range []struct {
		name            string
		owners, outside int
		text            string
		minChunks       int
		dropped         bool
	}{
		{"single", 3, 3, "", 1, false},
		{"owners by count", 100, 0, "", 4, false},
		{"repos by length", 0, 60, "", 2, false},
		{"mixed", 40, 60, "label:data", 3, false},
		{"long text shrinks chunks", 0, 30, strings.Repeat("word ", 150), 5, false},
		{"over the call cap", 0, 800, "", maxSearchCalls, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := manyRepos(tc.owners, tc.outside)
			p := SearchParams{Scope: "all", State: "open", Text: tc.text, Limit: 50}
			qs, dropped := BuildSearchQueries(p, l)
			if dropped != tc.dropped || len(qs) < tc.minChunks || len(qs) > maxSearchCalls {
				t.Fatalf("chunks=%d dropped=%v", len(qs), dropped)
			}
			seen := map[string]int{}
			for _, q := range qs {
				n := 0
				for _, f := range strings.Fields(q) {
					if strings.HasPrefix(f, "user:") || strings.HasPrefix(f, "repo:") {
						seen[f]++
						n++
					}
				}
				if n == 0 || n > maxQualifiers {
					t.Errorf("qualifiers per chunk = %d", n)
				}
				if len(strings.TrimSpace(tc.text)) < 100 && len(q) > maxQueryLen {
					t.Errorf("query length %d", len(q))
				}
				if !strings.HasPrefix(q, "is:pr ") || !strings.HasSuffix(q, " sort:updated-desc") || !strings.Contains(q, " archived:false ") {
					t.Errorf("shape: %q", q)
				}
			}
			if !tc.dropped && len(seen) != tc.owners+tc.outside {
				t.Errorf("distinct qualifiers = %d want %d", len(seen), tc.owners+tc.outside)
			}
			for k, v := range seen {
				if v != 1 {
					t.Errorf("%s appears %d times", k, v)
				}
			}
		})
	}
}

func TestStats(t *testing.T) {
	q, err := buildStatsQuery([]string{"PR_a", "PR_b"})
	if err != nil || !strings.Contains(q, `ids:["PR_a","PR_b"]`) || !strings.Contains(q, "changedFiles") {
		t.Errorf("%q %v", q, err)
	}
	if _, err := buildStatsQuery([]string{`x"`}); err == nil {
		t.Error("invalid id accepted")
	}
	m, err := decodeStats([]byte(`{"data":{"nodes":[{"id":"PR_a","additions":10,"deletions":2,"changedFiles":3,"reviewDecision":"APPROVED"},null,{"id":"PR_b","additions":0,"deletions":0,"changedFiles":0,"reviewDecision":null}]}}`))
	if err != nil || m["PR_a"] != (prStats{10, 2, 3, "APPROVED"}) || m["PR_b"] != (prStats{}) {
		t.Errorf("%v %v", m, err)
	}
}

func TestWithRetry(t *testing.T) {
	n := 0
	run := withRetry(func(context.Context, string, map[string]string) ([]byte, error) {
		n++
		if n == 1 {
			return nil, fmt.Errorf("gh api graphql: exit status 1: HTTP 502")
		}
		return []byte("ok"), nil
	})
	if out, err := run(context.Background(), "q", nil); err != nil || string(out) != "ok" || n != 2 {
		t.Errorf("transient: %s %v n=%d", out, err, n)
	}
	n = 0
	run = withRetry(func(context.Context, string, map[string]string) ([]byte, error) {
		n++
		return nil, fmt.Errorf("HTTP 401: Bad credentials")
	})
	if _, err := run(context.Background(), "q", nil); err == nil || n != 1 {
		t.Errorf("permanent errors are not retried: n=%d", n)
	}
}

func TestDecodeSearchPageFixture(t *testing.T) {
	page, err := decodeSearchPage(readFixture(t, "search_page.json"))
	if err != nil {
		t.Fatal(err)
	}
	if page.Count != 3 || page.HasNext || len(page.PRs) != 2 { // the empty {} node is not a PR
		t.Fatalf("page: %+v", page)
	}
	a, b := page.PRs[0], page.PRs[1]
	if a.Repo != "acme-data/pipelines" || a.Number != 12 || a.Author != "alice" || a.State != "OPEN" || a.BaseRef != "main" ||
		a.HeadRef != "feat/orders" || a.UpdatedAt != "2026-01-03T09:00:00Z" || page.PRs[0].ID != "PR_a" ||
		strings.Join(a.Labels, ",") != "data,needs-review" {
		t.Errorf("a: %+v", a)
	}
	if b.Author != "" || !b.IsDraft || b.State != "MERGED" || b.Labels == nil || len(b.Labels) != 0 {
		t.Errorf("b (ghost author, no labels): %+v", b)
	}
}

// fakeSearch answers search queries with generated PRs; by query it returns
// total matches of which pages of the requested size are served.
func fakeSearch(total func(q string) []model.PRSummary) (GraphQL, *[]string) {
	var queries []string
	return func(_ context.Context, query string, vars map[string]string) ([]byte, error) {
		if strings.Contains(query, "nodes(ids:") { // stats batch: echo every requested id
			var nodes []string
			for _, part := range strings.Split(query, `"`)[1:] {
				if strings.HasPrefix(part, "PR_") {
					nodes = append(nodes, fmt.Sprintf(`{"id":%q,"additions":7,"deletions":1,"changedFiles":2,"reviewDecision":"APPROVED"}`, part))
				}
			}
			return []byte(`{"data":{"nodes":[` + strings.Join(nodes, ",") + `]}}`), nil
		}
		all := total(vars["q"])
		start := 0
		if c := vars["c"]; c != "" {
			start, _ = strconv.Atoi(c)
		}
		n, _ := strconv.Atoi(vars["first"])
		end := min(start+n, len(all))
		var nodes []string
		for _, p := range all[start:end] {
			nodes = append(nodes, fmt.Sprintf(`{"id":"PR_%s_%d","number":%d,"title":"t","url":"u","state":"OPEN","updatedAt":%q,"repository":{"nameWithOwner":%q},"labels":{"nodes":[]}}`, strings.ReplaceAll(p.Repo, "/", "_"), p.Number, p.Number, p.UpdatedAt, p.Repo))
		}
		return []byte(fmt.Sprintf(`{"data":{"search":{"issueCount":%d,"pageInfo":{"hasNextPage":%v,"endCursor":"%d"},"nodes":[%s]}}}`, len(all), end < len(all), end, strings.Join(nodes, ","))), nil
	}, &queries
}

func pr(repo string, n int, ts string) model.PRSummary {
	return model.PRSummary{Repo: repo, Number: n, UpdatedAt: ts}
}

func TestSearchPRsPagingAndTruncation(t *testing.T) {
	var all []model.PRSummary
	for i := range 250 {
		all = append(all, pr("a/b", i+1, fmt.Sprintf("2026-01-01T%02d:%02d:00Z", 23-i/60, 59-i%60)))
	}
	run, _ := fakeSearch(func(string) []model.PRSummary { return all })
	res, err := SearchPRs(context.Background(), run, SearchParams{Scope: "involved", State: "open", Limit: 150}, model.RepoList{})
	if err != nil || len(res.PRs) != 150 || !res.Truncated || res.Scope != "involved" || res.PRs[0].Number != 1 ||
		res.PRs[149].Additions != 7 || res.PRs[0].ChangedFiles != 2 || res.PRs[0].ReviewDecision != "APPROVED" {
		t.Fatalf("n=%d truncated=%v err=%v", len(res.PRs), res.Truncated, err)
	}
	res, err = SearchPRs(context.Background(), run, SearchParams{Scope: "involved", State: "open", Limit: 250}, model.RepoList{})
	if err != nil || len(res.PRs) != 250 || res.Truncated {
		t.Fatalf("exact: n=%d truncated=%v err=%v", len(res.PRs), res.Truncated, err)
	}
	empty, _ := fakeSearch(func(string) []model.PRSummary { return nil })
	res, err = SearchPRs(context.Background(), empty, SearchParams{Scope: "authored", State: "all", Limit: 50}, model.RepoList{})
	if err != nil || res.PRs == nil || len(res.PRs) != 0 || res.Truncated {
		t.Fatalf("empty: %+v %v", res, err)
	}
}

func TestSearchPRsAllMergesChunks(t *testing.T) {
	l := manyRepos(40, 0) // two chunks of user: qualifiers
	run, _ := fakeSearch(func(q string) []model.PRSummary {
		if strings.Contains(q, "user:org000") {
			return []model.PRSummary{pr("org000/r", 1, "2026-01-05T00:00:00Z"), pr("org001/r", 9, "2026-01-01T00:00:00Z"), pr("dup/x", 3, "2026-01-03T00:00:00Z")}
		}
		return []model.PRSummary{pr("org035/r", 2, "2026-01-04T00:00:00Z"), pr("dup/x", 3, "2026-01-03T00:00:00Z")}
	})
	res, err := SearchPRs(context.Background(), run, SearchParams{Scope: "all", State: "open", Limit: 3}, l)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range res.PRs {
		got = append(got, p.Repo+"#"+strconv.Itoa(p.Number))
	}
	if strings.Join(got, " ") != "org000/r#1 org035/r#2 dup/x#3" || !res.Truncated {
		t.Errorf("merged: %v truncated=%v", got, res.Truncated)
	}
	res, _ = SearchPRs(context.Background(), run, SearchParams{Scope: "all", State: "open", Limit: 10}, l)
	if len(res.PRs) != 4 || res.Truncated {
		t.Errorf("dedupe: n=%d truncated=%v", len(res.PRs), res.Truncated)
	}
	// dropped chunks mark the result truncated.
	big := manyRepos(0, 800)
	res, err = SearchPRs(context.Background(), run, SearchParams{Scope: "all", State: "open", Limit: 10}, big)
	if err != nil || !res.Truncated {
		t.Errorf("dropped chunks: truncated=%v err=%v", res.Truncated, err)
	}
}

func TestSearchPRsStatsTimeoutDegrades(t *testing.T) {
	inner, _ := fakeSearch(func(string) []model.PRSummary { return []model.PRSummary{pr("a/b", 1, "2026-01-01T00:00:00Z")} })
	run := func(ctx context.Context, q string, v map[string]string) ([]byte, error) {
		if strings.Contains(q, "nodes(ids:") {
			return nil, fmt.Errorf("gh api graphql: exit status 1: HTTP 502")
		}
		return inner(ctx, q, v)
	}
	res, err := SearchPRs(context.Background(), run, SearchParams{Scope: "authored", State: "open", Limit: 10}, model.RepoList{})
	if err != nil || len(res.PRs) != 1 || !res.StatsIncomplete || res.PRs[0].Additions != 0 {
		t.Errorf("%+v %v", res, err)
	}
}
