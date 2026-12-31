package adapters

import (
	"context"
	"errors"
	"fmt"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/jackc/pgx/v5"
)

// LinkedAccount is the app account of the person behind a session, empty when
// there is none. Inside a mutation the link cannot change before the commit,
// because the mutation holds the person's row (B-BR-BO-03).
func (s *Store) LinkedAccount(ctx context.Context, tx pgx.Tx, sessionID string) (string, error) {
	if tx == nil || !domain.ValidUUID(sessionID) {
		return "", domain.ErrUnauthorized
	}
	account, err := qadmin.New(tx).SessionLinkedAccount(ctx, uid(sessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrUnauthorized
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrUnavailable, err)
	}
	return account, nil
}
