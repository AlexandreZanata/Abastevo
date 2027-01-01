//go:build integration

package adapters_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	fleetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/adapters"
	fa "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/jackc/pgx/v5"
)

func assetTransferFixture(t *testing.T) (legalFixtureState, *fleetpg.AssetStore, string) {
	t.Helper()
	fx, s, unit := allocationFixture(t)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON org_asset_transfers TO "+role+";GRANT DELETE ON org_asset_unit_periods,org_asset_cost_centre_periods TO "+role); err != nil {
		t.Fatal(err)
	}
	return fx, s, unit
}

func transferDo(t *testing.T, fx legalFixtureState, s *fleetpg.AssetStore, in fa.TransferCreateInput) (fa.TransferResult, bool, error) {
	t.Helper()
	if in.OperationID == "" {
		in.OperationID = onboardingID(t)
	}
	if in.Reason == "" {
		in.Reason = "Synthetic move"
	}
	command, err := fa.NewTransferCreate(in)
	if err != nil {
		t.Fatal(err)
	}
	return s.TransferAsset(t.Context(), fx.scope, fleetActor(fx), fx.member, command)
}

func transferUndo(t *testing.T, fx legalFixtureState, s *fleetpg.AssetStore, asset, transfer string) (fa.TransferResult, bool, error) {
	t.Helper()
	command, err := fa.NewTransferCancel(fa.TransferCancelInput{OperationID: onboardingID(t), AssetID: asset, TransferID: transfer, Reason: "Synthetic withdrawal"})
	if err != nil {
		t.Fatal(err)
	}
	return s.CancelAssetTransfer(t.Context(), fx.scope, fleetActor(fx), fx.member, command)
}

func transferUnitNow(t *testing.T, fx legalFixtureState, s *fleetpg.AssetStore, asset string) string {
	t.Helper()
	view, err := s.ReadAsset(t.Context(), fx.scope, fleetActor(fx), fx.member, asset)
	if err != nil {
		t.Fatal("asset read after a transfer", err)
	}
	return view.UnitID
}

