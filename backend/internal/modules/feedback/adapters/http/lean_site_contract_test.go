package http

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/go-chi/chi/v5"
)

// leanSiteOnline counts the ordinary writes, leanSiteOffline keeps the delivered command.
type leanSiteOnline struct {
	*testService
	writes int
}

func (s *leanSiteOnline) SubmitComment(ctx context.Context, account, station, product,
	text string) (domain.StoredComment, error) {
	s.writes++
	return s.testService.SubmitComment(ctx, account, station, product, text)
}

func (s *leanSiteOnline) Vote(context.Context, string, string, string) (application.VoteResult, error) {
	s.writes++
	return application.VoteResult{}, nil
}

func (s *leanSiteOnline) ReportComment(context.Context, string, string, string) error {
	s.writes++
	return nil
}

type leanSiteOffline struct{ commands []application.OfflineCommand }

func (s *leanSiteOffline) Deliver(_ context.Context, _, _, _ string,
	c application.OfflineCommand) (application.OfflineResult, error) {
	s.commands = append(s.commands, c)
	return application.OfflineResult{}, nil
}

func TestLeanSiteOfflineFeedback(t *testing.T) {
	type in struct {
		Enabled  bool     `json:"enabled"`
		Kind     string   `json:"kind"`
		Keys     []string `json:"keys"`
		Offline  *string  `json:"offline"`
		Revision *string  `json:"revision"`
	}
	const id = "3ec596c9-819a-47aa-ac43-366c09dcced1"
	routes := map[string][2]string{
		application.OfflineComment: {"", `,"station_id":"` + id + `","product":"GASOLINE_REGULAR","text":"ok"`},
		application.OfflineVote:    {"/" + id + "/votes", `,"choice":"VALID"`},
		application.OfflineReport:  {"/" + id + "/report", `,"reason":"synthetic"`},
	}
	leancontract.Replay(t, "site/offline-feedback", func(c in) string {
		online, offline := &leanSiteOnline{testService: newTestService()}, &leanSiteOffline{}
		h := Handler{Service: online, Sessions: online.sessioned}
		if c.Enabled {
			h.Offline = offline
		}
		r := chi.NewRouter()
		h.RegisterRoutes(r)
		route, ok := routes[c.Kind]
		if !ok {
			t.Fatalf("kind %q", c.Kind)
		}
		body := authed + route[1]
		if c.Offline != nil {
			body += `,"offline":` + *c.Offline
		}
		if c.Revision != nil {
			body += `,"expected_revision":` + *c.Revision
		}
		req := httptest.NewRequest("POST", "/v1/feedback/comments"+route[0], strings.NewReader(body+"}"))
		req.Header.Set("Content-Type", "application/json")
		for _, key := range c.Keys {
			req.Header.Add("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if online.writes+len(offline.commands) > 1 || w.Code >= 400 && online.writes+len(offline.commands) > 0 {
			t.Fatalf("%d ordinary writes and %d deliveries with status %d", online.writes, len(offline.commands), w.Code)
		}
		switch {
		case online.writes == 1:
			return "ordinary"
		case len(offline.commands) == 1:
			sent := offline.commands[0]
			if sent.Key != c.Keys[0] || sent.Kind != c.Kind || sent.Target != id {
				t.Fatalf("another command was delivered: %s to %s", sent.Kind, sent.Target)
			}
			return fmt.Sprintf("delivered %d", sent.Revision)
		case w.Code == 503:
			return "off"
		case w.Code == 400:
			return "refused"
		}
		t.Fatalf("status %d", w.Code)
		return ""
	})
}
