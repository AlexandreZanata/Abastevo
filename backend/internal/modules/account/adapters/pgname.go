package adapters

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/account"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

// ResetPublicName removes the public name inside the caller's transaction and
// gives the removed name and the alias that shows instead (B-BR-BO-40). The
// row lock orders it with the owner's own change and with account deletion.
func ResetPublicName(ctx context.Context, tx pgx.Tx, accountID string) (removed, alias string, err error) {
	id, err := mustUUID(accountID)
	if err != nil {
		return "", "", domain.ErrAccountNotFound
	}
	q := account.New(tx)
	row, err := q.LockNamedAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", domain.ErrAccountNotFound
	}
	if err != nil {
		return "", "", err
	}
	if row.Status == domain.StatusDeleted || row.DisplayName.String == "" {
		return "", "", domain.ErrNoPublicName
	}
	if err := q.UpdateDisplayName(ctx, account.UpdateDisplayNameParams{ID: id, DisplayName: pgtype.Text{}}); err != nil {
		return "", "", err
	}
	return row.DisplayName.String, row.Alias, nil
}
