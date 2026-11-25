package github

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Limits of the "all" scope search. GitHub documents 256 characters per search
// query, but the GraphQL search was observed to accept 120 repo: qualifiers
// (3.7k characters) and still honour the last one. Chunks stay well below that
// so a stricter server still works; chunks beyond maxSearchCalls are dropped
// (the result is then marked truncated).
const (
	maxQueryLen    = 1000
	maxQualifiers  = 30
	maxSearchCalls = 12
	searchPageSize = 100
	searchWorkers  = 4
)

// Valid values of the search parameters.
var (
	SearchScopes = []string{"review-requested", "authored", "involved", "all"}
	SearchStates = []string{"open", "merged", "closed", "all"}
)

// SearchParams describes one PR search.
type SearchParams struct {
	Scope string // review-requested | authored | involved | all
	State string // open | merged | closed | all
	Text  string // free text, may contain qualifiers typed by the user
	Limit int
}

// stateQualifier maps the state to search qualifiers. "closed" excludes merged
// PRs, like `gh pr list --state closed`.
func stateQualifier(state string) string {
	switch state {
	case "open":
		return "is:open"
	case "merged":
		return "is:merged"
	case "closed":
		return "is:closed is:unmerged"
	}
	return ""
}

func scopeQualifier(scope string) string {
	switch scope {
	case "review-requested":
		return "review-requested:@me"
	case "authored":
		return "author:@me"
	case "involved":
		return "involves:@me"
	}
	return ""
}

// searchQuery assembles one query. extra holds the user:/repo: qualifiers of
// the "all" scope.
func searchQuery(p SearchParams, extra []string) string {
	parts := []string{"is:pr"}
	if q := scopeQualifier(p.Scope); q != "" {
		parts = append(parts, q)
	}
	if q := stateQualifier(p.State); q != "" {
		parts = append(parts, q)
	}
	if p.Scope == "all" {
		parts = append(parts, "archived:false")
	}
	parts = append(parts, extra...)
	if t := strings.Join(strings.Fields(p.Text), " "); t != "" {
		parts = append(parts, t)
	}
	parts = append(parts, "sort:updated-desc")
	return strings.Join(parts, " ")
}

// accessQualifiers derives the user:/repo: qualifiers covering the repositories
// of the list: user:<owner> for the viewer's own account and the organisations
// the viewer belongs to, repo:<owner>/<name> for the rest (outside
// collaborator access). Archived repositories are skipped. Order is by most
// recent push, user: qualifiers first, so that dropped chunks are the stalest.
func accessQualifiers(l model.RepoList) []string {
	member := map[string]bool{strings.ToLower(l.Viewer): true}
	for _, o := range l.Orgs {
		member[strings.ToLower(o)] = true
	}
	var users, repos []string
	seenOwner := map[string]bool{}
	for _, r := range l.Repos { // already sorted by pushedAt desc
		if r.IsArchived {
			continue
		}
		if member[strings.ToLower(r.Owner)] {
			if !seenOwner[r.Owner] {
				seenOwner[r.Owner] = true
				users = append(users, "user:"+r.Owner)
			}
			continue
		}
		repos = append(repos, "repo:"+r.NameWithOwner)
	}
	return append(users, repos...)
}

// chunkQualifiers splits qualifiers so that each built query stays within
// maxQueryLen characters and maxQualifiers qualifiers. It returns the queries
// and whether chunks beyond maxSearchCalls were dropped.
func chunkQualifiers(p SearchParams, quals []string) (queries []string, dropped bool) {
	base := len(searchQuery(p, nil))
	var cur []string
	size := base
	flush := func() {
		if len(cur) > 0 {
			queries = append(queries, searchQuery(p, cur))
			cur, size = nil, base
		}
	}
	for _, q := range quals {
		if len(cur) > 0 && (len(cur) >= maxQualifiers || size+1+len(q) > maxQueryLen) {
			flush()
		}
		cur = append(cur, q)
		size += 1 + len(q)
	}
	flush()
	if len(queries) > maxSearchCalls {
		return queries[:maxSearchCalls], true
	}
	return queries, false
}

// BuildSearchQueries returns the search queries run for p. For scope "all" the
// repository list supplies the access qualifiers (see accessQualifiers); the
// bool reports dropped chunks.
func BuildSearchQueries(p SearchParams, repos model.RepoList) ([]string, bool) {
	if p.Scope != "all" {
		return []string{searchQuery(p, nil)}, false
	}
	return chunkQualifiers(p, accessQualifiers(repos))
}

