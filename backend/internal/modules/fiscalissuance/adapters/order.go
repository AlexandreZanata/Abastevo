package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
)

// order posts one commercial sale under the same lock, day and receipt.
// Resolve each stock head after the previous sale so repeated SKUs consume
// successive balances. Payment and draft authority must cover this place.
func (s Store) order(ctx context.Context, tx pgx.Tx, p app.Principal, dir site.Directory, j journalist, id string) error {
	place, err := dir.Select(j.in.EstablishmentID)
	if err != nil {
		return err
	}
	if err := dir.Open(place); err != nil {
		return err
	}
	if err := s.orderAuthority(ctx, tx, p, place); err != nil {
		return err
	}
	// A declared occurrence changes the stock and cash reporting day.
	// The draft is a new preparation and keeps the actual recording day.
	prepared := j.period
	if j.in.OccurredOn != "" {
		prepared, err = s.Periods.StateForOccurrenceTx(ctx, tx, p.Scope, j.at.Time, "")
		if err != nil || prepared.Validate() != nil || prepared.Zone != j.period.Zone {
			return app.ErrUnavailable
		}
	}
	o := j.in.Document
	shares, total, err := o.Allocate()
	if err != nil {
		return err
	}
	ids := make([]string, len(o.Items))
	for n, item := range o.Items {
		amount := item.Amount - shares[n].Discount + shares[n].Freight
		sale := j
		sale.in = app.Input{Kind: ledger.Sale, Quantity: &item.Quantity, Amount: &amount, SKU: item.SKU, Unit: item.Unit,
			EstablishmentID: j.in.EstablishmentID, OccurredOn: j.in.OccurredOn}
		write := func(q *db.Queries, line string) error {
			ids[n] = line
			sale.q = q
			return s.post(ctx, tx, p, dir, sale, line)
		}
		if n == 0 {
			err = write(j.q, id)
		} else {
			err = s.child(ctx, tx, p, id, entryAction, "fiscal.entry", []any{"order.line.v1", j.org, id, n + 1, sale.in}, write)
		}
		if err != nil {
			return err
		}
	}
	if err := s.child(ctx, tx, p, id, draftAction, "fiscal.draft", []any{"order.draft.v1", j.org, id, o.Model}, func(q *db.Queries, draft string) error {
		if err := q.FiscalDraft(ctx, db.FiscalDraftParams{OrgID: j.org, OperationID: draft, Member: p.Member, SaleID: id, Model: o.Model,
			RecordedAt: j.at, ReportingDay: prepared.Day, ReportingZone: prepared.Zone}); err != nil {
			return err
		}
		return q.FiscalCreateOrder(ctx, db.FiscalCreateOrderParams{OrgID: j.org, OrderID: id, EstablishmentID: place, DraftID: draft,
			Model: o.Model, ExternalNumber: o.ExternalNumber, DiscountCentavos: o.Discount, FreightCentavos: o.Freight,
			TotalCentavos: total, LineCount: int32(len(ids)), PaymentCount: int32(len(o.Payments))})
	}); err != nil {
		return err
	}
	for n, item := range o.Items {
		if err := j.q.FiscalCreateOrderLine(ctx, db.FiscalCreateOrderLineParams{OrgID: j.org, OrderID: id, SaleID: ids[n], LineNo: int32(n + 1),
			GrossCentavos: item.Amount, DiscountCentavos: shares[n].Discount, FreightCentavos: shares[n].Freight}); err != nil {
			return err
		}
	}
	return s.orderPayments(ctx, tx, p, j, id, o.Payments)
}

func (s Store) orderAuthority(ctx context.Context, tx pgx.Tx, p app.Principal, place string) error {
	if err := s.panelCash(ctx, tx, p, place); err != nil {
		return err
	}
	return s.mayPrepare(ctx, tx, p, place)
}
