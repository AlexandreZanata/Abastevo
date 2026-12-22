package application

import (
	"context"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/jackc/pgx/v5"
)

// Records whose decision is told to their author. The costs use the names of
// their approval.
const TripRecord = "TRIP"

// Decision is one decision that a reviewer took about the record of another
// member. Sequence is its place in the history of the record.
type Decision struct {
	Record, ID, Author, Operation string
	Sequence                      int64
	Kind                          review.Kind
}

// Tells says whether the author has something to do or to know that no other
// notice brings: a returned or a rejected record (B-BR-EMP-845).
func (d Decision) Tells() bool { return d.Kind == review.Return || d.Kind == review.Reject }

// DecisionNotices tells the author inside the transaction of the decision.
type DecisionNotices interface {
	DecidedTx(context.Context, pgx.Tx, kernel.OrgScope, Decision) error
}

// TellDecisionTx is a no-op without notices and for a decision that tells
// nothing.
func TellDecisionTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, notices DecisionNotices, d Decision) error {
	if notices == nil || !d.Tells() {
		return nil
	}
	return notices.DecidedTx(ctx, tx, scope, d)
}
