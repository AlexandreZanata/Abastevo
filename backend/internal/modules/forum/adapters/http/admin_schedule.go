package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/go-chi/chi/v5"
)

// The agenda of publications (B-BR-FOR-20).

func (h AdminHandler) listAgenda(w http.ResponseWriter, r *http.Request) {
	agenda, err := h.Service.ListAgenda(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, agenda)
}

type schedulePostDTO struct {
	ExpectedRevision int       `json:"expected_revision"`
	PublishAt        time.Time `json:"publish_at"`
	Format           string    `json:"format"`
	Reason           string    `json:"reason"`
}

func (h AdminHandler) schedulePost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var dto schedulePostDTO
	m, ok := h.prepare(w, r, "admin.forum.post.schedule", id, &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if dto.ExpectedRevision < 1 {
		writeError(w, r, http.StatusBadRequest, "forum.invalid")
		return
	}
	entry, err := h.Service.SchedulePost(r.Context(), m, application.SchedulePostInput{
		ID: id, ExpectedRevision: dto.ExpectedRevision, PublishAt: dto.PublishAt, Format: dto.Format,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	body, err := json.Marshal(entry)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "forum.unavailable")
		return
	}
	h.Admin.FinishMutation(w, r, adminapp.MutationResult{Status: http.StatusOK, Body: body}, nil, false)
}

func (h AdminHandler) unschedulePost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := h.prepare(w, r, "admin.forum.post.unschedule", id, &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if err := h.Service.UnschedulePost(r.Context(), m, id); err != nil {
		writeServiceError(w, r, err)
		return
	}
	h.Admin.FinishMutation(w, r, adminapp.MutationResult{Status: http.StatusOK, Body: []byte(`{"ok":true}`)}, nil, false)
}

// prepare opens a mutation of one post with its audited reason.
func (h AdminHandler) prepare(w http.ResponseWriter, r *http.Request, action, id string, dto any, reason func() string) (adminapp.Mutation, bool) {
	session, ok := adminhttp.SessionFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "admin.denied")
		return adminapp.Mutation{}, false
	}
	m, ok := h.Admin.PrepareMutation(w, r, session, action, "forum_post", id, dto)
	if !ok {
		return adminapp.Mutation{}, false
	}
	m.Reason = strings.TrimSpace(reason())
	if !admindomain.ValidReason(m.Reason) {
		writeError(w, r, http.StatusBadRequest, "admin.invalid")
		return adminapp.Mutation{}, false
	}
	return m, true
}
