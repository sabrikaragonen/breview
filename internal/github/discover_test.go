package github

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDecodeRepoPageFixture(t *testing.T) {
	page, err := decodeRepoPage(readFixture(t, "repos_page.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasNext || page.Cursor == "" || len(page.Nodes) != 3 {
		t.Fatalf("page: %+v", page)
	}
	a, b, c := page.Nodes[0].summary(), page.Nodes[1].summary(), page.Nodes[2].summary()
	if a.NameWithOwner != "acme-data/pipelines" || a.Owner != "acme-data" || a.Name != "pipelines" || !a.IsPrivate ||
		a.Description != "Data pipelines" || a.PushedAt != "2026-01-03T10:00:00Z" || a.ViewerPermission != "ADMIN" {
		t.Errorf("a: %+v", a)
	}
	if !b.IsFork || b.Description != "" {
		t.Errorf("b (null description): %+v", b)
	}
	if !c.IsArchived || c.PushedAt != "" || c.ViewerPermission != "" {
		t.Errorf("c (null pushedAt/permission): %+v", c)
	}
}

func TestDecodeCounts(t *testing.T) {
	m, err := decodeCounts([]byte(`{"data":{"nodes":[{"id":"R_a","pullRequests":{"totalCount":4}},null,{},{"id":"R_b","pullRequests":{"totalCount":0}}]}}`))
	if err != nil || len(m) != 2 || m["R_a"] != 4 || m["R_b"] != 0 {
		t.Errorf("counts %v, %v", m, err)
	}
	if _, err := decodeCounts([]byte(`{"errors":[{"message":"Bad credentials"}]}`)); err == nil {
		t.Error("expected an error")
	}
}

func TestBuildCountsQuery(t *testing.T) {
	q, err := buildCountsQuery([]string{"R_a", "R_b-c="})
	if err != nil || !strings.Contains(q, `ids:["R_a","R_b-c="]`) {
		t.Errorf("%q, %v", q, err)
	}
	if _, err := buildCountsQuery([]string{`R_a"]){x`}); err == nil {
		t.Error("an id with quotes must be rejected")
	}
}

// fakeRepos serves nRepos repositories in pages of 100 and their counts (id order = count).
func fakeRepos(nRepos int, failCounts bool) (GraphQL, *sync.Mutex, *[]string) {
	var mu sync.Mutex
	var log []string
	return func(_ context.Context, query string, vars map[string]string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.Contains(query, "organizations("):
			log = append(log, "orgs")
			return []byte(`{"data":{"viewer":{"login":"jdoe","organizations":{"nodes":[{"login":"acme-data"}]}}}}`), nil
		case strings.Contains(query, "repositories("):
			log = append(log, "page:"+vars["c"])
			start := 0
			if c := vars["c"]; c != "" {
				fmt.Sscanf(c, "c%d", &start)
			}
			end := min(start+100, nRepos)
			var nodes []string
			for i := start; i < end; i++ {
				nodes = append(nodes, fmt.Sprintf(`{"id":"R_%d","nameWithOwner":"acme-data/r%04d","name":"r%04d","owner":{"login":"acme-data"},"pushedAt":"2026-01-01T00:%02d:%02dZ"}`, i, i, i, (i/60)%60, i%60))
			}
			return []byte(fmt.Sprintf(`{"data":{"viewer":{"repositories":{"pageInfo":{"hasNextPage":%v,"endCursor":"c%d"},"nodes":[%s]}}}}`, end < nRepos, end, strings.Join(nodes, ","))), nil
		case strings.Contains(query, "nodes(ids:"):
			if failCounts {
				return nil, fmt.Errorf("boom")
			}
			log = append(log, "counts")
			var nodes []string
			for _, part := range strings.Split(query, `"`)[1:] {
				if strings.HasPrefix(part, "R_") {
					var i int
					fmt.Sscanf(part, "R_%d", &i)
					nodes = append(nodes, fmt.Sprintf(`{"id":"%s","pullRequests":{"totalCount":%d}}`, part, i))
				}
			}
			return []byte(`{"data":{"nodes":[` + strings.Join(nodes, ",") + `]}}`), nil
		}
		return nil, fmt.Errorf("unexpected query %q", query)
	}, &mu, &log
}

func TestListRepos(t *testing.T) {
	run, _, _ := fakeRepos(230, false)
	l, err := ListRepos(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if l.Viewer != "jdoe" || len(l.Orgs) != 1 || l.Truncated || len(l.Repos) != 230 {
		t.Fatalf("list: viewer=%q orgs=%v truncated=%v n=%d", l.Viewer, l.Orgs, l.Truncated, len(l.Repos))
	}
	// sorted by pushedAt descending, counts attached to the right repo.
	if l.Repos[0].NameWithOwner != "acme-data/r0229" || l.Repos[0].OpenPRs != 229 || l.Repos[229].OpenPRs != 0 {
		t.Errorf("order/counts: %+v ... %+v", l.Repos[0], l.Repos[229])
	}
	for i := 1; i < len(l.Repos); i++ {
		if l.Repos[i-1].PushedAt < l.Repos[i].PushedAt {
			t.Fatalf("not sorted at %d", i)
		}
	}
}

func TestListReposTruncatedAtMax(t *testing.T) {
	run, _, _ := fakeRepos(MaxRepos+150, false)
	l, err := ListRepos(context.Background(), run)
	if err != nil || len(l.Repos) != MaxRepos || !l.Truncated {
		t.Fatalf("n=%d truncated=%v err=%v", len(l.Repos), l.Truncated, err)
	}
	run, _, _ = fakeRepos(MaxRepos, false)
	if l, err = ListRepos(context.Background(), run); err != nil || len(l.Repos) != MaxRepos || l.Truncated {
		t.Fatalf("exactly max: n=%d truncated=%v err=%v", len(l.Repos), l.Truncated, err)
	}
}

func TestListReposEmptyAndErrors(t *testing.T) {
	run, _, _ := fakeRepos(0, false)
	l, err := ListRepos(context.Background(), run)
	if err != nil || l.Repos == nil || len(l.Repos) != 0 {
		t.Errorf("empty: %+v %v", l, err)
	}
	run, _, _ = fakeRepos(10, true)
	if _, err := ListRepos(context.Background(), run); err == nil {
		t.Error("a failing count query must fail the list")
	}
	if _, err := ListRepos(context.Background(), func(context.Context, string, map[string]string) ([]byte, error) {
		return nil, fmt.Errorf("gh: exit status 1: HTTP 401: Bad credentials")
	}); err == nil {
		t.Error("expected an error")
	}
}
