package enterprisesuite

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
)

// B-BR-EMP-661: the detector exists only with the enterprise switch and a
// pool, and tells exactly the roles that decide findings for the company.
func TestFindingHandlersComposition(t *testing.T) {
	if handlers, err := FindingHandlers(Options{}); err != nil || handlers != nil {
		t.Fatal("disabled composition", handlers, err)
	}
	if _, err := FindingHandlers(Options{Enabled: true}); err == nil {
		t.Fatal("composition without a pool")
	}
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic@127.0.0.1:1/synthetic")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	handlers, err := FindingHandlers(Options{Enabled: true, Pool: pool})
	if err != nil || len(handlers) != 1 || handlers[0].Kind() != intelpg.FindingDetectionKind || handlers[0].Version() != 1 {
		t.Fatal("finding handlers", err)
	}
	roles := handlers[0].(intelpg.FindingDetector).Roles
	if !slices.Contains(roles, "OWNER") || !slices.Contains(roles, "ADMIN") || slices.Contains(roles, "DRIVER") || slices.Contains(roles, "AUDITOR") {
		t.Fatalf("notified roles %v", roles)
	}
}
