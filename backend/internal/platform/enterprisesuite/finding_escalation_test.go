package enterprisesuite

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
)

// B-BR-EMP-851, 852: the escalation exists only with the enterprise switch and
// a pool, and tells the owner and the administrators.
func TestFindingEscalationHandlersComposition(t *testing.T) {
	if handlers, err := FindingEscalationHandlers(Options{}); err != nil || handlers != nil {
		t.Fatal("disabled composition", handlers, err)
	}
	if _, err := FindingEscalationHandlers(Options{Enabled: true}); err == nil {
		t.Fatal("composition without a pool")
	}
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic@127.0.0.1:1/synthetic")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	handlers, err := FindingEscalationHandlers(Options{Enabled: true, Pool: pool})
	if err != nil || len(handlers) != 1 || handlers[0].Kind() != intelpg.FindingEscalationKind || handlers[0].Version() != 1 {
		t.Fatal("escalation handlers", err)
	}
	if roles := handlers[0].(intelpg.FindingEscalator).Roles; !slices.Equal(roles, []string{"OWNER", "ADMIN"}) {
		t.Fatalf("told roles %v", roles)
	}
}
