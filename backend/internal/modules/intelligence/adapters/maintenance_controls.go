package adapters

import (
	"context"
	"encoding/json"
	"strings"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/jackc/pgx/v5"
)

// Controls live in immutable command receipts, including the original
// tyre and parts opt-ins. A replay reads its receipt, never a fresh toggle.
func workshopControl(ctx context.Context, db *q.Queries, org, name string) (string, error) {
	scope := "maint.wo.save"
	if name == "insurance" {
		scope = "maint.plan.save"
	}
	return db.MaintenanceControl(ctx, q.MaintenanceControlParams{OrgID: org, Scope: scope, Control: name + "_enabled"})
}

func changeWorkshopControl(ctx context.Context, tx pgx.Tx, org, action string) (map[string]any, error) {
	enabled := strings.HasPrefix(action, "ENABLE_")
	if enabled {
		pilot, err := q.New(tx).TyrePilot(ctx, org)
		if err != nil {
			return nil, err
		}
		if pilot {
			return nil, ErrControlDisabled
		}
	}
	_, name, _ := strings.Cut(action, "_")
	return map[string]any{strings.ToLower(name) + "_enabled": enabled}, nil
}

// Existing clients may keep their original entries before the first explicit
// decision. An explicit opt-out rejects even those older write shapes.
func guardLegacyEntry(ctx context.Context, tx pgx.Tx, org, name string) error {
	choice, err := workshopControl(ctx, q.New(tx), org, name)
	if err != nil {
		return err
	}
	if choice == "false" {
		return ErrControlDisabled
	}
	return nil
}

// Work-order pages fetch every component line together. The personal request
// and approval views do not expose workshop serials or analytical costs.
func componentLines(ctx context.Context, tx pgx.Tx, org string, orders []app.WorkOrderView) error {
	if len(orders) == 0 {
		return nil
	}
	ids := make([]string, 0, len(orders))
	byID := make(map[string]*app.WorkOrderView, len(orders))
	for i := range orders {
		ids = append(ids, orders[i].ID)
		byID[orders[i].ID] = &orders[i]
	}
	rows, err := q.New(tx).WorkOrderComponentLines(ctx, q.WorkOrderComponentLinesParams{OrgID: org, OrderIds: ids})
	if err != nil {
		return err
	}
	for _, row := range rows {
		line := app.ComponentLine{ID: row.ComponentID, Serial: row.SerialNumber, ComponentKind: row.ComponentKind}
		if json.Unmarshal([]byte(row.Entry), &line.TyreEntry) != nil {
			return app.ErrUnavailable
		}
		order := byID[line.WorkOrderID]
		if order == nil || line.AssetID != order.AssetID {
			return app.ErrUnavailable
		}
		order.ComponentLines = append(order.ComponentLines, line)
	}
	return nil
}
