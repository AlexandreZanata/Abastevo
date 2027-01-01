package enterprisesuite

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
)

// B-BR-EMP-684: the notice of a reached end exists only with the enterprise
// switch and a pool, and goes to who may change how an asset is held.
func TestTenureEndHandlersComposition(t *testing.T) {
	if handlers, err := TenureEndHandlers(Options{}); err != nil || handlers != nil {
		t.Fatal("disabled composition", handlers, err)
	}
	if _, err := TenureEndHandlers(Options{Enabled: true}); err == nil {
		t.Fatal("composition without a pool")
	}
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic@127.0.0.1:1/synthetic")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	handlers, err := TenureEndHandlers(Options{Enabled: true, Pool: pool})
	if err != nil || len(handlers) != 1 || handlers[0].Kind() != intelpg.TenureEndKind || handlers[0].Version() != 1 {
		t.Fatal("tenure end handlers", err)
	}
	if roles := handlers[0].(intelpg.TenureEndTeller).Roles; !slices.Equal(roles, []string{"ADMIN", "FLEET_MANAGER", "OWNER"}) {
		t.Fatalf("told roles %v", roles)
	}
}
