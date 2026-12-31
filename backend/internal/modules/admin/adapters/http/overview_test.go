package http

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpserver"
	"github.com/jackc/pgx/v5/pgconn"
)

// counted fails like a query when no time is left for it.
func counted(n int) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) { return n, ctx.Err() }
}

func failing(context.Context) (int, error) {
	return 0, &pgconn.PgError{Code: "42501", Message: "private person"}
}

// blocked ends only with its context, like a query that waits for a lock.
func blocked(ctx context.Context) (int, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

func TestOverview_BUCBO07_OneFailingCountHidesNoOther(t *testing.T) {
	areas := func(work ...PendingWork) []PendingWork { return work }
	first := PendingWork{Area: "moderation", Need: domain.ModerationRead, Count: counted(3)}
	third := PendingWork{Area: "pilots", Need: domain.CompaniesRead, Count: counted(2)}
	broken := PendingWork{Area: "helpdesk", Need: domain.HelpdeskRead, Count: failing}
	slow := PendingWork{Area: "helpdesk", Need: domain.HelpdeskRead, Count: blocked}
	late := PendingWork{Area: "coin-reviews", Need: domain.CoinsReview, Count: counted(4), Due: failing}
	dated := PendingWork{Area: "coin-reviews", Need: domain.CoinsReview, Count: counted(4), Due: counted(0)}
	for name, tc := range map[string]struct {
		pending []PendingWork
		status  int
		body    string
		cause   string
	}{
		"one refused": {areas(first, broken, third), 200,
			`{"items":[{"area":"moderation","count":3},{"area":"helpdesk","count":0,"unavailable":true},{"area":"pilots","count":2}]}`, "42501"},
		"one never ends": {areas(slow, third), 200,
			`{"items":[{"area":"helpdesk","count":0,"unavailable":true},{"area":"pilots","count":2}]}`, "timeout"},
		"only the deadline": {areas(late, third), 200,
			`{"items":[{"area":"coin-reviews","count":4},{"area":"pilots","count":2}]}`, "42501"},
		"all good":    {areas(first, dated), 200, `{"items":[{"area":"moderation","count":3},{"area":"coin-reviews","count":4,"due":0}]}`, ""},
		"none worked": {areas(broken, broken), 503, `"code":"admin.unavailable"`, "42501"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			handler, failures := watched(successStore())
			handler.Pending = tc.pending
			w := serve(t, handler, sessionRequest(http.MethodGet, "/v1/admin/overview", ""))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.body) {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if tc.cause == "" {
				if len(*failures) != 0 {
					t.Fatalf("failures=%+v", *failures)
				}
			} else if want := (Failure{"GET", "/v1/admin/overview", tc.cause}); len(*failures) != 1 || (*failures)[0] != want {
				t.Fatalf("failures=%+v, want %+v", *failures, want)
			}
		})
	}
}

// Slow areas share one budget, so the answer leaves before the server ends the
// request. An area without time left is marked and not waited for.
func TestOverview_BUCBO07_SlowAreasEndBeforeTheRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const slow = 20
		handler, _ := watched(successStore())
		handler.Pending = []PendingWork{{Area: "moderation", Need: domain.ModerationRead, Count: counted(3)}}
		for range slow {
			handler.Pending = append(handler.Pending, PendingWork{Area: "helpdesk", Need: domain.HelpdeskRead, Count: blocked})
		}
		start := time.Now()
		w := serve(t, handler, sessionRequest(http.MethodGet, "/v1/admin/overview", ""))
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), `{"items":[{"area":"moderation","count":3},`) || strings.Count(w.Body.String(), `"unavailable":true`) != slow {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
		if took := time.Since(start); took >= httpserver.DefaultRequestTimeout {
			t.Fatalf("the answer took %s", took)
		}
	})
}

// Areas that the person may not handle are neither counted nor missed.
func TestOverview_BUCBO07_NobodyAllowedIsAnEmptyList(t *testing.T) {
	store := successStore()
	store.session.MemberID, store.session.MemberName = testMutation, "Dora"
	store.session.Permissions = []domain.Permission{domain.AuditRead}
	handler, failures := watched(store)
	handler.Pending = []PendingWork{{Area: "helpdesk", Need: domain.HelpdeskRead, Count: failing}}
	w := serve(t, handler, sessionRequest(http.MethodGet, "/v1/admin/overview", ""))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"items":[]}` || len(*failures) != 0 {
		t.Fatalf("status=%d body=%s failures=%+v", w.Code, w.Body, *failures)
	}
}
