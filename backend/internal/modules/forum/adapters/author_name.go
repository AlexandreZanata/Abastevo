package adapters

import (
	"context"

	"github.com/jackc/pgx/v5"

	forumsql "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/forum"
)

// ResignTopics replaces a removed public name on the author's topics with the
// alias, or with no signature when alias is empty, inside the caller's
// transaction (B-BR-BO-40).
func ResignTopics(ctx context.Context, tx pgx.Tx, accountID, removedName, alias string) error {
	id, err := mustUUID(accountID)
	if err != nil {
		return err
	}
	return forumsql.New(tx).ResignTopics(ctx, forumsql.ResignTopicsParams{
		AuthorAccountID: id, RemovedName: removedName, Alias: alias,
	})
}
