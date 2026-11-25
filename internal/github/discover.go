package github

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/sabrikaragonen/breview/internal/model"
)

// Limits of the discovery endpoints.
const (
	// MaxRepos bounds the repository list; more repositories set truncated.
	MaxRepos = 1000
	// countBatch is how many repositories one open-PR-count query covers.
	countBatch = 25
	// countWorkers is the number of concurrent open-PR-count queries.
	countWorkers = 6
)

const repoFields = `id nameWithOwner name owner{login} isPrivate isFork isArchived description pushedAt viewerPermission`

// The open-PR count is by far the most expensive field (about +2.5 s per 100
// repositories when selected in the paged list), so it is not part of the list
// query but fetched afterwards in small concurrent batches.
const (
	reposQuery = `query($c:String){ viewer{ repositories(first:100, after:$c,
  affiliations:[OWNER,COLLABORATOR,ORGANIZATION_MEMBER], ownerAffiliations:[OWNER,COLLABORATOR,ORGANIZATION_MEMBER],
  orderBy:{field:PUSHED_AT,direction:DESC}){ pageInfo{hasNextPage endCursor} nodes{ ` + repoFields + ` } } } }`
	viewerOrgsQuery = `query{ viewer{ login organizations(first:100){ nodes{ login } } } }`
)

type repoNode struct {
	ID            string `json:"id"`
	NameWithOwner string `json:"nameWithOwner"`
	Name          string `json:"name"`
	Owner         struct {
		Login string `json:"login"`
	} `json:"owner"`
	IsPrivate        bool    `json:"isPrivate"`
	IsFork           bool    `json:"isFork"`
	IsArchived       bool    `json:"isArchived"`
	Description      *string `json:"description"`
	PushedAt         *string `json:"pushedAt"`
	ViewerPermission *string `json:"viewerPermission"`
}

type repoPage struct {
	Nodes   []repoNode
	HasNext bool
	Cursor  string
}

func decodeRepoPage(raw []byte) (repoPage, error) {
	var d struct {
		Viewer struct {
			Repositories struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []*repoNode `json:"nodes"`
			} `json:"repositories"`
		} `json:"viewer"`
	}
	if err := decodeData(raw, &d); err != nil {
		return repoPage{}, err
	}
	p := repoPage{HasNext: d.Viewer.Repositories.PageInfo.HasNextPage, Cursor: d.Viewer.Repositories.PageInfo.EndCursor}
	for _, n := range d.Viewer.Repositories.Nodes {
		if n != nil && n.NameWithOwner != "" {
			p.Nodes = append(p.Nodes, *n)
		}
	}
	return p, nil
}

// decodeData unwraps a GraphQL response ({"data": ..., "errors": [...]}).
func decodeData(raw []byte, dst any) error {
	var env gqlEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return &StatusError{502, "decode GitHub response: " + err.Error()}
	}
	if len(env.Errors) > 0 {
		return mapError(fmt.Errorf("%s", env.Errors[0].Message))
	}
	if err := json.Unmarshal(env.Data, dst); err != nil {
		return &StatusError{502, "decode GitHub response: " + err.Error()}
	}
	return nil
}

func (n repoNode) summary() model.RepoSummary {
	owner, name, _ := strings.Cut(n.NameWithOwner, "/")
	s := model.RepoSummary{
		NameWithOwner: n.NameWithOwner, Owner: owner, Name: name,
		IsPrivate: n.IsPrivate, IsFork: n.IsFork, IsArchived: n.IsArchived,
	}
	if n.Owner.Login != "" {
		s.Owner = n.Owner.Login
	}
	if n.Name != "" {
		s.Name = n.Name
	}
	if n.Description != nil {
		s.Description = *n.Description
	}
	if n.PushedAt != nil {
		s.PushedAt = *n.PushedAt
	}
	if n.ViewerPermission != nil {
		s.ViewerPermission = *n.ViewerPermission
	}
	return s
}

