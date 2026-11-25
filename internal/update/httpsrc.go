package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultAPI = "https://api.github.com"
	// maxDownload bounds a single downloaded file.
	maxDownload = 300 << 20
)

// HTTP reads releases anonymously from the GitHub API and release asset URLs.
// It only works for a public repository.
type HTTP struct {
	repo   string
	api    string
	client *http.Client
}

// NewHTTP returns an anonymous HTTPS source. An empty api uses api.github.com;
// a nil client uses a default one.
func NewHTTP(repo, api string, client *http.Client) *HTTP {
	if api == "" {
		api = defaultAPI
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &HTTP{repo: repo, api: strings.TrimRight(api, "/"), client: client}
}

func (h *HTTP) get(ctx context.Context, u, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "breview-self-update")
	res, err := h.client.Do(req)
	if err != nil {
		return nil, classify(err, "")
	}
	if res.StatusCode >= 300 {
		_ = res.Body.Close()
		switch res.StatusCode {
		case http.StatusNotFound:
			// a private repository answers 404 to anonymous requests
			return nil, fmt.Errorf("%w (HTTP 404 from %s; the repository may be private: use the gh CLI)", ErrNotFound, u)
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, fmt.Errorf("%w (HTTP %d from %s)", ErrNotAuthenticated, res.StatusCode, u)
		}
		return nil, fmt.Errorf("GET %s: HTTP %d", u, res.StatusCode)
	}
	return res, nil
}

type apiRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (h *HTTP) release(ctx context.Context, path string) (Release, error) {
	res, err := h.get(ctx, h.api+"/repos/"+h.repo+path, "application/vnd.github+json")
	if err != nil {
		return Release{}, err
	}
	defer res.Body.Close()
	var r apiRelease
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&r); err != nil || r.TagName == "" {
		return Release{}, fmt.Errorf("unexpected release JSON: %v", err)
	}
	rel := Release{Tag: r.TagName, Notes: r.Body, URL: r.HTMLURL, PublishedAt: r.PublishedAt}
	for _, a := range r.Assets {
		rel.Assets = append(rel.Assets, Asset{Name: a.Name, Size: a.Size, URL: a.URL})
	}
	return rel, nil
}

// Latest implements Source.
func (h *HTTP) Latest(ctx context.Context) (Release, error) {
	return h.release(ctx, "/releases/latest")
}

// Get implements Source.
func (h *HTTP) Get(ctx context.Context, tag string) (Release, error) {
	return h.release(ctx, "/releases/tags/"+url.PathEscape(tag))
}

// Download implements Source.
func (h *HTTP) Download(ctx context.Context, rel Release, asset, dir string) (string, error) {
	a, ok := rel.Asset(asset)
	if !ok {
		return "", fmt.Errorf("%w: %s has no asset %s", ErrNotFound, rel.Tag, asset)
	}
	u := a.URL
	if u == "" {
		u = fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", h.repo, url.PathEscape(rel.Tag), url.PathEscape(asset))
	}
	res, err := h.get(ctx, u, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	dst := filepath.Join(dir, filepath.Base(asset))
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, maxDownload+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxDownload {
		err = fmt.Errorf("%s is larger than %d MB", asset, maxDownload>>20)
	}
	if err != nil {
		_ = os.Remove(dst)
		return "", classify(err, "")
	}
	return dst, nil
}