func transferList(t *testing.T, fx legalFixtureState, s *fleetpg.AssetStore, asset string, filter fa.TransferFilter) fa.TransferPage {
	t.Helper()
	page, err := s.ListAssetTransfers(t.Context(), fx.scope, fleetActor(fx), fx.member, asset, filter)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// B-BR-EMP-675/676: one command closes the current periods and opens the next
// at the same instant; what was recorded before it still answers the old unit.
func TestFleetTransferMovesUnitAndCostCentreFromTheInstant(t *testing.T) {
	fx, s, norte := assetTransferFixture(t)
	sul, centre := allocationUnit(t, fx, "SUL"), allocationCentre(t, fx, "CC-SUL")
	asset, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Active)
	start := allocationStart(t, fx, asset)
	op := onboardingID(t)
	first := fa.TransferCreateInput{OperationID: op, AssetID: asset, UnitID: sul, CostCentreID: centre}
	moved, replayed, err := transferDo(t, fx, s, first)
	if err != nil || replayed || moved.TransferID != op || !moved.EffectiveAt.After(start) {
		t.Fatal("transfer", moved, replayed, err)
	}
	if again, replayed, err := transferDo(t, fx, s, first); err != nil || !replayed || again != moved {
		t.Fatal("transfer replay", again, replayed, err)
	}
	if _, _, err := transferDo(t, fx, s, fa.TransferCreateInput{OperationID: op, AssetID: asset, UnitID: norte}); !errors.Is(err, fa.ErrOperationReused) {
		t.Fatal("reused operation", err)
	}
	if got := transferUnitNow(t, fx, s, asset); got != sul {
		t.Fatal("asset read keeps the old unit")
	}
	for name, tc := range map[string]struct {
		at           time.Time
		unit, centre string
	}{"last instant before": {moved.EffectiveAt.Add(-time.Microsecond), norte, ""}, "the instant": {moved.EffectiveAt, sul, centre}} {
		if got, err := allocationAt(t, fx, s, asset, tc.at); err != nil || got.UnitID != tc.unit || got.CostCentreID != tc.centre {
			t.Fatal(name, got.UnitID, got.CostCentreID, err)
		}
	}
	// Only the cost centre leaves: the unit period stays the same open one.
	units := allocationRows(t, fx, "org_asset_unit_periods", "unit_id", asset)
	second, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: sul, Expected: op})
	if err != nil {
		t.Fatal("cost centre removal", err)
	}
	after := allocationRows(t, fx, "org_asset_unit_periods", "unit_id", asset)
	if len(units) != 2 || len(after) != 2 || !after[1].same(units[1]) {
		t.Fatal("the unit history moved with the cost centre", after)
	}
	if centres := allocationRows(t, fx, "org_asset_cost_centre_periods", "cost_centre_id", asset); len(centres) != 1 || centres[0].to == nil || !centres[0].to.Equal(second.EffectiveAt) {
		t.Fatal("cost centre period not closed", centres)
	}
	page := transferList(t, fx, s, asset, fa.TransferFilter{Limit: 1})
	if len(page.Transfers) != 1 || page.Transfers[0].ID != second.TransferID || page.Transfers[0].StateAt(page.At) != fa.TransferApplied || page.Next != 2 {
		t.Fatal("newest page", page.Transfers, page.Next)
	}
	page = transferList(t, fx, s, asset, fa.TransferFilter{Limit: 1, Before: page.Next})
	if len(page.Transfers) != 1 || page.Transfers[0].ID != op || page.Transfers[0].CostCentreID != centre || page.Next != 0 {
		t.Fatal("older page", page.Transfers, page.Next)
	}
	var audited int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND target_id=$2 AND action='fleet.asset.transferred'`, fx.scope.OrgID().String(), asset).Scan(&audited); err != nil || audited != 2 {
		t.Fatal("one audit event per transfer", audited, err)
	}
}

// B-BR-EMP-677: a future transfer is listed, changes nothing before its
// instant and can be withdrawn, last one first, leaving the history as it was.
func TestFleetTransferScheduledCanBeWithdrawnLastFirst(t *testing.T) {
	fx, s, norte := assetTransferFixture(t)
	sul, oeste, centre := allocationUnit(t, fx, "SUL"), allocationUnit(t, fx, "OESTE"), allocationCentre(t, fx, "CC-SUL")
	asset, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Active)
	before := allocationRows(t, fx, "org_asset_unit_periods", "unit_id", asset)
	now := lifecycleDBNow(t, fx).Truncate(time.Microsecond)
	tomorrow, later := now.Add(24*time.Hour), now.Add(48*time.Hour)
	first, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: sul, CostCentreID: centre, EffectiveAt: &tomorrow})
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: oeste, CostCentreID: centre, EffectiveAt: &later, Expected: first.TransferID})
	if err != nil {
		t.Fatal(err)
	}
	if got := transferUnitNow(t, fx, s, asset); got != norte {
		t.Fatal("a scheduled transfer already moved the asset")
	}
	if page := transferList(t, fx, s, asset, fa.TransferFilter{Limit: 10}); len(page.Transfers) != 2 || page.Transfers[0].StateAt(page.At) != fa.TransferScheduled || page.Transfers[1].StateAt(page.At) != fa.TransferScheduled {
		t.Fatal("scheduled transfers", page.Transfers)
	}
	between := now.Add(36 * time.Hour)
	if _, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: norte, EffectiveAt: &between, Expected: second.TransferID}); !errors.Is(err, fleet.ErrInvalid) {
		t.Fatal("transfer before the last one", err)
	}
	if _, _, err := transferUndo(t, fx, s, asset, first.TransferID); !errors.Is(err, fa.ErrConflict) {
		t.Fatal("withdrew a transfer with a later one standing", err)
	}
	for _, id := range []string{second.TransferID, first.TransferID} {
		if v, _, err := transferUndo(t, fx, s, asset, id); err != nil || v.TransferID != id {
			t.Fatal("withdrawal", v, err)
		}
	}
	if _, _, err := transferUndo(t, fx, s, asset, first.TransferID); !errors.Is(err, fa.ErrConflict) {
		t.Fatal("withdrew twice", err)
	}
	after := allocationRows(t, fx, "org_asset_unit_periods", "unit_id", asset)
	if len(before) != 1 || len(after) != 1 || !after[0].same(before[0]) || len(allocationRows(t, fx, "org_asset_cost_centre_periods", "cost_centre_id", asset)) != 0 {
		t.Fatal("withdrawal did not restore the history", after)
	}
	if page := transferList(t, fx, s, asset, fa.TransferFilter{Limit: 10}); page.Transfers[0].StateAt(page.At) != fa.TransferCancelled || page.Transfers[0].CancelReason == "" {
		t.Fatal("withdrawn transfer left the list", page.Transfers)
	}
	// The chain is free again, and what applied cannot be withdrawn.
	applied, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: sul})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := transferUndo(t, fx, s, asset, applied.TransferID); !errors.Is(err, fa.ErrConflict) {
		t.Fatal("withdrew an applied transfer", err)
	}
}

func TestFleetTransferRefusals(t *testing.T) {
	fx, s, norte := assetTransferFixture(t)
	org := fx.scope.OrgID().String()
	sul, old, oldCentre := allocationUnit(t, fx, "SUL"), allocationUnit(t, fx, "OLD"), allocationCentre(t, fx, "CC-OLD")
	if err := allocationExec(t, fx, `UPDATE org_units SET state='ARCHIVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, old); err != nil {
		t.Fatal(err)
	}
	if err := allocationExec(t, fx, `UPDATE org_cost_centres SET state='ARCHIVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, oldCentre); err != nil {
		t.Fatal(err)
	}
	asset, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Active)
	draft, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Draft)
	disposed, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Disposed)
	early := allocationStart(t, fx, asset).Add(-time.Hour)
	for name, tc := range map[string]struct {
		in   fa.TransferCreateInput
		want error
	}{
		"archived unit":        {fa.TransferCreateInput{AssetID: asset, UnitID: old}, fleet.ErrInvalid},
		"unknown unit":         {fa.TransferCreateInput{AssetID: asset, UnitID: onboardingID(t)}, fleet.ErrInvalid},
		"archived cost centre": {fa.TransferCreateInput{AssetID: asset, UnitID: sul, CostCentreID: oldCentre}, fleet.ErrInvalid},
		"same place":           {fa.TransferCreateInput{AssetID: asset, UnitID: norte}, fleet.ErrInvalid},
		"before activation":    {fa.TransferCreateInput{AssetID: asset, UnitID: sul, EffectiveAt: &early}, fleet.ErrInvalid},
		"stale view":           {fa.TransferCreateInput{AssetID: asset, UnitID: sul, Expected: onboardingID(t)}, fa.ErrConflict},
		"draft":                {fa.TransferCreateInput{AssetID: draft, UnitID: sul}, fa.ErrConflict},
		"disposed":             {fa.TransferCreateInput{AssetID: disposed, UnitID: sul}, fa.ErrConflict},
	} {
		if _, _, err := transferDo(t, fx, s, tc.in); !errors.Is(err, tc.want) {
			t.Fatal(name, err)
		}
	}
	if rows := allocationRows(t, fx, "org_asset_unit_periods", "unit_id", asset); len(rows) != 1 || rows[0].to != nil {
		t.Fatal("a refused transfer changed the history", rows)
	}
	moved, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: sul})
	if err != nil {
		t.Fatal(err)
	}
	// The stored history refuses any other writer.
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT DELETE,TRUNCATE ON org_asset_transfers TO "+role); err != nil {
		t.Fatal(err)
	}
	allocationWant(t, "rewrite a transfer", allocationExec(t, fx, `UPDATE org_asset_transfers SET reason='Other reason' WHERE org_id=$1 AND id=$2`, org, moved.TransferID), "55000")
	allocationWant(t, "delete a transfer", maintenanceExec(t, fx, `DELETE FROM org_asset_transfers WHERE org_id=$1`, org), "55000")
	allocationWant(t, "truncate transfers", maintenanceExec(t, fx, `TRUNCATE org_asset_transfers`), "55000")
	allocationWant(t, "delete an applied period", allocationExec(t, fx, `DELETE FROM org_asset_unit_periods WHERE org_id=$1 AND asset_id=$2 AND valid_to IS NULL`, org, asset), "55000")
	allocationWant(t, "reopen an applied period", allocationExec(t, fx, `UPDATE org_asset_unit_periods SET valid_to=NULL WHERE org_id=$1 AND asset_id=$2 AND valid_to IS NOT NULL`, org, asset), "55000")
	var visible int
	if err := fx.f.Runtime.QueryRow(t.Context(), `SELECT count(*) FROM org_asset_transfers`).Scan(&visible); err != nil || visible != 0 {
		t.Fatal("transfers visible without an organization", visible, err)
	}
}

// B-BR-EMP-678: after a transfer the asset answers for its current unit, so
// the unit it left can be archived without freezing the asset, and an asset
// out of service does not come back into an archived unit.
func TestFleetTransferFreesTheUnitTheAssetLeft(t *testing.T) {
	fx, s, norte := assetTransferFixture(t)
	org := fx.scope.OrgID().String()
	sul, _ := allocationUnit(t, fx, "SUL"), allocationUnit(t, fx, "OESTE")
	asset, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Active)
	if _, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: sul}); err != nil {
		t.Fatal(err)
	}
	archive := func(unit string) {
		t.Helper()
		if err := allocationExec(t, fx, `UPDATE org_units SET state='ARCHIVED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, unit); err != nil {
			t.Fatal(err)
		}
	}
	archive(norte)
	view, err := s.ReadAsset(t.Context(), fx.scope, fleetActor(fx), fx.member, asset)
	if err != nil {
		t.Fatal(err)
	}
	revision := view.Revision
	for _, command := range []fleet.LifecycleCommand{fleet.Deactivate, fleet.Reactivate, fleet.Deactivate} {
		result, _, err := lifecycleWrite(t, fx, s, lifecycleCommand(t, lifecycleInputFor(t, fx, command, asset, revision)))
		if err != nil {
			t.Fatal(command, "after leaving an archived unit", err)
		}
		revision = result.Revision
	}
	archive(sul)
	if _, _, err := lifecycleWrite(t, fx, s, lifecycleCommand(t, lifecycleInputFor(t, fx, fleet.Reactivate, asset, revision))); err == nil {
		t.Fatal("asset came back into an archived unit")
	}
	if got := transferUnitNow(t, fx, s, asset); got != sul {
		t.Fatal("asset lost its last unit")
	}
}