// The search selects only cheap fields. additions/deletions/changedFiles and
// reviewDecision are expensive for GitHub to compute (about +3 s and +4.5 s per
// 100 PRs, and searches over merged PRs then end in HTTP 502), so they are
// fetched afterwards for the final result only, in small concurrent batches.
const searchQueryDoc = `query($q:String!,$first:Int!,$c:String){ search(type:ISSUE, query:$q, first:$first, after:$c){
  issueCount pageInfo{hasNextPage endCursor}
  nodes{ ... on PullRequest{
    id number title url state isDraft baseRefName headRefName updatedAt
    author{login} labels(first:50){nodes{name}} repository{nameWithOwner}
  } } } }`

const (
	statsBatch   = 10
	statsWorkers = 8
	// retries is how many extra attempts a failing GitHub call gets when the
	// failure looks transient (HTTP 5xx / timeouts).
	retries = 2
)

// found is a search hit with the node id used to fetch its stats.
type found struct {
	ID string
	model.PRSummary
}

type searchPage struct {
	PRs     []found
	Count   int
	HasNext bool
	Cursor  string
}

func decodeSearchPage(raw []byte) (searchPage, error) {
	var d struct {
		Search struct {
			IssueCount int `json:"issueCount"`
			PageInfo   struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []*struct {
				ID          string `json:"id"`
				Number      int    `json:"number"`
				Title       string `json:"title"`
				URL         string `json:"url"`
				State       string `json:"state"`
				IsDraft     bool   `json:"isDraft"`
				BaseRefName string `json:"baseRefName"`
				HeadRefName string `json:"headRefName"`
				UpdatedAt   string `json:"updatedAt"`
				Author      *struct {
					Login string `json:"login"`
				} `json:"author"`
				Labels *struct {
					Nodes []*struct {
						Name string `json:"name"`
					} `json:"nodes"`
				} `json:"labels"`
				Repository *struct {
					NameWithOwner string `json:"nameWithOwner"`
				} `json:"repository"`
			} `json:"nodes"`
		} `json:"search"`
	}
	if err := decodeData(raw, &d); err != nil {
		return searchPage{}, err
	}
	p := searchPage{Count: d.Search.IssueCount, HasNext: d.Search.PageInfo.HasNextPage, Cursor: d.Search.PageInfo.EndCursor}
	for _, n := range d.Search.Nodes {
		if n == nil || n.Number == 0 || n.Repository == nil { // not a pull request
			continue
		}
		s := found{ID: n.ID, PRSummary: model.PRSummary{
			Repo: n.Repository.NameWithOwner, Number: n.Number, Title: n.Title, URL: n.URL, State: n.State,
			IsDraft: n.IsDraft, BaseRef: n.BaseRefName, HeadRef: n.HeadRefName, UpdatedAt: n.UpdatedAt,
			Labels: []string{},
		}}
		if n.Author != nil { // ghost (deleted) authors are null
			s.Author = n.Author.Login
		}
		if n.Labels != nil {
			for _, l := range n.Labels.Nodes {
				if l != nil {
					s.Labels = append(s.Labels, l.Name)
				}
			}
		}
		p.PRs = append(p.PRs, s)
	}
	return p, nil
}

// runSearch fetches up to limit PRs of one query, following cursors.
// more reports that the query matched more than it returned.
func runSearch(ctx context.Context, run GraphQL, query string, limit int) (prs []found, more bool, err error) {
	vars := map[string]string{"q": query}
	for {
		vars["first"] = strconv.Itoa(min(searchPageSize, limit-len(prs)))
		raw, err := run(ctx, searchQueryDoc, vars)
		if err != nil {
			return nil, false, mapError(err)
		}
		page, err := decodeSearchPage(raw)
		if err != nil {
			return nil, false, err
		}
		prs = append(prs, page.PRs...)
		if !page.HasNext || page.Cursor == "" {
			return prs, false, nil
		}
		if len(prs) >= limit {
			return prs[:limit], true, nil
		}
		vars["c"] = page.Cursor
	}
}

// mergePRs de-duplicates, sorts by updatedAt descending and cuts to limit.
func mergePRs(lists [][]found, limit int) (prs []found, cut bool) {
	seen := map[string]bool{}
	prs = []found{}
	for _, l := range lists {
		for _, p := range l {
			k := p.Repo + "#" + strconv.Itoa(p.Number)
			if !seen[k] {
				seen[k] = true
				prs = append(prs, p)
			}
		}
	}
	sort.SliceStable(prs, func(i, j int) bool { return prs[i].UpdatedAt > prs[j].UpdatedAt })
	if len(prs) > limit {
		return prs[:limit], true
	}
	return prs, false
}

type prStats struct {
	Additions, Deletions, ChangedFiles int
	ReviewDecision                     string
}

