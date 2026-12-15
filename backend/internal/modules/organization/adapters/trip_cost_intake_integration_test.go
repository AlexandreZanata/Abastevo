//go:build integration

package adapters_test

import (
	"bytes"
	"sync"
	"testing"

	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	fuelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters"
	syncpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/adapters"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	trippg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

func TestExplicitTripCostLinksAndOrphanReceipts(t *testing.T) {
	ctx := t.Context()
	x := expenseFixture(t)
	d := x.syncFixtureState
	trips := tripFixtureOn(t, x.selfIntakeState)
	otherVehicle := x.vehicle
	// One organization, two different active vehicles.
	x.vehicle = trips.vehicle
	role := pgx.Identifier{x.f.RuntimeRole}.Sanitize()
	if _, err := x.f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_trip_cost_links,org_trip_orphan_costs TO "+role); err != nil {
		t.Fatal(err)
	}
	links := trippg.CostLinks{Store: trips.store}
	var err error
	x.direct, err = expensepg.NewIntakeHandler(x.expenseAuthority, x.meters, x.expenses, links)
	if err != nil {
		t.Fatal(err)
	}
	x.fueling, err = fuelpg.NewIntakeHandler(x.authority, x.meters, x.store, x.expenses, links)
	if err != nil {
		t.Fatal(err)
	}
	config := expenseIntakeConfig(d)
	config.Pool = x.f.RuntimePool(t, 2)
	for _, kind := range []string{"expense.submit", "fueling.submit"} {
		config.NoAsyncPlans[syncapp.OperationKey{Type: kind, Schema: 1}][protocol.AcceptedForReview] = syncapp.AtomicReview
	}
	x.directs = syncpg.NewStore(config)
	x.fuelings = x.directs
	start := trips.startOp(t, d, trips.declaredNow(t), nil)
	ack, err := trips.process(t, d, start)
	trips.accepted(t, start, ack, err, 1, 1)
	trip := tripOf(start)
	ref := func(id string) func(map[string]any, map[string]any) {
		return func(raw, p map[string]any) {
			raw["soft_references"] = []any{map[string]any{"type": "trip", "id": id}}
			if reading, ok := p["reading"].(map[string]any); ok {
				reading["value"] = "184330000"
			}
		}
	}
	operations := func(asset string) int {
		t.Helper()
		var count int
		if err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT (org_asset_current_usage($1,$2)->>'operations')::bigint`, x.scope.OrgID().String(), asset).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		return count
	}
	before, otherBefore := operations(x.vehicle.AssetID), operations(otherVehicle.AssetID)
	for _, kind := range []string{"fueling", "expense"} {
		makeCost, apply := x.op, x.process
		if kind == "expense" {
			makeCost, apply = x.directOp, x.processDirect
		}
		for _, linked := range []bool{true, false} {
			target, want := trip, protocol.Accepted
			if !linked {
				target, want = onboardingID(t), protocol.AcceptedForReview
			}
			op := makeCost(t, d, x.declaredNow(t), ref(target))
			var acks [2]protocol.Acknowledgement
			var errs [2]error
			var wg sync.WaitGroup
			for i := range acks {
				wg.Add(1)
				go func() { defer wg.Done(); acks[i], errs[i] = apply(t, d, op) }()
			}
			wg.Wait()
			for i, a := range acks {
				if errs[i] != nil || a.Result() != want || !bytes.Equal(a.CanonicalBytes(), acks[0].CanonicalBytes()) {
					t.Fatalf("%s linked=%v result=%s code=%s err=%v", kind, linked, a.Result(), a.Code(), errs[i])
				}
				if !linked && (a.Code() != "ORPHAN_REFERENCE" || a.Snapshot().ReviewItemID == "") {
					t.Fatal("missing orphan proof")
				}
			}
			var costs, stored, held, readings int
			if err := x.f.Admin.QueryRow(ctx, `SELECT
    (SELECT count(*) FROM org_expenses WHERE org_id=$1 AND operation_id=$2),
    (SELECT count(*) FROM org_trip_cost_links WHERE org_id=$1 AND operation_id=$2 AND trip_id=$3),
    (SELECT count(*) FROM org_trip_orphan_costs WHERE org_id=$1 AND operation_id=$2),
    (SELECT count(*) FROM org_fuelings WHERE org_id=$1 AND operation_id=$2)`, x.scope.OrgID().String(), op.ID(), trip).Scan(&costs, &stored, &held, &readings); err != nil {
				t.Fatal(err)
			}
			if linked && (costs != 1 || stored != 1 || held != 0 || kind == "fueling" && readings != 1) || !linked && (costs != 0 || stored != 0 || held != 1 || readings != 0) {
				t.Fatal("invalid cost or orphan effect")
			}
		}
	}

	// Even the owner cannot apply an unrelated vehicle's cost to this trip.
	x.vehicle = otherVehicle
	wrong := x.directOp(t, d, x.declaredNow(t), ref(trip))
	orphan, err := x.processDirect(t, d, wrong)
	if err != nil || orphan.Code() != "ORPHAN_REFERENCE" || orphan.Result() != protocol.AcceptedForReview {
		t.Fatal("incompatible vehicle escaped review", err)
	}
	if c := x.directCount(t, wrong); c.expenses != 0 || c.receipts != 1 || c.audits != 1 {
		t.Fatal("orphan cost changed financial facts")
	}
	// One applied fueling and two retained costs, despite duplicate sends.
	// A linked expense remains a historical association. The unrelated
	// vehicle has only its own single held operation.
	if operations(trips.vehicle.AssetID) != before+3 || operations(otherVehicle.AssetID) != otherBefore+1 {
		t.Fatal("inconsistent asset usage after retained trip costs")
	}
	var visible int
	if err := x.f.Runtime.QueryRow(ctx, `SELECT (SELECT count(*) FROM org_trip_cost_links)+(SELECT count(*) FROM org_trip_orphan_costs)`).Scan(&visible); err != nil || visible != 0 {
		t.Fatal("unscoped runtime saw a cost link", err)
	}
	if _, err := x.f.Admin.Exec(ctx, `DELETE FROM org_trip_cost_links WHERE org_id=$1`, x.scope.OrgID().String()); err == nil {
		t.Fatal("trip cost links are mutable")
	}
}
