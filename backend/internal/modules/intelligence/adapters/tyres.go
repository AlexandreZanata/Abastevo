package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

// The projection and the immutable work-order receipts must agree. Never
// manufacture an installation date for a component from the legacy editor.
func tyreHistory(ctx context.Context, tx pgx.Tx, org, serial string, tyre bool) (app.TyreHistory, error) {
	db := q.New(tx)
	h := app.TyreHistory{Serial: serial, Events: []app.TyreEntry{}}
	control := "components"
	if tyre {
		control = "tyres"
	}
	choice, err := workshopControl(ctx, db, org, control)
	h.Enabled = choice == "true"
	if err != nil || !h.Enabled || serial == "" {
		return h, err
	}
	rows, err := db.TyreComponent(ctx, q.TyreComponentParams{OrgID: org, Serial: serial})
	if err != nil || len(rows) == 0 {
		return h, err
	}
	if len(rows) != 1 || (rows[0].Kind == "TYRE") != tyre {
		return h, app.ErrConflict
	}
	h.ID, h.ComponentKind = rows[0].ID, rows[0].Kind
	events, err := db.TyreEvents(ctx, q.TyreEventsParams{OrgID: org, ComponentID: h.ID})
	if err != nil {
		return h, err
	}
	for _, v := range events {
		var e app.TyreEntry
		if json.Unmarshal([]byte(v), &e) != nil || h.Apply(e) != nil {
			return h, app.ErrUnavailable
		}
	}
	if h.Revision != rows[0].Revision || h.State != rows[0].State || h.Position != rows[0].Position || h.AssetID != rows[0].AssetID {
		return h, app.ErrConflict
	}
	return h, nil
}

// TyreUsage keeps all disjoint spans of one asset on one meter revision.
type TyreUsage interface {
	UsageRangesTx(context.Context, pgx.Tx, kernel.OrgScope, string, meter.Kind, []fleet.MeterWindow) ([]fleet.MeterUsage, error)
}

func (s *Store) TrackedComponent(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, serial string, tyre bool) (app.TyreHistory, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.WorkOrderPolicy(false), false, func(tx pgx.Tx) (app.TyreHistory, error) {
		h, err := tyreHistory(ctx, tx, org, serial, tyre)
		if err != nil || h.ID == "" {
			return h, err
		}
		h.UsageStatus = "INSUFFICIENT_DATA"
		if s.Usage == nil {
			return h, nil
		}
		windows := h.Spans(time.Now().UTC())
		h.Metres, err = tyreMetres(ctx, tx, s.Usage, scope, windows)
		if err == nil && !tyre {
			h.Seconds, err = componentUsage(ctx, tx, s.Usage, scope, windows, meter.HourMeter)
		}
		if h.Metres != nil || h.Seconds != nil {
			h.UsageStatus = "COMPUTED"
		}
		if err == nil {
			err = s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, app.WorkOrderPolicy(false), false)
		}
		if err != nil {
			return app.TyreHistory{}, err
		}
		return h, nil
	})
}

func tyreMetres(ctx context.Context, tx pgx.Tx, port TyreUsage, scope kernel.OrgScope, spans []app.UsageInterval) (*int64, error) {
	return componentUsage(ctx, tx, port, scope, spans, meter.Odometer)
}

