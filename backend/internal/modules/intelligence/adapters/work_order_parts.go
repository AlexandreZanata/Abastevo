package adapters

import (
	"context"
	"errors"
	"strings"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	stock "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fuelstock/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

// Part returns one balance, never a catalogue shared across companies.
func (s *Store) Part(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, code string) (app.PartBalance, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.WorkOrderPolicy(false), false, func(tx pgx.Tx) (app.PartBalance, error) {
		db := q.New(tx)
		choice, err := workshopControl(ctx, db, org, "parts")
		enabled := choice == "true"
		out := app.PartBalance{Enabled: enabled, Code: code}
		if err != nil || !enabled || code == "" {
			return out, err
		}
		row, err := db.PartByCode(ctx, q.PartByCodeParams{OrgID: org, Code: code})
		if errors.Is(err, pgx.ErrNoRows) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out.Name, out.Unit, out.Quantity, out.Value, out.Revision = row.Name, row.Unit, row.QuantityMilli, row.ValueCentavos, row.Revision
		return out, nil
	})
}

func (s *Store) receivePart(ctx context.Context, tx pgx.Tx, org string, in app.SaveWorkOrderInput) (map[string]any, error) {
	if err := requireRecords(ctx, tx, org, workOrderRecords, sent(in.WorkOrderID)...); err != nil {
		return nil, err
	}
	if !app.ValidPartCode(in.PartCode) || strings.TrimSpace(in.PartName) == "" || in.PartDeltaMilli <= 0 || in.PartDeltaMilli > stock.MaxQuantityMilli ||
		in.PartAmountCentavos < 0 || in.PartAmountCentavos > stock.MaxValueCentavos {
		return nil, app.ErrInvalid
	}
	id, err := s.NewID()
	if err != nil {
		return nil, app.ErrUnavailable
	}
	item, err := q.New(tx).ReceivePart(ctx, q.ReceivePartParams{OrgID: org, ID: id, Op: in.OperationID, Code: in.PartCode, Name: in.PartName,
		Unit: in.PartUnit, Quantity: in.PartDeltaMilli, Amount: in.PartAmountCentavos, OrderID: in.WorkOrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, app.ErrInvalid
	}
	if err != nil {
		return nil, mapPGErr(err)
	}
	return map[string]any{"part_code": in.PartCode, "quantity_milli": item.QuantityMilli, "value_centavos": item.ValueCentavos}, nil
}

// BR-MAINT-045. Resolve every named part under the same locks as the order.
// No external receipt or client-supplied price can post a separate expense.
func issueOrderParts(ctx context.Context, tx pgx.Tx, org, order string, lines []app.WorkOrderLineInput) error {
	var codes []string
	parts := make(map[string]*app.WorkOrderLineInput)
	for i := range lines {
		l := &lines[i]
		if l.PartCode == "" && l.PartUnit == "" {
			continue
		}
		if !app.ValidPartCode(l.PartCode) || l.Kind != "PART" || l.PartUnit == "" || l.QuantityMilli <= 0 || l.QuantityMilli > stock.MaxQuantityMilli ||
			l.UnitPriceMilli != 0 || l.LineTotalCents == nil || parts[l.PartCode] != nil {
			return app.ErrInvalid
		}
		codes = append(codes, l.PartCode)
		parts[l.PartCode] = l
	}
	if len(codes) == 0 {
		return nil
	}
	db := q.New(tx)
	choice, err := workshopControl(ctx, db, org, "parts")
	enabled := choice == "true"
	if err != nil {
		return err
	}
	if !enabled {
		return ErrControlDisabled
	}
	balances, err := db.LockOrderParts(ctx, q.LockOrderPartsParams{OrgID: org, Codes: codes})
	if err != nil {
		return err
	}
	if len(balances) != len(codes) {
		return app.ErrInvalid
	}
	for _, item := range balances {
		line := parts[item.Code]
		if line.PartUnit != item.Unit || item.ValueCentavos > stock.MaxValueCentavos {
			return app.ErrInvalid
		}
		cost, err := stock.ProportionalCost(item.QuantityMilli, item.ValueCentavos, line.QuantityMilli)
		if err != nil {
			return app.ErrInvalid
		}
		// The operator confirms the expected amount. A receipt or another
		// issue since the preview may have changed the moving average.
		if *line.LineTotalCents != cost {
			return app.ErrConflict
		}
		price, err := stock.RoundHalfUpScaled(item.ValueCentavos*10000, item.QuantityMilli)
		if err != nil {
			return app.ErrInvalid
		}
		line.Description, line.UnitPriceMilli, line.LineTotalCents = item.Name, price, &cost
		changed, err := db.IssueOrderPart(ctx, q.IssueOrderPartParams{OrgID: org, OrderID: order, Code: item.Code, Quantity: line.QuantityMilli, Amount: cost})
		if err != nil {
			return mapPGErr(err)
		}
		if changed != 1 {
			return app.ErrConflict
		}
	}
	return nil
}
