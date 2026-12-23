package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	officialhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/http"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

// comparisonOwner proves the account session and the signature of the request.
func comparisonOwner(
	sessions func(context.Context, string, string) (string, error),
	signed func(*http.Request, string) (string, string, error),
) func(*http.Request, string, string) (string, error) {
	return func(r *http.Request, family, access string) (string, error) {
		owner, err := sessions(r.Context(), family, access)
		if err == nil {
			_, _, err = signed(r, owner)
		}
		return owner, comparisonError(err)
	}
}

// comparisonAllowed reads the capability in a transaction of its own: the
// comparison writes nothing.
func comparisonAllowed(
	pool *pgxpool.Pool, require func(context.Context, pgx.Tx, string, string) error,
) func(context.Context, string) error {
	return func(ctx context.Context, owner string) error {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		return comparisonError(require(ctx, tx, owner, "professional.report"))
	}
}

func comparisonError(err error) error {
	switch {
	case errors.Is(err, subscriptiondomain.ErrUnauthorized):
		return officialhttp.ErrComparisonAuth
	case errors.Is(err, subscriptiondomain.ErrDenied):
		return officialhttp.ErrComparisonDenied
	}
	return err
}
