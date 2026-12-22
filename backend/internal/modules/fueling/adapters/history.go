package adapters

import (
	"context"
	"encoding/json"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fueling"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	historyTarget    = "fueling.import"
	historyConfirmed = historyTarget + ".confirmed"
	historyReversed  = historyTarget + ".reversed"
	// historyPeriod is the constraint both guards name for a closed month.
	historyPeriod = "org_fueling_import_period"
)

func HistoryAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: historyConfirmed, TargetType: historyTarget}, {Action: historyReversed, TargetType: historyTarget}}
}

type HistoryAuthority interface {
	// CheckFuelingHistoryTx proves import.batch.run over the whole organization.
	// A write also takes the lock that every stored fact below depends on.
	CheckFuelingHistoryTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member string, write bool) error
}

// HistoryStore keeps declared fuelings apart from the signed ones (EDR-448).
type HistoryStore struct {
	Pool      *pgxpool.Pool
	Authority HistoryAuthority
	Audit     auditing.TransactionRunner
}

var _ app.HistoryService = HistoryStore{}

func (s HistoryStore) transaction(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, write bool, work func(pgx.Tx, *q.Queries) error) error {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) {
		return app.ErrNotFound
	}
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckFuelingHistoryTx(ctx, tx, scope, actor, member, write); err != nil {
			return err
		}
		return work(tx, q.New(tx))
	})
	var refused *pgconn.PgError
	if errors.As(err, &refused) && refused.ConstraintName == historyPeriod {
		return app.ErrPeriodLocked
	}
	return err
}

func (s HistoryStore) PreviewHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, sheet app.HistorySheet) (app.HistoryPreview, error) {
	var preview app.HistoryPreview
	err := s.transaction(ctx, scope, actor, member, true, func(_ pgx.Tx, queries *q.Queries) error {
		verdict, err := app.JudgeHistory(ctx, historyFacts{queries, scope.OrgID().String()}, sheet)
		preview = verdict.Preview()
		preview.Proof = verdict.Proof(sheet.PayloadDigest())
		return err
	})
	if err != nil {
		return app.HistoryPreview{}, err
	}
	return preview, nil
}

// ConfirmHistory judges the sheet again under the lock and stores it only when
// nothing changed since the preview. A repeated operation answers the stored
// batch before anything is judged.
func (s HistoryStore) ConfirmHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, operation, proof string, sheet app.HistorySheet) (app.HistoryBatch, bool, error) {
	if !audit.ValidID(operation) || sheet.Validate() != nil {
		return app.HistoryBatch{}, false, review.ErrInvalid
	}
	org, payload := scope.OrgID().String(), sheet.PayloadDigest()
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: historyConfirmed, TargetType: historyTarget, TargetID: operation, RequestHash: payload}
	return s.command(ctx, scope, actor, member, event, func(ctx context.Context, queries *q.Queries) error {
		verdict, err := app.JudgeHistory(ctx, historyFacts{queries, org}, sheet)
		if err != nil {
			return err
		}
		if verdict.Proof(payload) != proof {
			return review.ErrConflict
		}
		if len(verdict.Entries) == 0 {
			return review.ErrInvalid
		}
		lines, err := historyRows(verdict.Entries)
		if err != nil {
			return err
		}
		if err := queries.InsertFuelingImport(ctx, q.InsertFuelingImportParams{OrgID: org, ID: operation, Source: sheet.Source, ContentDigest: sheet.Digest, Member: member}); err != nil {
			return err
		}
		stored, err := queries.InsertFuelingImportLines(ctx, q.InsertFuelingImportLinesParams{OrgID: org, ImportID: operation, Lines: lines})
		if err == nil && stored != int64(len(verdict.Entries)) {
			err = app.ErrUnavailable
		}
		return err
	})
}

func (s HistoryStore) UndoHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, batch, operation, reason string) (app.HistoryBatch, bool, error) {
	if !audit.ValidID(batch) {
		return app.HistoryBatch{}, false, app.ErrNotFound
	}
	if !audit.ValidID(operation) || !app.HistoryText(reason, 280, true) {
		return app.HistoryBatch{}, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, batch, reason})
	if err != nil {
		return app.HistoryBatch{}, false, app.ErrUnavailable
	}
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: historyReversed, TargetType: historyTarget, TargetID: batch, RequestHash: app.HistoryDigest(request)}
	return s.command(ctx, scope, actor, member, event, func(ctx context.Context, queries *q.Queries) error {
		current, err := historyBatch(ctx, queries, org, batch)
		if err != nil {
			return err
		}
		if current.Undone != nil {
			return review.ErrConflict
		}
		return queries.InsertFuelingImportReversal(ctx, q.InsertFuelingImportReversalParams{OrgID: org, ImportID: batch, OperationID: operation, Reason: reason, Member: member})
	})
}

