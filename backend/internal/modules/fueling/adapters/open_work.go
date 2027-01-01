package adapters

import (
	"context"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fueling"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

// MembershipOpenWork lists the fuelings a member has to correct (BR-IDN-028). It only reads, inside
// the transaction of the exit.
type MembershipOpenWork struct{}

func (MembershipOpenWork) OpenWorkKeysTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, membership string) ([]string, error) {
	return q.New(tx).ReturnedFuelingKeys(ctx, q.ReturnedFuelingKeysParams{OrgID: scope.OrgID().String(), MembershipID: membership})
}
