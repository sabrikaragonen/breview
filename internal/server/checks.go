package server

import (
	"context"
	"net/http"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
)

// ChecksFetcher loads the CI status of a (validated) PR's head commit. Read-only.
type ChecksFetcher func(ctx context.Context, repo string, number int) (model.Checks, error)

// checksTTL is how long a PR's CI status is reused unless refresh=1.
const checksTTL = 20 * time.Second

// checksHandler serves GET /api/checks?repo&number[&refresh=1].
func checksHandler(s *srv, fetch ChecksFetcher) http.HandlerFunc {
	var cache ttlCache[model.Checks]
	return func(w http.ResponseWriter, r *http.Request) {
		if s.o.Config.Local || fetch == nil {
			writeErr(w, http.StatusBadRequest, "CI status is not available in local mode")
			return
		}
		key, _, err := s.target(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		c, err := cache.get(r.Context(), userKey(r.Context(), key.String()), checksTTL, r.URL.Query().Get("refresh") == "1",
			func(ctx context.Context) (model.Checks, error) { return fetch(ctx, key.Repo, key.Number) })
		if err != nil {
			if r.Context().Err() == nil {
				writeErr(w, http.StatusBadGateway, err.Error())
			}
			return
		}
		writeJSON(w, http.StatusOK, c)
	}
}
