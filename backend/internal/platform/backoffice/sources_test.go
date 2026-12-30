package backoffice

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// A database that is away leaves its cause for the log and not in the answer.
func TestTheListOfSourcesLeavesTheCauseOfA503(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic:synthetic@127.0.0.1:1/synthetic?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := httpapi.WithFailureNote(t.Context())
	w := httptest.NewRecorder()
	Suite{Pool: pool}.listSources(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/admin/sources", nil))
	if w.Code != http.StatusServiceUnavailable || httpapi.NotedFailure(ctx) == "" {
		t.Fatalf("answer %d with the cause %q", w.Code, httpapi.NotedFailure(ctx))
	}
	if strings.Contains(w.Body.String(), "127.0.0.1") || strings.Contains(w.Body.String(), "synthetic") {
		t.Errorf("the answer tells the cause: %s", w.Body)
	}
}
