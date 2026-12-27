package adapters

import (
	"context"
	"encoding/json"
	"strconv"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fleet"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/jackc/pgx/v5"
)

// No private domain MarshalJSON is used: it deliberately redacts itself.
type tankRecord struct {
	Role     string   `json:"role"`
	Capacity int64    `json:"capacity"`
	Unit     string   `json:"unit"`
	Products []string `json:"products"`
}
type expectedRecord struct {
	Product string `json:"product"`
	Basis   string `json:"basis"`
	Value   int64  `json:"value"`
	Unit    string `json:"unit"`
	Source  string `json:"source"`
	Date    string `json:"date"`
}
type revisionRecord struct {
	Kind          string           `json:"kind"`
	CategoryID    string           `json:"category_id"`
	CategoryLabel string           `json:"category_label"`
	Name          string           `json:"name"`
	FleetNumber   string           `json:"fleet_number"`
	Plate         string           `json:"plate"`
	SerialNumber  string           `json:"serial_number"`
	UsageBasis    string           `json:"usage_basis"`
	State         string           `json:"state"`
	UnitID        string           `json:"unit_id"`
	Tanks         []tankRecord     `json:"tanks"`
	Expected      []expectedRecord `json:"expected"`
	// EMP-FLEET-003 fields are omitted when absent, so every snapshot shape
	// written before 201 is reproduced byte for byte.
	AcquiredAt string          `json:"acquired_at,omitempty"`
	Disposal   *disposalRecord `json:"disposal,omitempty"`
}
type disposalRecord struct {
	Kind   string `json:"kind"`
	At     string `json:"disposed_at"`
	Reason string `json:"reason"`
}

func snapshotBytes(v app.AssetView) ([]byte, error) {
	r := revisionRecord{Kind: string(v.Profile.Kind), CategoryID: v.Profile.Category, CategoryLabel: v.CategoryLabel, Name: v.Profile.Name, FleetNumber: v.Profile.FleetNumber, Plate: v.Profile.Plate, SerialNumber: v.Profile.SerialNumber, UsageBasis: string(v.Profile.UsageBasis), State: string(v.State), UnitID: v.UnitID, Tanks: []tankRecord{}, Expected: []expectedRecord{}}
	for _, t := range v.Profile.Tanks {
		x := t.Snapshot()
		r.Tanks = append(r.Tanks, tankRecord{string(x.Role), x.Capacity, string(x.Unit), x.Products})
	}
	for _, e := range v.Profile.Expected {
		x := e.Snapshot()
		r.Expected = append(r.Expected, expectedRecord{x.Product, string(x.Basis), x.Value, string(x.Unit), x.Source, x.Date})
	}
	if v.AcquiredAt != nil {
		r.AcquiredAt = orgtime.FormatInstant(*v.AcquiredAt)
	}
	if d := v.Disposal; d != nil {
		r.Disposal = &disposalRecord{Kind: string(d.Kind), At: orgtime.FormatInstant(d.At), Reason: d.Reason}
	}
	return json.Marshal(r)
}

type ownedCatalog struct {
	fuel.Catalog
	categoryID string
}

func (c ownedCatalog) Category(code string) (fleet.CategoryDescriptor, bool) {
	return fleet.CategoryDescriptor{Code: c.categoryID}, code == c.categoryID
}
func assetRef(scope kernel.OrgScope, id string) (fleet.AssetRef, error) {
	parsed, err := fleet.ParseAssetID(id)
	if err != nil {
		return fleet.AssetRef{}, err
	}
	return fleet.NewAssetRef(scope, parsed)
}
func validated(scope kernel.OrgScope, id string, p fleet.Profile) (fleet.Snapshot, error) {
	ref, err := assetRef(scope, id)
	if err != nil {
		return fleet.Snapshot{}, err
	}
	asset, err := fleet.NewDraft(ref, p, ownedCatalog{categoryID: p.Category})
	if err != nil {
		return fleet.Snapshot{}, err
	}
	return asset.Snapshot(scope)
}
func loadAsset(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, id string) (app.AssetView, error) {
	views, err := loadAssets(ctx, tx, scope, []string{id})
	if err != nil {
		return app.AssetView{}, err
	}
	return views[0], nil
}

