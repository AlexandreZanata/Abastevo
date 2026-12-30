package adapters

import (
	"context"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CashMovements reconciles actual recording-month flows independently of
// the origin-month balances in CashRead. A follow-up may be in any month.
func (s Store) CashMovements(ctx context.Context, p app.Principal, filter app.MovementFilter, pos app.CashPosition) (app.CashMovements, error) {
	start, ok := filter.Start()
	if !ok {
		return app.CashMovements{}, app.ErrInvalid
	}
	out := app.CashMovements{Month: filter.Month, Items: []app.CashMovement{}}
	org := p.Scope.OrgID().String()
	err := s.journal(ctx, p, app.CashPolicy(false), func(tx pgx.Tx, dir site.Directory) error {
		q := db.New(tx)
		of, err := choose(dir, filter.EstablishmentID)
		if err != nil {
			return err
		}
		snapshot, err := cashSnapshot(ctx, q, org, pos)
		if err != nil {
			return err
		}
		first := pos.AsOf.IsZero()
		if first {
			snapshot.BeforeDay = start.AddDate(0, 1, 0).Format(time.DateOnly)
		}
		rows, err := q.FiscalCashMovements(ctx, db.FiscalCashMovementsParams{
			OrgID: org, Every: of.every, EstablishmentID: of.key, AsOf: cashAt(snapshot.AsOf), MonthStart: pgtype.Date{Time: start, Valid: true},
			Method: filter.Method, Direction: filter.Direction, PendingOnly: filter.Status == "PENDING",
			BeforeDay: snapshot.BeforeDay, BeforeAt: cashAt(snapshot.Before), BeforeID: snapshot.ID, Continuation: !first,
		})
		if err != nil {
			return err
		}
		if first {
			snapshot.Totals = app.CashTotals{Inflow: "0", Outflow: "0", Net: "0"}
			if len(rows) > 0 {
				r := rows[0]
				snapshot.Totals = app.CashTotals{Inflow: r.Inflow, Outflow: r.Outflow, Net: r.Net, Unmatched: r.Unmatched}
			}
		}
		totals := snapshot.Totals
		out.Inflow, out.Outflow, out.Net, out.Unmatched = totals.Inflow, totals.Outflow, totals.Net, totals.Unmatched
		for _, r := range rows[:min(len(rows), cashPageSize)] {
			out.Items = append(out.Items, app.CashMovement{
				EntryID: r.EntryID, EntryKind: r.EntryKind, SKU: r.Sku, OriginDay: r.OriginDay, ReportingDay: r.MovementDay,
				Event: app.CashEvent{Components: componentView(r.PrincipalCentavos, r.InterestCentavos, r.DiscountCentavos, r.FeeCentavos, r.WriteOffReason), Transaction: partOf(r.StatementCentavos, r.AmountCentavos), ID: r.OperationID, Kind: r.Kind, OriginalID: r.OriginalID, Amount: r.AmountCentavos,
					Direction: r.Direction, Method: r.Method, At: r.RecordedAt.Time.UTC(), Matched: r.Matched, Reversed: r.Reversed, OccurredOn: r.OccurredOn},
			})
		}
		if len(rows) > cashPageSize {
			r := rows[cashPageSize-1]
			snapshot.BeforeDay, snapshot.Before, snapshot.ID = r.MovementDay, r.RecordedAt.Time.UTC(), r.OperationID
			out.More, out.Next = true, snapshot
		}
		return nil
	})
	if err != nil {
		return app.CashMovements{}, err
	}
	return out, nil
}
