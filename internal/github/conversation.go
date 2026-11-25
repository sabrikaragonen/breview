package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/sabrikaragonen/breview/internal/model"
)

// maxConversationRounds bounds cursor pagination: each round fetches up to 100
// more issue comments, reviews and review threads.
const maxConversationRounds = 5

// Selections shared by the conversation query and the write mutations, so
// that responses to writes decode into exactly the shapes the conversation does.
const (
	commentFields = `id bodyHTML createdAt url author{ login avatarUrl __typename }`
	threadFields  = `id isResolved isOutdated path line startLine diffSide
      comments(first:50){ pageInfo{hasNextPage} nodes{ ` + commentFields + ` diffHunk } }`
)

const conversationQuery = `
query($owner:String!,$name:String!,$number:Int!,$cc:String,$rc:String,$tc:String,$wc:Boolean!,$wr:Boolean!,$wt:Boolean!){
  repository(owner:$owner,name:$name){ pullRequest(number:$number){
    bodyHTML createdAt author{login}
    comments(first:100,after:$cc) @include(if:$wc){ pageInfo{hasNextPage endCursor} nodes{ ` + commentFields + ` } }
    reviews(first:100,after:$rc) @include(if:$wr){ pageInfo{hasNextPage endCursor} nodes{ ` + commentFields + ` state } }
    reviewThreads(first:100,after:$tc) @include(if:$wt){ pageInfo{hasNextPage endCursor} nodes{ ` + threadFields + ` } }
  } }
}`

// GraphQL runs one GraphQL query with the given variables and returns the raw response.
type GraphQL func(ctx context.Context, query string, vars map[string]string) ([]byte, error)

var typedVars = map[string]bool{"first": true, "number": true, "wc": true, "wr": true, "wt": true, "line": true, "startLine": true}

// RunGraphQL is the GraphQL implementation backed by `gh api graphql`.
// Variables listed in typedVars are passed as integers/booleans (-F), all the
// others as plain strings (-f), which gh never interprets (no @file, no
// coercion), so user text only ever travels in string variables.
func RunGraphQL(ctx context.Context, query string, vars map[string]string) ([]byte, error) {
	args := []string{"api", "graphql", "-f", "query=" + query}
	for k, v := range vars {
		flag := "-f"
		if isTypedVar(k) {
			flag = "-F"
		}
		args = append(args, flag, k+"="+v)
	}
	out, err := gh(ctx, "", args...)
	if err != nil {
		// gh's error repeats the whole query; keep only gh's own message.
		if _, msg, ok := strings.Cut(err.Error(), ": exit status "); ok {
			err = errors.New("gh api graphql: exit status " + msg)
		}
		return nil, err
	}
	return out, nil
}

// GetConversation loads the PR description, comments, reviews and review threads.
// It follows cursors for up to maxConversationRounds pages and reports
// Truncated when more data remained.
func GetConversation(ctx context.Context, run GraphQL, repo string, number int) (model.Conversation, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok {
		return model.Conversation{}, fmt.Errorf("invalid repo %q", repo)
	}
	vars := map[string]string{"owner": owner, "name": name, "number": fmt.Sprint(number), "wc": "true", "wr": "true", "wt": "true"}
	var pages [][]byte
	for round := 0; ; round++ {
		out, err := run(ctx, conversationQuery, vars)
		if err != nil {
			return model.Conversation{}, fmt.Errorf("fetch conversation: %w", err)
		}
		pages = append(pages, out)
		next, err := nextCursors(out)
		if err != nil {
			return model.Conversation{}, err
		}
		if !next.any() || round+1 >= maxConversationRounds {
			break
		}
		for _, c := range []struct{ with, cursor, v string }{
			{"wc", "cc", next.comments}, {"wr", "rc", next.reviews}, {"wt", "tc", next.threads},
		} {
			vars[c.with] = fmt.Sprint(c.v != "")
			if c.v != "" {
				vars[c.cursor] = c.v
			}
		}
	}
	return DecodeConversation(pages...)
}

type cursors struct{ comments, reviews, threads string }

func (c cursors) any() bool { return c.comments != "" || c.reviews != "" || c.threads != "" }

func nextCursors(raw []byte) (cursors, error) {
	pr, err := decodePage(raw)
	if err != nil {
		return cursors{}, err
	}
	var c cursors
	if pr.Comments != nil && pr.Comments.PageInfo.HasNextPage {
		c.comments = pr.Comments.PageInfo.EndCursor
	}
	if pr.Reviews != nil && pr.Reviews.PageInfo.HasNextPage {
		c.reviews = pr.Reviews.PageInfo.EndCursor
	}
	if pr.ReviewThreads != nil && pr.ReviewThreads.PageInfo.HasNextPage {
		c.threads = pr.ReviewThreads.PageInfo.EndCursor
	}
	return c, nil
}

type gqlActor struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl"`
	Typename  string `json:"__typename"`
}

type gqlComment struct {
	ID        string    `json:"id"`
	BodyHTML  string    `json:"bodyHTML"`
	CreatedAt string    `json:"createdAt"`
	URL       string    `json:"url"`
	State     string    `json:"state"`
	DiffHunk  string    `json:"diffHunk"`
	Author    *gqlActor `json:"author"`
}

type gqlPageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type gqlConn[T any] struct {
	PageInfo gqlPageInfo `json:"pageInfo"`
	Nodes    []T         `json:"nodes"`
}