// Keep the two physical units separate. A missing interval invalidates the
// entire total for that meter rather than silently treating the gap as zero.
func componentUsage(ctx context.Context, tx pgx.Tx, port TyreUsage, scope kernel.OrgScope, spans []app.UsageInterval, kind meter.Kind) (*int64, error) {
	byAsset := map[string][]fleet.MeterWindow{}
	var assets []string
	for _, span := range spans {
		if _, ok := byAsset[span.Asset]; !ok {
			assets = append(assets, span.Asset)
		}
		byAsset[span.Asset] = append(byAsset[span.Asset], fleet.MeterWindow{From: span.Start, To: span.End, ObservedOnly: true})
	}
	if len(assets) == 0 {
		return nil, nil
	}
	// Keep meter locks in a stable order across concurrent transfers.
	sort.Strings(assets)
	var total int64
	for _, asset := range assets {
		windows := byAsset[asset]
		figures, err := port.UsageRangesTx(ctx, tx, scope, asset, kind, windows)
		if errors.Is(err, fleet.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if len(figures) != len(windows) {
			return nil, app.ErrUnavailable
		}
		for i, u := range figures {
			if u.AssetID != asset || u.Kind != kind || !u.From.Equal(windows[i].From) || !u.To.Equal(windows[i].To) {
				return nil, app.ErrUnavailable
			}
			if !u.Known() || u.Start == nil || u.End == nil || u.Start.ReadingID == u.End.ReadingID || u.Usage < 0 || u.Usage > 9007199254740991-total {
				return nil, nil
			}
			total += u.Usage
		}
	}
	return &total, nil
}

func (s *Store) recordTyre(ctx context.Context, tx pgx.Tx, org string, in app.SaveWorkOrderInput) (map[string]any, error) {
	tyre := in.Action == "TYRE_EVENT"
	event, key, kind := in.ComponentEvent, "component_event", in.ComponentKind
	if tyre {
		if kind != "" && kind != "TYRE" {
			return nil, app.ErrInvalid
		}
		event, key, kind = in.Tyre, "tyre", "TYRE"
	} else if kind != "BATTERY" && kind != "PART" && kind != "OTHER" {
		return nil, app.ErrInvalid
	}
	serial := app.TyreLabel(in.SerialNumber, 120)
	slot := app.TyreLabel(in.Position, 64)
	if serial == "" || in.Position != "" && slot == "" || !validUUID(in.WorkOrderID) || !validUUID(in.AssetID) || in.MeterValue != nil {
		return nil, app.ErrInvalid
	}
	h, err := tyreHistory(ctx, tx, org, serial, tyre)
	if err != nil {
		return nil, err
	}
	if !h.Enabled {
		return nil, ErrControlDisabled
	}
	if h.ComponentKind != "" && h.ComponentKind != kind {
		return nil, app.ErrConflict
	}
	h.ComponentKind = kind
	if h.ID != in.ComponentID || h.ID == "" && in.Revision != nil || h.ID != "" && (in.Revision == nil || h.Revision != *in.Revision) {
		return nil, app.ErrConflict
	}
	db := q.New(tx)
	at, err := db.TyreOrder(ctx, q.TyreOrderParams{OrgID: org, AssetID: in.AssetID, OrderID: in.WorkOrderID})
	if err != nil {
		return nil, mapPGErr(err)
	}
	e := app.TyreEntry{Kind: event.Kind, CostCents: event.CostCents, AssetID: in.AssetID, Position: slot, WorkOrderID: in.WorkOrderID, At: at.Time.UTC()}
	if err := h.Apply(e); err != nil {
		return nil, err
	}
	if slot != "" {
		taken, err := db.TyrePositionTaken(ctx, q.TyrePositionTakenParams{OrgID: org, AssetID: in.AssetID, Slot: slot})
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, app.ErrConflict
		}
	}
	if h.ID == "" {
		if h.ID, err = s.NewID(); err != nil {
			return nil, err
		}
		err = db.InstallTrackedComponent(ctx, q.InstallTrackedComponentParams{ComponentKind: kind, OrgID: org, ComponentID: h.ID, Op: in.OperationID, AssetID: h.AssetID, Serial: serial, Slot: slot, AtTime: at, OrderID: in.WorkOrderID})
	} else {
		var n int64
		n, err = db.UpdateTrackedComponent(ctx, q.UpdateTrackedComponentParams{ComponentKind: kind, OrgID: org, ComponentID: h.ID, Expected: *in.Revision, AssetID: h.AssetID, Slot: slot, Status: h.State, EventKind: e.Kind, AtTime: at, OrderID: in.WorkOrderID})
		if err == nil && n != 1 {
			return nil, app.ErrConflict
		}
	}
	if err != nil {
		return nil, mapPGErr(err)
	}
	return map[string]any{key: e, "component_kind": kind, "serial_number": serial, "component_id": h.ID, "work_order_id": in.WorkOrderID, "revision": h.Revision, "state": h.State}, nil
}

// The caller holds LockTyreWrites through the legacy or tracked change.
// Reinstallation must use the stored position, independent of request hints.
func allowLegacyInstall(ctx context.Context, db *q.Queries, org, asset, slot, kind string) error {
	control := "components"
	if kind == "TYRE" {
		control = "tyres"
	}
	choice, err := workshopControl(ctx, db, org, control)
	if err != nil {
		return err
	}
	if choice != "" {
		return app.ErrConflict
	}
	if slot == "" || !validUUID(asset) {
		return nil
	}
	taken, err := db.TyrePositionTaken(ctx, q.TyrePositionTakenParams{OrgID: org, AssetID: asset, Slot: slot})
	if err != nil {
		return err
	}
	if taken {
		return app.ErrConflict
	}
	return nil
}

// Keep the existing component command for untracked items. Neither an old
// client nor a concurrent write may bypass a managed tyre's movement log.
func legacyComponent(ctx context.Context, tx pgx.Tx, org string, in *app.SaveWorkOrderInput) error {
	db := q.New(tx)
	if in.ComponentID != "" && !validUUID(in.ComponentID) {
		return app.ErrInvalid
	}
	serial := ""
	if in.ComponentID == "" {
		serial = app.TyreLabel(in.SerialNumber, 120)
		if serial == "" {
			return app.ErrInvalid
		}
	}
	rows, err := db.TyreComponent(ctx, q.TyreComponentParams{OrgID: org, Serial: serial, ComponentID: in.ComponentID})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		if in.ComponentID != "" {
			return app.ErrNotFound
		}
		in.SerialNumber = serial
		if in.Position != "" && validUUID(in.AssetID) {
			in.Position = app.TyreLabel(in.Position, 64)
			if in.Position == "" {
				return app.ErrInvalid
			}
		}
		return allowLegacyInstall(ctx, db, org, in.AssetID, in.Position, in.ComponentKind)
	}
	if in.ComponentID == "" {
		return app.ErrConflict
	}
	events, err := db.TyreEvents(ctx, q.TyreEventsParams{OrgID: org, ComponentID: in.ComponentID})
	if err != nil {
		return err
	}
	stored := rows[0]
	if len(events) > 0 || stored.State == "SCRAPPED" {
		return app.ErrConflict
	}
	if in.ComponentState == "INSTALLED" {
		slot := app.TyreLabel(stored.Position, 64)
		if stored.State != "REMOVED" || stored.Position != "" && slot == "" {
			return app.ErrConflict
		}
		return allowLegacyInstall(ctx, db, org, stored.AssetID, slot, stored.Kind)
	}
	return nil
}