// command runs one audited change once and answers the batch it is about.
func (s HistoryStore) command(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, event audit.Event, work func(context.Context, *q.Queries) error) (app.HistoryBatch, bool, error) {
	var batch app.HistoryBatch
	var replayed bool
	err := s.transaction(ctx, scope, actor, member, true, func(tx pgx.Tx, queries *q.Queries) error {
		var err error
		if replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, _ pgx.Tx) error { return work(ctx, queries) }); err != nil {
			return err
		}
		batch, err = historyBatch(ctx, queries, scope.OrgID().String(), event.TargetID)
		return err
	})
	if err != nil {
		return app.HistoryBatch{}, false, err
	}
	return batch, replayed, nil
}

func historyView(r q.FuelingImportsRow) (app.HistoryBatch, error) {
	if !r.ImportedAt.Valid || r.Lines < 1 {
		return app.HistoryBatch{}, app.ErrUnavailable
	}
	batch := app.HistoryBatch{ID: r.ImportID, Source: r.Source, Digest: r.ContentDigest, ImportedAt: orgtime.FormatInstant(r.ImportedAt.Time), ImportedBy: r.ImportedBy,
		Lines: r.Lines, Vehicles: r.Vehicles, Doubts: r.Doubts, FirstDay: r.FirstDay, LastDay: r.LastDay, Quantity: r.Quantity, Paid: r.Paid}
	if r.UndoneAt.Valid {
		batch.Undone = &app.HistoryUndo{Reason: r.UndoneReason, At: orgtime.FormatInstant(r.UndoneAt.Time), By: r.UndoneBy}
	}
	return batch, nil
}

func historyBatch(ctx context.Context, queries *q.Queries, org, batch string) (app.HistoryBatch, error) {
	rows, err := queries.FuelingImports(ctx, q.FuelingImportsParams{OrgID: org, ImportID: batch, RowLimit: 1})
	if err != nil {
		return app.HistoryBatch{}, err
	}
	if len(rows) == 0 {
		return app.HistoryBatch{}, app.ErrNotFound
	}
	return historyView(rows[0])
}

func (s HistoryStore) ListHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, after string, limit int) (app.HistoryPage, error) {
	if limit < 1 || limit > 100 || after != "" && !audit.ValidID(after) {
		return app.HistoryPage{}, review.ErrInvalid
	}
	page := app.HistoryPage{Items: []app.HistoryBatch{}}
	err := s.transaction(ctx, scope, actor, member, false, func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.FuelingImports(ctx, q.FuelingImportsParams{OrgID: scope.OrgID().String(), AfterID: after, RowLimit: int32(limit + 1)})
		if err != nil {
			return err
		}
		for i, row := range rows {
			if i == limit {
				page.NextID = page.Items[i-1].ID
				break
			}
			batch, err := historyView(row)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, batch)
		}
		return nil
	})
	if err != nil {
		return app.HistoryPage{}, err
	}
	return page, nil
}

func (s HistoryStore) ReadHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, batch string, after, limit int) (app.HistoryView, error) {
	if !audit.ValidID(batch) {
		return app.HistoryView{}, app.ErrNotFound
	}
	if limit < 1 || limit > 100 || after < 0 || after > 1_000_000 {
		return app.HistoryView{}, review.ErrInvalid
	}
	view := app.HistoryView{Rows: []app.HistoryRow{}}
	err := s.transaction(ctx, scope, actor, member, false, func(_ pgx.Tx, queries *q.Queries) error {
		org := scope.OrgID().String()
		var err error
		if view.Batch, err = historyBatch(ctx, queries, org, batch); err != nil {
			return err
		}
		rows, err := queries.FuelingImportLines(ctx, q.FuelingImportLinesParams{OrgID: org, ImportID: batch, AfterLine: int32(after), RowLimit: int32(limit + 1)})
		for i, r := range rows {
			if i == limit {
				view.NextLine = view.Rows[i-1].Line
				break
			}
			row := app.HistoryRow{Line: int(r.LineNumber), AssetID: r.AssetID, Vehicle: r.Vehicle, Identifier: r.Identifier, Day: r.Day, Clock: r.Clock, Product: r.Product,
				Quantity: r.Quantity, Paid: r.PaidCentavos, Fill: r.Fill, Meter: r.MeterKind, Doubt: r.ReadingInDoubt, Supplier: r.SupplierName, Note: r.Note}
			if r.MeterKind != "" {
				row.Reading = &r.Reading
			}
			view.Rows = append(view.Rows, row)
		}
		return err
	})
	if err != nil {
		return app.HistoryView{}, err
	}
	return view, nil
}

func historyRows(entries []app.HistoryEntry) ([]byte, error) {
	type row struct {
		Line     int    `json:"line"`
		Asset    string `json:"asset"`
		Day      string `json:"day"`
		Clock    string `json:"clock"`
		Product  string `json:"product"`
		Quantity int64  `json:"quantity"`
		Paid     int64  `json:"paid"`
		Fill     string `json:"fill"`
		Kind     string `json:"kind"`
		Reading  *int64 `json:"reading"`
		Doubt    bool   `json:"doubt"`
		Supplier string `json:"supplier"`
		Note     string `json:"note"`
	}
	rows := make([]row, len(entries))
	for i, e := range entries {
		rows[i] = row{e.Line, e.AssetID, e.At.Day(), e.At.Clock(), string(e.Product), e.Quantity, e.Paid, e.Fill, string(e.Meter), e.Reading, e.Doubt, e.Supplier, e.Note}
	}
	return json.Marshal(rows)
}

