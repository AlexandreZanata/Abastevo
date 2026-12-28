//go:build integration

package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	web "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	read "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/read"
)

func checkWritableReadiness(t *testing.T, primary *pgxpool.Pool) {
	t.Helper()
	cfg := primary.Config()
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	readOnly, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("open read-only pool")
	}
	defer readOnly.Close()
	if readOnly.Ping(t.Context()) != nil {
		t.Fatal("read-only database needs to be reachable")
	}
	const origin = "https://chat.invalid"
	portal := samplePortal()
	probe := func(pool *pgxpool.Pool) int {
		handler := web.New(web.Config{
			Origin: origin, Clients: []domain.Client{{ID: "test", Name: "Test", Redirect: "https://client.invalid/cb"}},
			Accounts: newAccounts(pool), Price: prices(read.NewReader(pool)), Portal: portal,
			Ready: readiness(portal, pool), Audit: slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, origin+"/readyz", nil))
		if w.Body.Len() != 0 {
			t.Fatal("private readiness returned a body")
		}
		return w.Code
	}
	if status := probe(primary); status != 204 {
		t.Fatalf("writable database returned %d", status)
	}
	if status := probe(readOnly); status != 503 {
		t.Fatalf("read-only database returned %d, want 503", status)
	}
}
