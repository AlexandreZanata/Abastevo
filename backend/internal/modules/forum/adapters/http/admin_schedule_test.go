package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
)

const scheduledPost = "22222222-2222-4222-8222-222222222222"

func scheduleHarness() *testHarness {
	h := setupTestHarness(true)
	h.store.sources["source"] = &domain.Source{ID: "source", RightsStatus: domain.RightsApproved, PublicationEnabled: true}
	h.store.posts[scheduledPost] = &domain.Post{
		ID: scheduledPost, Kind: domain.KindEditorial, Category: domain.CategoryFuels, Title: "Preço", BodyText: "texto reservado",
		SourceID: "source", PublicationState: domain.StateDraft, Visibility: domain.VisibilityVisible, Revision: 2,
	}
	return h
}

func (h *testHarness) call(method, path string, body any) *httptest.ResponseRecorder {
	h.runner.idempotent = map[string]adminapp.MutationResult{}
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, h.newAuthedRequest(method, path, body))
	return w
}

func TestForumAdminScheduleAndCancel(t *testing.T) {
	h := scheduleHarness()
	path := "/v1/admin/forum/posts/" + scheduledPost
	at := h.fixedTime.Add(48 * time.Hour)
	// The panel sends the instant with the offset of Brasília.
	body := map[string]any{"expected_revision": 2, "publish_at": at.In(time.FixedZone("BRT", -3*3600)).Format(time.RFC3339), "format": "NEWS", "reason": "agenda do fórum"}
	w := h.call(http.MethodPost, path+"/schedule", body)
	var entry application.AgendaEntry
	if err := json.Unmarshal(w.Body.Bytes(), &entry); w.Code != http.StatusOK || err != nil || !entry.PublishAt.Equal(at) || entry.State != domain.ScheduleWaiting {
		t.Fatalf("schedule: %d %s", w.Code, w.Body)
	}
	if h.store.scheduled == nil || !h.store.scheduled.PublishAt.Equal(at) || h.store.posts[scheduledPost].PublicationState != domain.StateDraft {
		t.Fatalf("stored %+v", h.store.scheduled)
	}
	if w = h.call(http.MethodPost, path+"/unschedule", map[string]any{"reason": "mudança de planos"}); w.Code != http.StatusOK || h.store.scheduled != nil {
		t.Fatalf("cancel: %d %s", w.Code, w.Body)
	}
	if w = h.call(http.MethodPost, path+"/unschedule", map[string]any{"reason": "mudança de planos"}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "forum.not-scheduled") {
		t.Fatalf("cancel twice: %d %s", w.Code, w.Body)
	}
}

func TestForumAdminScheduleRefusals(t *testing.T) {
	good := func(h *testHarness) map[string]any {
		return map[string]any{"expected_revision": 2, "publish_at": h.fixedTime.Add(time.Hour).Format(time.RFC3339), "format": "ARTICLE", "reason": "agenda do fórum"}
	}
	for name, tc := range map[string]struct {
		field  string
		value  any
		status int
		code   string
	}{
		"short reason":     {"reason", "curto", http.StatusBadRequest, "admin.invalid"},
		"no revision":      {"expected_revision", 0, http.StatusBadRequest, "forum.invalid"},
		"another revision": {"expected_revision", 1, http.StatusConflict, "forum.revision-conflict"},
		"past date":        {"publish_at", "2020-01-01T10:00:00Z", http.StatusBadRequest, "forum.schedule-invalid"},
		"unknown format":   {"format", "VIDEO", http.StatusBadRequest, "forum.schedule-invalid"},
		"date without day": {"publish_at", "10:00", http.StatusBadRequest, ""},
		"extra field":      {"state", "PUBLISHED", http.StatusBadRequest, ""},
	} {
		h := scheduleHarness()
		body := good(h)
		body[tc.field] = tc.value
		w := h.call(http.MethodPost, "/v1/admin/forum/posts/"+scheduledPost+"/schedule", body)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || h.store.scheduled != nil {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	h := scheduleHarness()
	h.store.agenda = make([]application.AgendaEntry, domain.MaxWaitingSchedules)
	if w := h.call(http.MethodPost, "/v1/admin/forum/posts/"+scheduledPost+"/schedule", good(h)); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "forum.agenda-full") {
		t.Errorf("full agenda: %d %s", w.Code, w.Body)
	}
	request := h.newAuthedRequest(http.MethodPost, "/v1/admin/forum/posts/"+scheduledPost+"/schedule", good(h))
	request.Header.Del("X-Admin-CSRF")
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, request)
	if w.Code == http.StatusOK || h.store.scheduled != nil {
		t.Errorf("a request without its CSRF proof passed: %d", w.Code)
	}
}

func TestForumAdminAgendaHoldsNoText(t *testing.T) {
	h := scheduleHarness()
	h.store.agenda = []application.AgendaEntry{{PostID: scheduledPost, Title: "Preço", State: domain.ScheduleFailed, FailureCode: "revision-mismatch"}}
	w := h.call(http.MethodGet, "/v1/admin/forum/schedules", nil)
	var agenda application.Agenda
	if err := json.Unmarshal(w.Body.Bytes(), &agenda); w.Code != http.StatusOK || err != nil || len(agenda.Waiting) != 1 || agenda.Published == nil || agenda.Limit != domain.MaxWaitingSchedules {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "reservado") {
		t.Fatal("the agenda carries the text of a draft")
	}
}
