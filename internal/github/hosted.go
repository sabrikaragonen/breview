package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var (
	rateLimitRe = regexp.MustCompile(`(?i)rate limit|HTTP 429`)
	noAccessRe  = regexp.MustCompile(`(?i)HTTP (403|404|451)`)
	emptyRepoRe = regexp.MustCompile(`(?i)repository is empty`)
)

// AuthUser returns the login of the token in ctx. A *StatusError of code 401
// means GitHub rejects the token.
func AuthUser(ctx context.Context) (string, error) {
	out, err := gh(ctx, "", "api", "user")
	if err != nil {
		switch {
		case rateLimitRe.MatchString(err.Error()):
			return "", &StatusError{http.StatusTooManyRequests, "GitHub's rate limit is used up for this token; try again later"}
		case authRe.MatchString(err.Error()):
			return "", &StatusError{http.StatusUnauthorized, "GitHub rejected this token"}
		case noAccessRe.MatchString(err.Error()):
			return "", &StatusError{http.StatusForbidden, "GitHub does not let this token read its own user; use a personal access token"}
		}
		return "", &StatusError{http.StatusBadGateway, "could not reach GitHub to check the token"}
	}
	var v struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.Login == "" {
		return "", &StatusError{http.StatusBadGateway, "unexpected answer from GitHub while checking the token"}
	}
	return v.Login, nil
}

// errNoRepo does not say whether the repository exists.
var errNoRepo = &StatusError{http.StatusNotFound, "repository not found, or your token cannot read it (an organisation may require SSO authorisation of the token)"}

// CheckRepo proves that the token in ctx can read the metadata and the contents
// of repo ("owner/name", already validated) and returns the repository's id.
func CheckRepo(ctx context.Context, repo string) (string, error) {
	fail := func(err error) error {
		switch msg := err.Error(); {
		case rateLimitRe.MatchString(msg):
			return &StatusError{http.StatusTooManyRequests, "GitHub's rate limit is used up for this token; try again later"}
		case authRe.MatchString(msg):
			return &StatusError{http.StatusUnauthorized, "GitHub rejected this token"}
		case noAccessRe.MatchString(msg):
			return errNoRepo
		}
		return &StatusError{http.StatusBadGateway, "could not check access to the repository"}
	}
	out, err := gh(ctx, "", "api", "repos/"+repo)
	if err != nil {
		return "", fail(err)
	}
	var v struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.ID == 0 {
		return "", fail(errors.New("unexpected answer"))
	}
	// A renamed repository redirects; its old name is not an alias here.
	if !strings.EqualFold(v.FullName, repo) {
		return "", errNoRepo
	}
	// Metadata alone is not enough: cached reviews contain file contents.
	if _, err := gh(ctx, "", "api", "repos/"+repo+"/commits?per_page=1"); err != nil && !emptyRepoRe.MatchString(err.Error()) {
		return "", fail(err)
	}
	return strconv.FormatInt(v.ID, 10), nil
}