// historyFacts reads what judges a sheet inside the transaction that decides.
type historyFacts struct {
	queries *q.Queries
	org     string
}

var _ app.HistorySource = historyFacts{}

func (f historyFacts) Clock(ctx context.Context) (app.HistoryClock, error) {
	row, err := f.queries.HistoryClock(ctx, f.org)
	return app.HistoryClock{Today: row.Today, Minute: row.Clock, Window: row.WindowMinutes}, err
}

func (f historyFacts) LockedMonths(ctx context.Context) (map[string]bool, error) {
	months, err := f.queries.HistoryLockedMonths(ctx, f.org)
	locked := make(map[string]bool, len(months))
	for _, month := range months {
		locked[month] = true
	}
	return locked, err
}

func (f historyFacts) Vehicles(ctx context.Context, plates, numbers []string) ([]app.HistoryVehicle, error) {
	rows, err := f.queries.HistoryVehicles(ctx, q.HistoryVehiclesParams{OrgID: f.org, Plates: plates, Numbers: numbers})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	tanks, err := f.queries.HistoryTanks(ctx, q.HistoryTanksParams{OrgID: f.org, Assets: ids})
	if err != nil {
		return nil, err
	}
	limits := make(map[string]map[fuel.ProductCode]int64, len(rows))
	for _, t := range tanks {
		if limits[t.AssetID] == nil {
			limits[t.AssetID] = map[fuel.ProductCode]int64{}
		}
		limits[t.AssetID][fuel.ProductCode(t.Product)] = t.TankLimit
	}
	vehicles := make([]app.HistoryVehicle, len(rows))
	for i, r := range rows {
		kind := meter.Odometer
		if r.UsageBasis == "HOURS" {
			kind = meter.HourMeter
		}
		vehicles[i] = app.HistoryVehicle{ID: r.ID, Plate: r.PlateKey, Number: r.FleetKey, Kind: r.Kind, State: r.State, Meter: kind, Acquired: r.AcquiredOn, Disposed: r.DisposedOn, Limits: limits[r.ID]}
	}
	return vehicles, nil
}

func (f historyFacts) Nearby(ctx context.Context, entries []app.HistoryEntry) (map[int][]app.StoredSupply, error) {
	type probe struct {
		N        int    `json:"n"`
		Asset    string `json:"asset"`
		Product  string `json:"product"`
		Day      string `json:"day"`
		Quantity int64  `json:"quantity"`
		Paid     int64  `json:"paid"`
	}
	probes, assets := make([]probe, len(entries)), make(map[int]fuel.Supply, len(entries))
	for i, e := range entries {
		probes[i], assets[e.Line] = probe{e.Line, e.AssetID, string(e.Product), e.At.Day(), e.Quantity, e.Paid}, e.Supply
	}
	raw, err := json.Marshal(probes)
	if err != nil {
		return nil, err
	}
	rows, err := f.queries.HistoryNearby(ctx, q.HistoryNearbyParams{OrgID: f.org, Lines: raw})
	if err != nil {
		return nil, err
	}
	found := map[int][]app.StoredSupply{}
	for _, r := range rows {
		at, err := fuel.NewMoment(r.Day, r.Clock)
		if err != nil {
			return nil, app.ErrUnavailable
		}
		code := map[string]app.HistoryCode{"RECORDED": app.HistoryAlreadyRecorded, "STOCK": app.HistoryAlreadyDispensed, "IMPORTED": app.HistoryAlreadyImported}[r.Source]
		supply := assets[int(r.Line)]
		supply.At, supply.Quantity, supply.Paid = at, r.Quantity, r.Paid
		found[int(r.Line)] = append(found[int(r.Line)], app.StoredSupply{Supply: supply, Code: code})
	}
	return found, nil
}

func (f historyFacts) Bounds(ctx context.Context, entries []app.HistoryEntry) (map[int]app.ReadingBounds, error) {
	type probe struct {
		N     int    `json:"n"`
		Asset string `json:"asset"`
		Kind  string `json:"kind"`
		Day   string `json:"day"`
		Clock string `json:"clock"`
	}
	probes := make([]probe, len(entries))
	for i, e := range entries {
		probes[i] = probe{e.Line, e.AssetID, string(e.Meter), e.At.Day(), e.At.Clock()}
	}
	raw, err := json.Marshal(probes)
	if err != nil {
		return nil, err
	}
	rows, err := f.queries.HistoryReadings(ctx, q.HistoryReadingsParams{OrgID: f.org, Lines: raw})
	if err != nil {
		return nil, err
	}
	known := func(n int64) *int64 {
		if n < 0 {
			return nil
		}
		return &n
	}
	bounds := make(map[int]app.ReadingBounds, len(rows))
	for _, r := range rows {
		bounds[int(r.Line)] = app.ReadingBounds{Stretch: r.Stretch, Below: known(r.Below), Above: known(r.Above)}
	}
	return bounds, nil
}