func buildStatsQuery(ids []string) (string, error) {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		if !nodeIDRe.MatchString(id) {
			return "", fmt.Errorf("invalid pull request id %q", id)
		}
		quoted[i] = `"` + id + `"`
	}
	return `query{ nodes(ids:[` + strings.Join(quoted, ",") + `]){ ... on PullRequest{ id additions deletions changedFiles reviewDecision } } }`, nil
}

func decodeStats(raw []byte) (map[string]prStats, error) {
	var d struct {
		Nodes []*struct {
			ID             string `json:"id"`
			Additions      int    `json:"additions"`
			Deletions      int    `json:"deletions"`
			ChangedFiles   int    `json:"changedFiles"`
			ReviewDecision string `json:"reviewDecision"`
		} `json:"nodes"`
	}
	if err := decodeData(raw, &d); err != nil {
		return nil, err
	}
	out := map[string]prStats{}
	for _, n := range d.Nodes {
		if n != nil && n.ID != "" {
			out[n.ID] = prStats{n.Additions, n.Deletions, n.ChangedFiles, n.ReviewDecision}
		}
	}
	return out, nil
}

// fillStats fetches the expensive fields for prs in concurrent batches. GitHub
// sometimes times out on these (HTTP 502) even after retries; the PRs of such a
// batch keep zero stats and incomplete is set, instead of failing the search.
func fillStats(ctx context.Context, run GraphQL, prs []found) (incomplete bool, err error) {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		fail error
		sem  = make(chan struct{}, statsWorkers)
	)
	for i := 0; i < len(prs); i += statsBatch {
		batch := prs[i:min(i+statsBatch, len(prs))]
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ids := make([]string, len(batch))
			for j, p := range batch {
				ids[j] = p.ID
			}
			q, err := buildStatsQuery(ids)
			var stats map[string]prStats
			if err == nil {
				var raw []byte
				if raw, err = run(ctx, q, nil); err == nil {
					stats, err = decodeStats(raw)
				} else {
					err = mapError(err)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if ctx.Err() != nil {
					fail = cmpErr(fail, ctx.Err())
				}
				incomplete = true
				return
			}
			for j := range batch {
				if st, ok := stats[batch[j].ID]; ok {
					batch[j].Additions, batch[j].Deletions, batch[j].ChangedFiles, batch[j].ReviewDecision = st.Additions, st.Deletions, st.ChangedFiles, st.ReviewDecision
				}
			}
		}()
	}
	wg.Wait()
	return incomplete, fail
}

func cmpErr(old, err error) error {
	if old != nil {
		return old
	}
	return err
}

var transientRe = regexp.MustCompile(`(?i)HTTP 50[234]|timed? ?out|timeout|EOF|connection reset`)

// withRetry retries calls that fail with what looks like a transient GitHub
// error (5xx, timeout), which GitHub's search is prone to under load.
func withRetry(run GraphQL) GraphQL {
	return func(ctx context.Context, query string, vars map[string]string) ([]byte, error) {
		var (
			out []byte
			err error
		)
		for attempt := 0; attempt <= retries; attempt++ {
			if out, err = run(ctx, query, vars); err == nil || ctx.Err() != nil || !transientRe.MatchString(err.Error()) {
				break
			}
		}
		return out, err
	}
}

// SearchPRs searches pull requests. repos is only used by scope "all".
func SearchPRs(ctx context.Context, run GraphQL, p SearchParams, repos model.RepoList) (model.PRSearchResult, error) {
	if p.Limit < 1 {
		return model.PRSearchResult{}, fmt.Errorf("limit must be positive")
	}
	run = withRetry(run)
	res := model.PRSearchResult{PRs: []model.PRSummary{}, Scope: p.Scope}
	queries, dropped := BuildSearchQueries(p, repos)
	res.Truncated = dropped
	if len(queries) == 0 {
		return res, nil
	}
	lists := make([][]found, len(queries))
	mores := make([]bool, len(queries))
	errs := make([]error, len(queries))
	var wg sync.WaitGroup
	sem := make(chan struct{}, searchWorkers)
	for i, q := range queries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			lists[i], mores[i], errs[i] = runSearch(ctx, run, q, p.Limit)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return model.PRSearchResult{}, err
		}
	}
	hits, cut := mergePRs(lists, p.Limit)
	incomplete, err := fillStats(ctx, run, hits)
	if err != nil {
		return model.PRSearchResult{}, err
	}
	res.StatsIncomplete = incomplete
	for _, h := range hits {
		res.PRs = append(res.PRs, h.PRSummary)
	}
	res.Truncated = res.Truncated || cut
	for _, m := range mores {
		res.Truncated = res.Truncated || m
	}
	return res, nil
}