type gqlThread struct {
	ID         string              `json:"id"`
	IsResolved bool                `json:"isResolved"`
	IsOutdated bool                `json:"isOutdated"`
	Path       string              `json:"path"`
	Line       *int                `json:"line"`
	StartLine  *int                `json:"startLine"`
	DiffSide   string              `json:"diffSide"`
	Comments   gqlConn[gqlComment] `json:"comments"`
}

type gqlPR struct {
	BodyHTML      string               `json:"bodyHTML"`
	CreatedAt     string               `json:"createdAt"`
	Author        *gqlActor            `json:"author"`
	Comments      *gqlConn[gqlComment] `json:"comments"`
	Reviews       *gqlConn[gqlComment] `json:"reviews"`
	ReviewThreads *gqlConn[gqlThread]  `json:"reviewThreads"`
}

func decodePage(raw []byte) (gqlPR, error) {
	var v struct {
		Data struct {
			Repository *struct {
				PullRequest *gqlPR `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return gqlPR{}, fmt.Errorf("decode conversation: %w", err)
	}
	if v.Data.Repository == nil || v.Data.Repository.PullRequest == nil {
		if len(v.Errors) > 0 {
			return gqlPR{}, errors.New("GitHub GraphQL: " + v.Errors[0].Message)
		}
		return gqlPR{}, errors.New("pull request not found")
	}
	return *v.Data.Repository.PullRequest, nil
}

func mapComment(c gqlComment, kind string) model.Comment {
	login, avatar := "ghost", ""
	isBot := false
	if c.Author != nil {
		login, avatar = c.Author.Login, c.Author.AvatarURL
		isBot = c.Author.Typename == "Bot" || strings.HasSuffix(login, "[bot]")
	}
	out := model.Comment{
		ID: c.ID, Kind: kind, Author: login, IsBot: isBot, AvatarURL: avatar,
		CreatedAt: c.CreatedAt, URL: c.URL, HTML: c.BodyHTML,
	}
	if kind == model.KindReview {
		out.ReviewState = c.State
	}
	return out
}

// DecodeConversation maps one or more GraphQL responses (successive pages of
// the same PR; the first one carries the description) to the API model. It
// never returns nil slices.
func DecodeConversation(pages ...[]byte) (model.Conversation, error) {
	conv := model.Conversation{Comments: []model.Comment{}, Threads: []model.Thread{}}
	for i, raw := range pages {
		pr, err := decodePage(raw)
		if err != nil {
			return model.Conversation{}, err
		}
		if i == 0 {
			conv.Description = model.Description{HTML: strings.TrimSpace(pr.BodyHTML), CreatedAt: pr.CreatedAt, Author: "ghost"}
			if pr.Author != nil {
				conv.Description.Author = pr.Author.Login
			}
		}
		last := i == len(pages)-1
		if pr.Comments != nil {
			for _, c := range pr.Comments.Nodes {
				conv.Comments = append(conv.Comments, mapComment(c, model.KindComment))
			}
			conv.Truncated = conv.Truncated || (last && pr.Comments.PageInfo.HasNextPage)
		}
		if pr.Reviews != nil {
			for _, r := range pr.Reviews.Nodes {
				if strings.TrimSpace(r.BodyHTML) == "" && r.State != "APPROVED" && r.State != "CHANGES_REQUESTED" {
					continue
				}
				conv.Comments = append(conv.Comments, mapComment(r, model.KindReview))
			}
			conv.Truncated = conv.Truncated || (last && pr.Reviews.PageInfo.HasNextPage)
		}
		if pr.ReviewThreads != nil {
			for _, t := range pr.ReviewThreads.Nodes {
				if len(t.Comments.Nodes) == 0 {
					continue
				}
				th := mapThread(t)
				conv.Threads = append(conv.Threads, th)
				conv.Truncated = conv.Truncated || t.Comments.PageInfo.HasNextPage
			}
			conv.Truncated = conv.Truncated || (last && pr.ReviewThreads.PageInfo.HasNextPage)
		}
	}
	sort.SliceStable(conv.Comments, func(a, b int) bool { return conv.Comments[a].CreatedAt < conv.Comments[b].CreatedAt })
	sort.SliceStable(conv.Threads, func(a, b int) bool {
		x, y := conv.Threads[a], conv.Threads[b]
		if x.Path != y.Path {
			return x.Path < y.Path
		}
		switch {
		case x.Line == nil || y.Line == nil:
			return x.Line != nil && y.Line == nil // null lines last
		default:
			return *x.Line < *y.Line
		}
	})
	return conv, nil
}

// mapThread maps a thread with at least one comment to the API model.
func mapThread(t gqlThread) model.Thread {
	th := model.Thread{
		ID: t.ID, Path: t.Path, Line: t.Line, StartLine: t.StartLine, Side: t.DiffSide,
		IsResolved: t.IsResolved, IsOutdated: t.IsOutdated,
		DiffHunk: t.Comments.Nodes[0].DiffHunk, Comments: make([]model.Comment, 0, len(t.Comments.Nodes)),
	}
	if th.Side != "LEFT" {
		th.Side = "RIGHT"
	}
	for _, c := range t.Comments.Nodes {
		th.Comments = append(th.Comments, mapComment(c, model.KindInline))
	}
	sort.SliceStable(th.Comments, func(a, b int) bool { return th.Comments[a].CreatedAt < th.Comments[b].CreatedAt })
	return th
}
