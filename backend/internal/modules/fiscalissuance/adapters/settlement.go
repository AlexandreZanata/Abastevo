package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
)

func componentView(principal, interest, discount, fee int64, reason string) *cash.Components {
	if principal == 0 {
		return nil
	}
	return &cash.Components{Principal: principal, Interest: interest, Discount: discount, Fee: fee, Reason: reason}
}

// recordSettlement preserves the exact ordered review on one parent receipt.
// A cash event for each payment carries its own receipt and bank allocation.
// A noncash write-off needs only the single parent receipt.
func (s Store) recordSettlement(ctx context.Context, p app.Principal, id string, revision int64, in app.CashInput) (bool, error) {
	if s.admitted != nil {
		return false, app.ErrMissing
	}
	org := p.Scope.OrgID().String()
	var ref statementReference
	entries := []string{in.EntryID}
	lines := in.Allocations
	if in.Kind == "ALLOCATE" {
		if revision != lines[0].Revision {
			return false, app.ErrInvalid
		}
		var err error
		ref, err = s.statementDigests(org, in.Reference)
		if err != nil {
			return false, err
		}
		entries = make([]string, len(lines))
		for i, l := range lines {
			entries[i] = l.EntryID
		}
	} else {
		lines = []app.Allocation{{EntryID: in.EntryID, Revision: revision, Components: cash.Components{Principal: *in.Amount, Reason: in.WriteOffReason}}}
	}
	binding := []any{"settlement.v1", in.Kind, in.EstablishmentID, in.OccurredOn, in.Direction, in.Method, *in.Amount, ref.current, lines}
	return s.changeWithEntries(ctx, p, id, cashAction, binding, entries, func(q *db.Queries, tx pgx.Tx, dir site.Directory) error {
		key, err := dir.Select(in.EstablishmentID)
		if err != nil {
			return err
		}
		if err := dir.Open(key); err != nil {
			return err
		}
		at, period, err := s.writableDay(ctx, q, tx, p, in.OccurredOn)
		if err != nil {
			return err
		}
		var accumulated int64
		for i, line := range lines {
			source, err := cashSource(ctx, q, dir, org, line.EntryID, at.Time)
			if err != nil {
				return err
			}
			if source.EstablishmentID != key {
				return app.ErrMissing
			}
			if err := afterSource(in.OccurredOn, source.SourceDay); err != nil {
				return err
			}
			account := cashAccount(source)
			var event cash.Event
			use := int64(1)
			if in.Kind == "WRITE_OFF" {
				event, err = account.WriteOff(line.Principal, line.Reason, line.Revision)
			} else {
				event, err = account.Settle(line.Components, ref.current, in.Method, *in.Amount, line.Revision)
			}
			if err != nil {
				return err
			}
			if in.Kind == "ALLOCATE" {
				if event.Direction != in.Direction {
					return app.ErrConflict
				}
				var used int64
				use, used, err = allocate(ctx, q, org, event, ref)
				if err != nil {
					return err
				}
				accumulated += event.Amount
				if used != accumulated {
					return cash.ErrReference
				}
			}
			row := db.FiscalCashRecordParams{OrgID: org, EntryID: line.EntryID, Member: p.Member, OperationID: id, SourceRevision: line.Revision, Kind: event.Kind,
				PrincipalCentavos: line.Principal, InterestCentavos: line.Interest, DiscountCentavos: line.Discount, FeeCentavos: line.Fee, WriteOffReason: line.Reason,
				Direction: event.Direction, AmountCentavos: event.Amount, StatementCentavos: event.Whole(), AllocatedCentavos: accumulated,
				ReferenceDigest: event.Digest, ReferenceUse: use, Method: event.Method, OccurredOn: in.OccurredOn, RecordedAt: at, ReportingDay: period.Day, ReportingZone: period.Zone}
			if in.Kind == "WRITE_OFF" {
				return q.FiscalCashRecord(ctx, row)
			}
			childHash := []any{"allocation.v1", org, p.Member, id, i, line, ref.current, event.Amount}
			if err := s.child(ctx, tx, p, id, cashAction, "fiscal.cash", childHash, func(q *db.Queries, child string) error {
				row.OperationID = child
				return q.FiscalCashRecord(ctx, row)
			}); err != nil {
				return err
			}
		}
		if accumulated != *in.Amount {
			return app.ErrConflict
		}
		return nil
	})
}