var nodeIDRe = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,64}$`)

// buildCountsQuery returns a query for the open PR counts of the repositories
// with the given node ids. Ids are validated, since they are inlined.
func buildCountsQuery(ids []string) (string, error) {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		if !nodeIDRe.MatchString(id) {
			return "", fmt.Errorf("invalid repository id %q", id)
		}
		quoted[i] = `"` + id + `"`
	}
	return `query{ nodes(ids:[` + strings.Join(quoted, ",") + `]){ ... on Repository{ id pullRequests(states:OPEN){ totalCount } } } }`, nil
}

func decodeCounts(raw []byte) (map[string]int, error) {
	var d struct {
		Nodes []*struct {
			ID           string `json:"id"`
			PullRequests *struct {
				TotalCount int `json:"totalCount"`
			} `json:"pullRequests"`
		} `json:"nodes"`
	}
	if err := decodeData(raw, &d); err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, n := range d.Nodes {
		if n != nil && n.ID != "" && n.PullRequests != nil {
			out[n.ID] = n.PullRequests.TotalCount
		}
	}
	return out, nil
}

// sortRepos orders by pushedAt descending (never-pushed last), then by name.
func sortRepos(repos []model.RepoSummary) {
	sort.SliceStable(repos, func(i, j int) bool {
		if repos[i].PushedAt != repos[j].PushedAt {
			return repos[i].PushedAt > repos[j].PushedAt
		}
		return repos[i].NameWithOwner < repos[j].NameWithOwner
	})
}

// ListRepos lists the repositories the viewer owns, collaborates on or reaches
// through an organisation, newest push first, with their open PR counts. Pages
// are followed by cursor up to MaxRepos; the PR counts of each page are
// fetched concurrently while the next page loads.
func ListRepos(ctx context.Context, run GraphQL) (model.RepoList, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	run = withRetry(run)

	var (
		wg      sync.WaitGroup
		viewer  string
		orgs    []string
		orgsErr error
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		var d struct {
			Viewer struct {
				Login         string `json:"login"`
				Organizations struct {
					Nodes []*struct {
						Login string `json:"login"`
					} `json:"nodes"`
				} `json:"organizations"`
			} `json:"viewer"`
		}
		if orgsErr = call(ctx, run, viewerOrgsQuery, nil, &d); orgsErr != nil {
			return
		}
		viewer = d.Viewer.Login
		for _, o := range d.Viewer.Organizations.Nodes {
			if o != nil && o.Login != "" {
				orgs = append(orgs, o.Login)
			}
		}
	}()

	var (
		mu       sync.Mutex
		counts   = map[string]int{}
		countErr error
		sem      = make(chan struct{}, countWorkers)
	)
	fetchCounts := func(ids []string) {
		defer wg.Done()
		sem <- struct{}{}
		defer func() { <-sem }()
		m, err := fetchCountBatch(ctx, run, ids)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			if countErr == nil {
				countErr = err
			}
			return
		}
		for k, v := range m {
			counts[k] = v
		}
	}

	var nodes []repoNode
	truncated := false
	vars := map[string]string{}
	for {
		raw, err := run(ctx, reposQuery, vars)
		var page repoPage
		if err == nil {
			page, err = decodeRepoPage(raw)
		}
		if err != nil {
			cancel()
			wg.Wait()
			return model.RepoList{}, mapError(err)
		}
		if room := MaxRepos - len(nodes); len(page.Nodes) > room {
			page.Nodes, page.HasNext = page.Nodes[:room], true
		}
		for i := 0; i < len(page.Nodes); i += countBatch {
			ids := make([]string, 0, countBatch)
			for _, n := range page.Nodes[i:min(i+countBatch, len(page.Nodes))] {
				ids = append(ids, n.ID)
			}
			wg.Add(1)
			go fetchCounts(ids)
		}
		nodes = append(nodes, page.Nodes...)
		if !page.HasNext || page.Cursor == "" {
			break
		}
		if len(nodes) >= MaxRepos {
			truncated = true
			break
		}
		vars = map[string]string{"c": page.Cursor}
	}
	wg.Wait()
	if orgsErr != nil {
		return model.RepoList{}, orgsErr
	}
	if countErr != nil {
		return model.RepoList{}, countErr
	}
	repos := make([]model.RepoSummary, 0, len(nodes))
	seen := map[string]bool{}
	for _, n := range nodes {
		if seen[n.NameWithOwner] {
			continue
		}
		seen[n.NameWithOwner] = true
		s := n.summary()
		s.OpenPRs = counts[n.ID]
		repos = append(repos, s)
	}
	sortRepos(repos)
	sort.Strings(orgs)
	return model.RepoList{Viewer: viewer, Repos: repos, Truncated: truncated, Orgs: orgs}, nil
}

func fetchCountBatch(ctx context.Context, run GraphQL, ids []string) (map[string]int, error) {
	q, err := buildCountsQuery(ids)
	if err != nil {
		return nil, err
	}
	raw, err := run(ctx, q, nil)
	if err != nil {
		return nil, mapError(err)
	}
	return decodeCounts(raw)
}
