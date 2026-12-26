package adapters

import (
	"context"
	"unicode/utf8"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/review"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReturnStore struct {
	Pool      *pgxpool.Pool
	Authority app.ReturnAuthority
}

// OwnReturns returns at most one extra row to distinguish a full last page
// from a page with a continuation. Access is checked again after the read.
func (s ReturnStore) OwnReturns(ctx context.Context, scope kernel.OrgScope, actor app.PeriodActor, decision access.Decision, f app.ReturnFilter) ([]app.OwnReturn, error) {
	if s.Pool == nil || missing(s.Authority) || !f.Valid() {
		return nil, app.ErrUnavailable
	}
	member, policy := decision.Subject().MembershipID(), app.ReturnPolicy(f.Record)
	if actor.Validate() != nil || decision.Subject().Channel() != "web" || decision.Policy() != policy || decision.Check(ctx, scope, actor.AccountID, policy.Permission, member) != nil {
		return nil, app.ErrUnauthenticated
	}
	var result []app.OwnReturn
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckReturnsTx(ctx, tx, scope, actor, member, f.Record); err != nil {
			return err
		}
		rows, err := q.New(tx).OwnReturns(ctx, q.OwnReturnsParams{
			AccountID: actor.AccountID, Member: member, OrgID: scope.OrgID().String(),
			RecordKind: f.Record, TargetType: decisionRecords[f.Record], NoticeID: f.NoticeID, AfterID: f.AfterID, RowLimit: int32(f.Limit + 1),
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if !validID(row.RecordID) || !row.RecordedAt.Valid || row.RecordedAt.Time.IsZero() || row.Reason == "" || utf8.RuneCountInString(row.Reason) > 280 {
				return app.ErrUnavailable
			}
			result = append(result, app.OwnReturn{RecordID: row.RecordID, Reason: row.Reason, ReturnedAt: row.RecordedAt.Time})
		}
		return s.Authority.CheckReturnsTx(ctx, tx, scope, actor, member, f.Record)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
