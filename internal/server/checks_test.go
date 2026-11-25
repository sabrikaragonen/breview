package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

func TestChecksHandler(t *testing.T) {
	calls := 0
	h := New(Options{
		Config:   Config{DefaultRepo: "o/r"},
		Sessions: session.NewManager(context.Background(), nil, nil),
		Checks: func(_ context.Context, repo string, n int) (model.Checks, error) {
			calls++
			if n == 404 {
				return model.Checks{}, errors.New("pull request not found")
			}
			return model.Checks{Overall: model.ChecksPending, Mergeable: "MERGEABLE", Checks: []model.Check{{Name: repo, Status: "queued"}}}, nil
		},
	})
	rec := get(h, "/api/checks?repo=a/b&number=5", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"overall":"pending"`) || !strings.Contains(rec.Body.String(), `"name":"a/b"`) ||
		!strings.Contains(rec.Body.String(), `"isRequired":false`) {
		t.Errorf("checks: %d %s", rec.Code, rec.Body)
	}
	get(h, "/api/checks?repo=a/b&number=5", "")
	if calls != 1 {
		t.Errorf("cache miss: calls = %d", calls)
	}
	get(h, "/api/checks?repo=a/b&number=6", "")
	get(h, "/api/checks?repo=a/b&number=5&refresh=1", "")
	if calls != 3 {
		t.Errorf("calls = %d, want 3 (other PR + refresh)", calls)
	}
	if rec := get(h, "/api/checks?repo=a/b&number=404", ""); rec.Code != 502 || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("fetch error: %d %s", rec.Code, rec.Body)
	}
	for _, u := range []string{"/api/checks", "/api/checks?repo=../x&number=1", "/api/checks?repo=a/b&number=x"} {
		if rec := get(h, u, ""); rec.Code != 400 {
			t.Errorf("%s: %d %s", u, rec.Code, rec.Body)
		}
	}
	local := New(Options{Config: Config{Local: true}, Local: &session.Entry{}})
	if rec := get(local, "/api/checks", ""); rec.Code != 400 {
		t.Errorf("local mode: %d", rec.Code)
	}
}
