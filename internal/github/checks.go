package github

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// maxCheckRounds bounds cursor pagination of the check contexts (100 per page).
const maxCheckRounds = 5

// checksQuery reads the status check rollup of the PR's head commit. Both
// CheckRun (GitHub Actions and other apps) and StatusContext (legacy commit
// statuses) are members of StatusCheckRollup.contexts.
const checksQuery = `
query($owner:String!,$name:String!,$number:Int!,$cc:String){
  repository(owner:$owner,name:$name){ pullRequest(number:$number){
    mergeable reviewDecision
    commits(last:1){ nodes{ commit{ statusCheckRollup{ contexts(first:100,after:$cc){
      pageInfo{hasNextPage endCursor}
      nodes{
        __typename
        ... on CheckRun { name status conclusion detailsUrl startedAt completedAt
          isRequired(pullRequestNumber:$number)
          checkSuite{ app{name} workflowRun{ workflow{name} } } }
        ... on StatusContext { context state targetUrl createdAt
          isRequired(pullRequestNumber:$number) }
      }
    } } } } }
  } }
}`

type checkPageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type checksPage struct {
	Data struct {
		Repository *struct {
			PullRequest *struct {
				Mergeable      string `json:"mergeable"`
				ReviewDecision string `json:"reviewDecision"`
				Commits        struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup *struct {
								Contexts struct {
									PageInfo checkPageInfo  `json:"pageInfo"`
									Nodes    []checkContext `json:"nodes"`
								} `json:"contexts"`
							} `json:"statusCheckRollup"`
						} `json:"commit"`
					} `json:"nodes"`
				} `json:"commits"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type checkContext struct {
	Typename    string `json:"__typename"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	DetailsURL  string `json:"detailsUrl"`
	StartedAt   string `json:"startedAt"`
	CompletedAt string `json:"completedAt"`
	IsRequired  bool   `json:"isRequired"`
	CheckSuite  *struct {
		App         *struct{ Name string } `json:"app"`
		WorkflowRun *struct {
			Workflow *struct{ Name string } `json:"workflow"`
		} `json:"workflowRun"`
	} `json:"checkSuite"`
	// StatusContext
	Context   string `json:"context"`
	State     string `json:"state"`
	TargetURL string `json:"targetUrl"`
	CreatedAt string `json:"createdAt"`
}

// GetChecks loads the CI status of a PR's head commit. It is read-only.
func GetChecks(ctx context.Context, run GraphQL, repo string, number int) (model.Checks, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return model.Checks{}, fmt.Errorf("invalid repo %q", repo)
	}
	vars := map[string]string{"owner": owner, "name": name, "number": fmt.Sprint(number)}
	var pages [][]byte
	for round := 0; round < maxCheckRounds; round++ {
		out, err := run(ctx, checksQuery, vars)
		if err != nil {
			return model.Checks{}, fmt.Errorf("fetch checks: %w", err)
		}
		pages = append(pages, out)
		var p checksPage
		if err := json.Unmarshal(out, &p); err != nil {
			return model.Checks{}, fmt.Errorf("decode checks: %w", err)
		}
		next := ""
		if pr := p.Data.Repository; pr != nil && pr.PullRequest != nil && len(pr.PullRequest.Commits.Nodes) > 0 {
			if r := pr.PullRequest.Commits.Nodes[0].Commit.StatusCheckRollup; r != nil && r.Contexts.PageInfo.HasNextPage {
				next = r.Contexts.PageInfo.EndCursor
			}
		}
		if next == "" {
			break
		}
		vars["cc"] = next
	}
	return DecodeChecks(pages...)
}

