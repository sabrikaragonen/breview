package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sabrikaragonen/breview/internal/model"
	"github.com/sabrikaragonen/breview/internal/session"
	"github.com/sabrikaragonen/breview/internal/update"
)

type fakeUpdater struct {
	starts atomic.Int32
	err    error
	info   *model.UpdateInfo
	status update.Status
}

func (f *fakeUpdater) Info() *model.UpdateInfo { return f.info }
func (f *fakeUpdater) Status() update.Status {
	if f.status.State == "" {
		return update.Status{State: "idle"}
	}
	return f.status
}

func (f *fakeUpdater) Start(restart func(string)) error {
	f.starts.Add(1)
	if f.err == nil {
		f.status = update.Status{State: "downloading"}
		if restart != nil {
			restart("/new/breview")
		}
	}
	return f.err
}

func updateHandler(u Updater, restart func(string)) http.Handler {
	return New(Options{
		Config:   Config{DefaultRepo: "o/r", Version: "0.2.0"},
		Sessions: session.NewManager(context.Background(), nil, nil),
		Port:     7878, Update: u, Restart: restart,
		Viewer: func(context.Context) (string, error) { return "me", nil },
	})
}

func TestUpdateGuardRejections(t *testing.T) {
	u := &fakeUpdater{}
	h := updateHandler(u, nil)
	for name, r := range map[string]req{
		"missing custom header": {path: "/api/update", body: "{}", noHeader: true},
		"form content type":     {path: "/api/update", body: "{}", ctype: "application/x-www-form-urlencoded"},
		"text/plain":            {path: "/api/update", body: "{}", ctype: "text/plain"},
		"foreign origin":        {path: "/api/update", body: "{}", origin: "https://evil.example"},
		"null origin":           {path: "/api/update", body: "{}", origin: "null"},
		"rebinding host":        {path: "/api/update", body: "{}", host: "evil.example:7878"},
		"wrong port":            {path: "/api/update", body: "{}", host: "127.0.0.1:9999"},
		"preflight foreign":     {method: "OPTIONS", path: "/api/update", origin: "https://evil.example"},
	} {
		rec := do(h, r)
		if rec.Code < 400 && rec.Code != http.StatusNoContent {
			t.Errorf("%s: status %d", name, rec.Code)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") == "https://evil.example" {
			t.Errorf("%s: foreign origin allowed by CORS", name)
		}
	}
	if u.starts.Load() != 0 {
		t.Errorf("%d updates started by rejected requests", u.starts.Load())
	}
	// GET is not an update trigger
	if rec := do(h, req{method: "GET", path: "/api/update"}); rec.Code == 202 || u.starts.Load() != 0 {
		t.Errorf("GET /api/update: %d", rec.Code)
	}
}

func TestUpdatePost(t *testing.T) {
	u := &fakeUpdater{}
	var restarted atomic.Value
	h := updateHandler(u, func(exe string) { restarted.Store(exe) })

	for _, bad := range []string{``, `nope`, `{"x":1}`, `{} {}`} {
		if rec := post(h, "/api/update", bad); rec.Code != 400 {
			t.Errorf("body %q: %d", bad, rec.Code)
		}
	}
	rec := post(h, "/api/update", `{}`)
	if rec.Code != 202 || !strings.Contains(rec.Body.String(), `"state":"downloading"`) || u.starts.Load() != 1 || restarted.Load() != "/new/breview" {
		t.Errorf("%d %s starts=%d restart=%v", rec.Code, rec.Body, u.starts.Load(), restarted.Load())
	}
	rec = do(h, req{method: "GET", path: "/api/update/status"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"downloading"`) {
		t.Errorf("status: %d %s", rec.Code, rec.Body)
	}

	u.err = update.ErrBusy
	if rec := post(h, "/api/update", `{}`); rec.Code != 409 {
		t.Errorf("busy: %d", rec.Code)
	}
	u.err = update.ErrDevBuild
	if rec := post(h, "/api/update", `{}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "development build") {
		t.Errorf("dev: %d %s", rec.Code, rec.Body)
	}
}

func TestUpdateUnavailable(t *testing.T) {
	h := updateHandler(nil, nil)
	if rec := post(h, "/api/update", `{}`); rec.Code != 400 {
		t.Errorf("%d", rec.Code)
	}
	if rec := do(h, req{method: "GET", path: "/api/update/status"}); rec.Code != 200 || !strings.Contains(rec.Body.String(), "idle") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	rec := do(h, req{method: "GET", path: "/api/config"})
	if strings.Contains(rec.Body.String(), `"update"`) {
		t.Errorf("no update key without an updater: %s", rec.Body)
	}
}

func TestConfigUpdateField(t *testing.T) {
	at := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	u := &fakeUpdater{info: &model.UpdateInfo{Current: "0.2.0", Latest: "0.3.0", Available: true, PublishedAt: "2026-06-01T00:00:00Z", NotesURL: "https://x/r", CheckedAt: at}}
	rec := do(updateHandler(u, nil), req{method: "GET", path: "/api/config"})
	var got struct {
		Version string
		Update  map[string]any
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"current": "0.2.0", "latest": "0.3.0", "available": true, "publishedAt": "2026-06-01T00:00:00Z", "notesUrl": "https://x/r", "checkedAt": "2026-06-10T12:00:00Z"}
	for k, v := range want {
		if got.Update[k] != v {
			t.Errorf("update.%s = %v, want %v", k, got.Update[k], v)
		}
	}
	if got.Version != "0.2.0" {
		t.Errorf("version %q", got.Version)
	}
	u.info = nil // dev build or checks disabled
	if rec := do(updateHandler(u, nil), req{method: "GET", path: "/api/config"}); strings.Contains(rec.Body.String(), `"update"`) {
		t.Errorf("update must be omitted when unknown: %s", rec.Body)
	}
}
