package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"

	"github.com/sabrikaragonen/breview/internal/ai"
	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
)

// AI summary endpoints. They only ever start a local CLI process on an explicit
// request and never reach GitHub.

type aiReq struct {
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Scope    string `json:"scope"`
	NodeID   string `json:"nodeId"`
	Provider string `json:"provider"`
	Refresh  bool   `json:"refresh"`
}

func (s *srv) aiProviders(w http.ResponseWriter, r *http.Request) {
	if s.o.AI == nil {
		writeJSON(w, http.StatusOK, model.AIProviders{Providers: []model.AIProvider{}})
		return
	}
	writeJSON(w, http.StatusOK, s.o.AI.Providers(r.Context()))
}

// aiRequest resolves the PR of an AI request into a service request.
func (s *srv) aiRequest(ctx context.Context, q aiReq) (ai.Request, int, error) {
	req := ai.Request{Scope: q.Scope, NodeID: q.NodeID, Provider: q.Provider, Refresh: q.Refresh}
	if s.o.Local != nil && q.Repo == "" && q.Number == 0 {
		sum := sha256.Sum256([]byte(s.o.Local.Review.PR.Repo))
		req.Repo, req.Review = "local/"+hex.EncodeToString(sum[:])[:12], s.o.Local.Review
		return req, 0, nil
	}
	if s.o.Sessions == nil {
		return req, http.StatusBadRequest, errors.New("this server is in local mode: omit repo and number")
	}
	key := session.Key{Repo: q.Repo, Number: q.Number}
	if err := session.ValidKey(key); err != nil {
		return req, http.StatusBadRequest, err
	}
	e, ok := s.o.Sessions.Peek(key)
	if !ok {
		var err error
		if e, err = s.o.Sessions.Review(ctx, key, false); err != nil {
			return req, http.StatusBadGateway, err
		}
	}
	req.Repo, req.Number, req.Review = key.Repo, key.Number, e.Review
	return req, 0, nil
}

func writeAIError(w http.ResponseWriter, err error) {
	var ae *ai.Error
	if errors.As(err, &ae) {
		writeErr(w, ae.Code, ae.Msg)
		return
	}
	writeErr(w, http.StatusBadGateway, err.Error())
}

func (s *srv) aiAvailable(w http.ResponseWriter) bool {
	if s.o.AI == nil {
		writeErr(w, http.StatusNotFound, "AI summaries are not available")
		return false
	}
	return true
}

// postAISummary starts (or joins, or answers from the cache) a summary job.
func (s *srv) postAISummary(w http.ResponseWriter, r *http.Request) {
	if !s.aiAvailable(w) {
		return
	}
	var body aiReq
	if !decodeBody(w, r, &body) {
		return
	}
	if body.NodeID != "" && !validNodeID(body.NodeID) {
		writeErr(w, http.StatusBadRequest, "invalid nodeId")
		return
	}
	req, code, err := s.aiRequest(r.Context(), body)
	if err != nil {
		if r.Context().Err() == nil {
			writeErr(w, code, err.Error())
		}
		return
	}
	job, err := s.o.AI.Start(r.Context(), req)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// getAISummary polls a job (?jobId=), or, with repo/number/scope/nodeId/provider
// instead, reports the running or cached summary for them without starting anything.
func (s *srv) getAISummary(w http.ResponseWriter, r *http.Request) {
	if !s.aiAvailable(w) {
		return
	}
	q := r.URL.Query()
	if id := q.Get("jobId"); id != "" {
		job, ok := s.o.AI.Get(id)
		if !ok {
			writeErr(w, http.StatusNotFound, "unknown job (the server may have restarted)")
			return
		}
		writeJSON(w, http.StatusOK, job)
		return
	}
	n := 0
	if v := q.Get("number"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			writeErr(w, http.StatusBadRequest, "number must be a positive integer")
			return
		}
	}
	if q.Get("nodeId") != "" && !validNodeID(q.Get("nodeId")) {
		writeErr(w, http.StatusBadRequest, "invalid nodeId")
		return
	}
	req, code, err := s.aiRequest(r.Context(), aiReq{Repo: q.Get("repo"), Number: n, Scope: q.Get("scope"), NodeID: q.Get("nodeId"), Provider: q.Get("provider")})
	if err != nil {
		if r.Context().Err() == nil {
			writeErr(w, code, err.Error())
		}
		return
	}
	job, err := s.o.AI.Lookup(r.Context(), req)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// deleteAISummary cancels a running job (kills the CLI process).
func (s *srv) deleteAISummary(w http.ResponseWriter, r *http.Request) {
	if !s.aiAvailable(w) {
		return
	}
	job, ok := s.o.AI.Cancel(r.URL.Query().Get("jobId"))
	if !ok {
		writeErr(w, http.StatusNotFound, "unknown job")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// validNodeID bounds a node id taken from a request (ids are matched against the review afterwards).
func validNodeID(id string) bool { return len(id) <= 512 }