// DecodeChecks decodes one or more pages of the checks query (later pages add
// more contexts) into the API shape.
func DecodeChecks(pages ...[]byte) (model.Checks, error) {
	out := model.Checks{Overall: model.ChecksNone, Checks: []model.Check{}}
	for i, raw := range pages {
		var p checksPage
		if err := json.Unmarshal(raw, &p); err != nil {
			return out, fmt.Errorf("decode checks: %w", err)
		}
		if len(p.Errors) > 0 {
			return out, fmt.Errorf("github: %s", p.Errors[0].Message)
		}
		repo := p.Data.Repository
		if repo == nil || repo.PullRequest == nil {
			return out, fmt.Errorf("pull request not found")
		}
		pr := repo.PullRequest
		if i == 0 {
			out.Mergeable, out.ReviewDecision = pr.Mergeable, pr.ReviewDecision
		}
		if len(pr.Commits.Nodes) == 0 || pr.Commits.Nodes[0].Commit.StatusCheckRollup == nil {
			continue
		}
		for _, c := range pr.Commits.Nodes[0].Commit.StatusCheckRollup.Contexts.Nodes {
			if ck, ok := c.check(); ok {
				out.Checks = append(out.Checks, ck)
			}
		}
	}
	sort.SliceStable(out.Checks, func(i, j int) bool {
		a, b := out.Checks[i], out.Checks[j]
		if ra, rb := checkRank(a), checkRank(b); ra != rb {
			return ra < rb
		}
		if a.Workflow != b.Workflow {
			return a.Workflow < b.Workflow
		}
		return a.Name < b.Name
	})
	out.Overall = Overall(out.Checks)
	return out, nil
}

func (c checkContext) check() (model.Check, bool) {
	switch c.Typename {
	case "CheckRun":
		ck := model.Check{
			Name: c.Name, Status: strings.ToLower(c.Status), Conclusion: strings.ToLower(c.Conclusion),
			URL: c.DetailsURL, StartedAt: c.StartedAt, CompletedAt: c.CompletedAt, IsRequired: c.IsRequired,
		}
		if s := c.CheckSuite; s != nil {
			switch {
			case s.WorkflowRun != nil && s.WorkflowRun.Workflow != nil:
				ck.Workflow = s.WorkflowRun.Workflow.Name
			case s.App != nil:
				ck.Workflow = s.App.Name
			}
		}
		return ck, true
	case "StatusContext":
		ck := model.Check{
			Name: c.Context, URL: c.TargetURL, StartedAt: c.CreatedAt, IsRequired: c.IsRequired,
		}
		switch c.State {
		case "SUCCESS":
			ck.Status, ck.Conclusion, ck.CompletedAt = "completed", "success", c.CreatedAt
		case "FAILURE", "ERROR":
			ck.Status, ck.Conclusion, ck.CompletedAt = "completed", "failure", c.CreatedAt
		default: // PENDING, EXPECTED
			ck.Status = "pending"
		}
		return ck, true
	}
	return model.Check{}, false
}

// isFailing reports a completed check that should block: a failed, timed out,
// cancelled or unstartable run, or one that needs action.
func isFailing(c model.Check) bool {
	switch c.Conclusion {
	case "failure", "timed_out", "cancelled", "startup_failure", "action_required", "stale":
		return true
	}
	return false
}

func isPending(c model.Check) bool { return c.Status != "completed" }

func checkRank(c model.Check) int {
	switch {
	case isFailing(c):
		return 0
	case isPending(c):
		return 1
	case c.Conclusion == "success":
		return 3
	}
	return 2 // skipped, neutral
}

// Overall summarises checks: failure beats pending beats success; only
// skipped/neutral checks give neutral; no checks give none.
func Overall(checks []model.Check) string {
	if len(checks) == 0 {
		return model.ChecksNone
	}
	pending, success := false, false
	for _, c := range checks {
		switch {
		case isFailing(c):
			return model.ChecksFailure
		case isPending(c):
			pending = true
		case c.Conclusion == "success":
			success = true
		}
	}
	switch {
	case pending:
		return model.ChecksPending
	case success:
		return model.ChecksSuccess
	}
	return model.ChecksNeutral
}