// Two people moving the same asset from the same screen: one wins.
func TestFleetTransferConcurrentCommandsLeaveOne(t *testing.T) {
	fx, s, norte := assetTransferFixture(t)
	asset, _ := lifecycleAssetIn(t, fx, s, norte, fleet.Active)
	units := []string{allocationUnit(t, fx, "SUL"), allocationUnit(t, fx, "OESTE"), allocationUnit(t, fx, "LESTE"), allocationUnit(t, fx, "CENTRO")}
	errs := make([]error, len(units))
	var wait sync.WaitGroup
	for i, unit := range units {
		command, err := fa.NewTransferCreate(fa.TransferCreateInput{OperationID: onboardingID(t), AssetID: asset, UnitID: unit, Reason: "Synthetic race"})
		if err != nil {
			t.Fatal(err)
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, _, errs[i] = s.TransferAsset(t.Context(), fx.scope, fleetActor(fx), fx.member, command)
		}()
	}
	wait.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, fa.ErrConflict) {
			t.Fatal("concurrent transfer", err)
		}
	}
	if rows := allocationRows(t, fx, "org_asset_unit_periods", "unit_id", asset); won != 1 || len(rows) != 2 || rows[1].to != nil {
		t.Fatal("concurrent transfers", won, rows)
	}
}