// loadAssets returns the views in the order of the ids. It sends the same few
// queries for one asset and for a page of them.
func loadAssets(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, ids []string) ([]app.AssetView, error) {
	if len(ids) == 0 {
		return []app.AssetView{}, nil
	}
	queries := q.New(tx)
	org := scope.OrgID().String()
	rows, err := queries.AssetsByID(ctx, q.AssetsByIDParams{OrgID: org, Ids: ids})
	if err != nil {
		return nil, err
	}
	stored := make(map[string]*storedAsset, len(rows))
	for _, row := range rows {
		stored[row.ID] = &storedAsset{row: row}
	}
	tanks, err := queries.AssetTanks(ctx, q.AssetTanksParams{OrgID: org, AssetIds: ids})
	if err != nil {
		return nil, err
	}
	for _, t := range tanks {
		if a := stored[t.AssetID]; a != nil {
			a.tanks = append(a.tanks, t)
		}
	}
	products, err := queries.AssetTankProducts(ctx, q.AssetTankProductsParams{OrgID: org, AssetIds: ids})
	if err != nil {
		return nil, err
	}
	for _, p := range products {
		if a := stored[p.AssetID]; a != nil {
			a.products = append(a.products, p)
		}
	}
	expected, err := queries.AssetExpected(ctx, q.AssetExpectedParams{OrgID: org, AssetIds: ids})
	if err != nil {
		return nil, err
	}
	for _, e := range expected {
		if a := stored[e.AssetID]; a != nil {
			a.expected = append(a.expected, e)
		}
	}
	allocations, err := queries.AssetCurrentAllocations(ctx, q.AssetCurrentAllocationsParams{OrgID: org, AssetIds: ids})
	if err != nil {
		return nil, err
	}
	for _, current := range allocations {
		if a := stored[current.AssetID]; a != nil {
			a.allocation = &app.UnitAllocation{UnitID: current.UnitID, StartedAt: current.StartedAt.Time}
		}
	}
	views := make([]app.AssetView, 0, len(ids))
	for _, id := range ids {
		a := stored[id]
		if a == nil {
			return nil, pgx.ErrNoRows
		}
		view, err := a.view(scope, id)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

// storedAsset is one asset as its tables hold it.
type storedAsset struct {
	row        q.AssetsByIDRow
	tanks      []q.AssetTanksRow
	products   []q.AssetTankProductsRow
	expected   []q.AssetExpectedRow
	allocation *app.UnitAllocation
}

func (a *storedAsset) view(scope kernel.OrgScope, id string) (app.AssetView, error) {
	row := a.row
	p := fleet.Profile{Kind: fleet.Kind(row.Kind), Category: row.CategoryID, Name: row.Name, FleetNumber: row.FleetNumber, Plate: row.Plate, SerialNumber: row.SerialNumber, UsageBasis: fleet.Basis(row.UsageBasis)}
	for _, t := range a.tanks {
		var products []string
		for _, held := range a.products {
			if held.TankPosition == t.Position {
				products = append(products, held.Product)
			}
		}
		value, err := fleet.NewTank(fuel.Catalog{}, fleet.TankRole(t.Role), strconv.FormatInt(t.Capacity, 10), products)
		if err != nil || value.Snapshot().Unit != fleet.Unit(t.Unit) {
			return app.AssetView{}, app.ErrUnavailable
		}
		p.Tanks = append(p.Tanks, value)
	}
	for _, e := range a.expected {
		v, err := fleet.NewExpectedConsumption(fuel.Catalog{}, e.Product, fleet.Basis(e.Basis), strconv.FormatInt(e.Value, 10), e.Source, e.ReferenceDate)
		if err != nil || v.Snapshot().Unit != fleet.Unit(e.Unit) {
			return app.AssetView{}, app.ErrUnavailable
		}
		p.Expected = append(p.Expected, v)
	}
	checked, err := validated(scope, id, p)
	if err != nil || checked.FleetKey != row.FleetKey || checked.PlateKey != row.PlateKey {
		return app.AssetView{}, app.ErrUnavailable
	}
	state, err := fleet.ParseState(row.State)
	if err != nil || row.Revision < 1 {
		return app.AssetView{}, app.ErrUnavailable
	}
	view := app.AssetView{Ref: checked.Ref, Profile: checked.Profile, CategoryLabel: row.CategoryLabel, State: state, Revision: row.Revision, UnitID: row.UnitID, Allocation: a.allocation}
	if row.AcquiredAt.Valid {
		at, err := exactMeterTime(row.AcquiredAt, row.AcquiredSubmicro)
		if err != nil {
			return app.AssetView{}, app.ErrUnavailable
		}
		view.AcquiredAt = &at
	}
	if row.DisposedAt.Valid {
		at, err := exactMeterTime(row.DisposedAt, row.DisposedSubmicro)
		if err != nil {
			return app.AssetView{}, app.ErrUnavailable
		}
		view.Disposal = &app.AssetDisposal{Kind: fleet.DisposalKind(row.DisposalKind), At: at, Reason: row.DisposalReason}
	}
	if (state == fleet.Disposed || state == fleet.Archived) != (view.Disposal != nil) {
		return app.AssetView{}, app.ErrUnavailable
	}
	// B-BR-EMP-678: the initial allocation keeps its unit; the asset may have
	// moved since.
	if state == fleet.Active && (view.Allocation == nil || view.UnitID == "") {
		return app.AssetView{}, app.ErrUnavailable
	}
	return view, nil
}
func saveConfiguration(ctx context.Context, queries *q.Queries, org, id string, p fleet.Profile) error {
	if err := queries.DeleteAssetExpected(ctx, q.DeleteAssetExpectedParams{OrgID: org, AssetID: id}); err != nil {
		return err
	}
	if err := queries.DeleteAssetTanks(ctx, q.DeleteAssetTanksParams{OrgID: org, AssetID: id}); err != nil {
		return err
	}
	for pos, tank := range p.Tanks {
		t := tank.Snapshot()
		if err := queries.InsertAssetTank(ctx, q.InsertAssetTankParams{OrgID: org, AssetID: id, Position: int32(pos), Role: string(t.Role), Capacity: t.Capacity, Unit: string(t.Unit)}); err != nil {
			return err
		}
		for _, product := range t.Products {
			if err := queries.InsertAssetTankProduct(ctx, q.InsertAssetTankProductParams{OrgID: org, AssetID: id, TankPosition: int32(pos), Product: product, Unit: string(t.Unit)}); err != nil {
				return err
			}
		}
	}
	for position, reference := range p.Expected {
		e := reference.Snapshot()
		if err := queries.InsertAssetExpected(ctx, q.InsertAssetExpectedParams{OrgID: org, AssetID: id, Position: int32(position), Product: e.Product, Basis: string(e.Basis), Value: e.Value, Unit: string(e.Unit), Source: e.Source, ReferenceDate: e.Date}); err != nil {
			return err
		}
	}
	return nil
}
