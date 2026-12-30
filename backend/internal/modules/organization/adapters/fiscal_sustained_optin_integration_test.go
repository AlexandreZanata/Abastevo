//go:build integration && fiscalload

package adapters_test

import (
	"net"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Never use a configured live host, forwarding service, Unix socket,
// fallback host or query override, even when called outside the script.
func TestFiscalSustained(t *testing.T) {
	raw := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" && u.Scheme != "postgresql" || !net.ParseIP(u.Hostname()).IsLoopback() {
		t.Fatal("disposable loopback database required")
	}
	for key := range u.Query() {
		if key != "sslmode" {
			t.Fatal("database options must not redirect the test")
		}
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || !net.ParseIP(cfg.ConnConfig.Host).IsLoopback() {
		t.Fatal("local database configuration required")
	}
	for _, alt := range cfg.ConnConfig.Fallbacks {
		if !net.ParseIP(alt.Host).IsLoopback() {
			t.Fatal("remote fallback refused")
		}
	}
	runFiscalBilling(t, "sustained")
}