// BR-FLEET-016/017: a transfer dated before a trip that is under way leaves
// the trip, and what it already recorded, in the unit where it started.
func TestFleetTransferLeavesATripUnderWayInItsUnit(t *testing.T) {
	x := tripClosureFixture(t)
	fx := x.legalFixtureState
	grantCostCentreTables(t, fx)
	s := reservationStore(t, fx)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON org_asset_transfers TO "+role+";GRANT UPDATE,DELETE ON org_asset_unit_periods,org_asset_cost_centre_periods TO "+role); err != nil {
		t.Fatal(err)
	}
	sul := allocationUnit(t, fx, "SUL")
	d, at := x.assignedDriver(t)
	trip := x.running(t, d, at, nil)
	asset := x.vehicle.AssetID
	stored := func() (unit string, readings string) {
		t.Helper()
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT unit_id::text,(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id)::text FROM org_meter_readings r WHERE r.org_id=t.org_id) FROM org_trips t WHERE t.org_id=$1 AND t.id=$2`, fx.scope.OrgID().String(), trip).Scan(&unit, &readings); err != nil {
			t.Fatal(err)
		}
		return unit, readings
	}
	unit, readings := stored()
	past := allocationStart(t, fx, asset).Add(time.Microsecond)
	if !past.Before(at) {
		t.Fatal("the transfer must be dated before the trip")
	}
	if _, _, err := transferDo(t, fx, s, fa.TransferCreateInput{AssetID: asset, UnitID: sul, EffectiveAt: &past}); err != nil {
		t.Fatal("transfer with a trip under way", err)
	}
	if u, r := stored(); unit != x.unit || u != unit || r != readings {
		t.Fatal("the transfer moved the trip or its reading", u)
	}
	supervisor := x.reviewerFor(t, "SUPERVISOR", "ORG", "")
	if _, _, err := x.close(fx.scope, supervisor, trip, 1, closureReason, closureMissing, onboardingID(t)); err != nil {
		t.Fatal("the trip could not end after the transfer", err)
	}
	if u, _ := stored(); u != unit || transferUnitNow(t, fx, s, asset) != sul {
		t.Fatal("trip or asset in the wrong unit after the trip", u)
	}
}
