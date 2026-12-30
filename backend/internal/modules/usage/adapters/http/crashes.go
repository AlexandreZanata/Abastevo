package http

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type CrashHandler struct {
	Enabled bool
	Store   interface {
		RecordCrash(context.Context, domain.Crash) error
		CrashGroups(context.Context) ([]domain.CrashGroup, error)
	}
	Spend func(*http.Request) (time.Duration, error)
}

func (h CrashHandler) Submit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.Enabled {
		w.WriteHeader(404)
		return
	}
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" || r.URL.RawQuery != "" {
		w.WriteHeader(400)
		return
	}
	raw, err := httpapi.ReadBody(r, 8192)
	if errors.Is(err, httpapi.ErrBodyTooLarge) {
		w.WriteHeader(413)
		return
	}
	var c domain.Crash
	if err != nil || httpapi.DecodeJSON(raw, &c) != nil || !c.Valid() {
		w.WriteHeader(400)
		return
	}
	retry, err := h.Spend(r)
	switch {
	case err != nil:
		w.WriteHeader(503)
	case retry > 0:
		w.WriteHeader(429)
	case h.Store.RecordCrash(r.Context(), c) != nil:
		w.WriteHeader(503)
	default:
		w.WriteHeader(204)
	}
}

// Groups is mounted exclusively in the permission-checked admin group.
func (h CrashHandler) Groups(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.Enabled {
		w.WriteHeader(404)
		return
	}
	groups, err := h.Store.CrashGroups(r.Context())
	if err != nil {
		httpapi.NoteFailure(r.Context(), err)
		w.WriteHeader(503)
		return
	}
	body, err := json.Marshal(struct {
		Groups []domain.CrashGroup `json:"groups"`
	}{groups})
	if err != nil {
		httpapi.NoteFailure(r.Context(), err)
		w.WriteHeader(503)
		return
	}
	httpapi.WriteJSON(w, r, 200, "no-store", body)
}
