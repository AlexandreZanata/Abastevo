package adapters

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	qcoins "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/coins"
)

// ShowsGuardian reports whether a joined account made its guardian title
// public. The driver profiles ask before they name anyone (B-BR-COIN-24).
func (s *Store) ShowsGuardian(ctx context.Context, accountID string) (bool, error) {
	var id pgtype.UUID
	if err := id.Scan(accountID); err != nil {
		return false, err
	}
	return qcoins.New(s.Pool).ShowsGuardian(ctx, id)
}
