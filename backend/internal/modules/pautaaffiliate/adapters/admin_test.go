package adapters

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

type refusingTx struct{ pgx.Tx }

func (refusingTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, &pgconn.PgError{Code: "42501"}
}

// The class of the database error goes to the log, so the read keeps it.
func TestSummaryKeepsTheDatabaseError(t *testing.T) {
	_, err := Store{Enabled: true}.Summary(t.Context(), refusingTx{}, "", true)
	var database *pgconn.PgError
	if !errors.Is(err, auth.ErrUnavailable) || !errors.As(err, &database) || database.Code != "42501" {
		t.Fatalf("summary: %v", err)
	}
}
