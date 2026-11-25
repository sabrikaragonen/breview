package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestChainOrder(t *testing.T) {
	gh, web := newFakeSource("0.3.0"), newFakeSource("0.2.9")
	chain := Chain{gh, web}
	ctx := context.Background()

	rel, err := chain.Latest(ctx)
	if err != nil || rel.Tag != "v0.3.0" || web.count("latest") != 0 {
		t.Fatalf("first source must win and the second stay untouched: %v %v %v", rel.Tag, err, web.calls)
	}

	gh.latestErr = ErrNotAuthenticated
	rel, err = chain.Latest(ctx)
	if err != nil || rel.Tag != "v0.2.9" || gh.count("latest") != 2 || web.count("latest") != 1 {
		t.Fatalf("fallback to the second source: %v %v", rel.Tag, err)
	}

	web.latestErr = ErrNoNetwork
	_, err = chain.Latest(ctx)
	if !errors.Is(err, ErrNotAuthenticated) || !errors.Is(err, ErrNoNetwork) {
		t.Errorf("when every source fails the error should carry all of them: %v", err)
	}

	gh.dlErr = errors.New("gh broke")
	web.addAsset("a", []byte("data"))
	p, err := chain.Download(ctx, rel, "a", t.TempDir())
	if err != nil || filepath.Base(p) != "a" || gh.count("download") != 1 || web.count("download a") != 1 {
		t.Errorf("download fallback: %v %v", p, err)
	}
	if _, err := (Chain{}).Latest(ctx); err == nil {
		t.Error("an empty chain must fail")
	}
}

func TestGHSource(t *testing.T) {
	var calls [][]string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		if args[1] == "view" {
			return []byte(`{"tagName":"v0.2.0","body":"notes","url":"https://github.com/o/r/releases/tag/v0.2.0","publishedAt":"2026-05-01T10:00:00Z","assets":[{"name":"checksums.txt","size":5,"url":"https://x/checksums.txt"}]}`), nil
		}
		return nil, nil
	}
	g := NewGH("o/r", run)
	rel, err := g.Latest(context.Background())
	if err != nil || rel.Tag != "v0.2.0" || rel.Notes != "notes" || len(rel.Assets) != 1 || rel.PublishedAt.Year() != 2026 {
		t.Fatalf("%+v %v", rel, err)
	}
	if _, err := g.Get(context.Background(), "v0.1.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Download(context.Background(), rel, "checksums.txt", "/tmp/d"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"release", "view", "--repo", "o/r", "--json", "tagName,body,url,publishedAt,assets"},
		{"release", "view", "v0.1.0", "--repo", "o/r", "--json", "tagName,body,url,publishedAt,assets"},
		{"release", "download", "v0.2.0", "--repo", "o/r", "--dir", "/tmp/d", "--pattern", "checksums.txt", "--clobber"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("gh invocations:\n got %v\nwant %v", calls, want)
	}
}

func TestGHErrors(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want error
	}{
		"not logged in": {&ghError{err: errors.New("exit 4"), stderr: "To get started with GitHub CLI, please run:  gh auth login"}, ErrNotAuthenticated},
		"no release":    {&ghError{err: errors.New("exit 1"), stderr: "release not found"}, ErrNotFound},
		"offline":       {&ghError{err: errors.New("exit 1"), stderr: `error connecting to api.github.com: dial tcp: lookup api.github.com: no such host`}, ErrNoNetwork},
	} {
		g := NewGH("o/r", func(context.Context, ...string) ([]byte, error) { return nil, c.err })
		if _, err := g.Latest(context.Background()); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	g := NewGH("o/r", func(context.Context, ...string) ([]byte, error) {
		return nil, &ghError{err: errors.New("x"), stderr: "boom"}
	})
	if _, err := g.Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("unclassified errors keep gh's message: %v", err)
	}
}

func TestHTTPSource(t *testing.T) {
	mux := http.NewServeMux()
	var base string
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			http.Error(w, "need UA", 403)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v0.5.0","body":"b","html_url":"https://h/r","published_at":"2026-06-01T00:00:00Z","assets":[{"name":"a.bin","size":3,"browser_download_url":"%s/dl/a.bin"}]}`, base)
	})
	mux.HandleFunc("/repos/o/r/releases/tags/v0.0.1", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/repos/o/r/releases/tags/v0.0.2", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 401) })
	mux.HandleFunc("/dl/a.bin", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("abc")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	base = srv.URL
	h := NewHTTP("o/r", srv.URL, nil)
	ctx := context.Background()
	rel, err := h.Latest(ctx)
	if err != nil || rel.Tag != "v0.5.0" || rel.URL != "https://h/r" || len(rel.Assets) != 1 {
		t.Fatalf("%+v %v", rel, err)
	}
	dir := t.TempDir()
	p, err := h.Download(ctx, rel, "a.bin", dir)
	if data, _ := os.ReadFile(p); err != nil || string(data) != "abc" {
		t.Fatalf("download: %v %q", err, p)
	}
	if _, err := h.Download(ctx, rel, "missing", dir); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing asset: %v", err)
	}
	if _, err := h.Get(ctx, "v0.0.1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	if _, err := h.Get(ctx, "v0.0.2"); !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("401: %v", err)
	}
	srv.Close()
	if _, err := h.Latest(ctx); !errors.Is(err, ErrNoNetwork) {
		t.Errorf("closed server: %v", err)
	}
}

func TestFirstLines(t *testing.T) {
	got := FirstLines("\n  one  \r\n\ntwo\nthree\n"+strings.Repeat("x", 200), 3)
	if len(got) != 3 || got[0] != "one" || got[2] != "three" {
		t.Errorf("%q", got)
	}
	if l := FirstLines(strings.Repeat("é", 300), 1)[0]; len([]rune(l)) != 120 {
		t.Errorf("long line not truncated: %d", len([]rune(l)))
	}
}

func TestSourceFromEnv(t *testing.T) {
	if _, ok := SourceFromEnv(func(string) string { return "" }).(Chain); !ok {
		t.Error("default source must be gh then HTTPS")
	}
	if _, ok := SourceFromEnv(func(string) string { return "http://127.0.0.1:1" }).(*HTTP); !ok {
		t.Error("BREVIEW_UPDATE_API must select the HTTPS source only")
	}
}
