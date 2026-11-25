package server

import (
	"errors"
	"net/http"

	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/update"
)

// Updater is the self-update state of the running server (internal/update.Service).
type Updater interface {
	// Info is the cached release check; nil when unknown or disabled.
	Info() *model.UpdateInfo
	Status() update.Status
	// Start applies the latest release in the background and calls restart
	// with the new executable when it is installed.
	Start(restart func(exe string)) error
}

// POST /api/update replaces the local binary and restarts the server. It never
// touches GitHub state: it only downloads a release asset.
func (s *srv) postUpdate(w http.ResponseWriter, r *http.Request) {
	if s.o.Update == nil {
		writeErr(w, http.StatusBadRequest, "self-update is not available")
		return
	}
	var body struct{}
	if !decodeBody(w, r, &body) {
		return
	}
	switch err := s.o.Update.Start(s.o.Restart); {
	case errors.Is(err, update.ErrBusy):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, update.ErrDevBuild):
		writeErr(w, http.StatusBadRequest, err.Error())
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, s.o.Update.Status())
	}
}

func (s *srv) updateStatus(w http.ResponseWriter, _ *http.Request) {
	if s.o.Update == nil {
		writeJSON(w, http.StatusOK, update.Status{State: "idle"})
		return
	}
	writeJSON(w, http.StatusOK, s.o.Update.Status())
}
