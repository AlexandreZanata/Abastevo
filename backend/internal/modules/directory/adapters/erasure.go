package adapters

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
)

// EraseAccountBatch ends what a deleted account proposed about stations, at
// most limit suggestions and limit corrections (B-BR-COR-07): open ones close,
// notes and evidence references go, and so does every proposal that review did
// not accept. The rows stay for the decisions that reference them, but no
// longer lead to the account. It reports whether nothing is left.
func EraseAccountBatch(ctx context.Context, pool *pgxpool.Pool, accountID string, limit int) (bool, error) {
	id, err := mustUUID(accountID)
	if err != nil {
		return false, err
	}
	q := directory.New(pool)
	suggestions, err := q.EraseAccountSuggestions(ctx, directory.EraseAccountSuggestionsParams{AccountID: id, BatchSize: int32(limit)})
	if err != nil {
		return false, err
	}
	corrections, err := q.EraseAccountCorrections(ctx, directory.EraseAccountCorrectionsParams{AccountID: id, BatchSize: int32(limit)})
	return suggestions < int64(limit) && corrections < int64(limit), err
}
