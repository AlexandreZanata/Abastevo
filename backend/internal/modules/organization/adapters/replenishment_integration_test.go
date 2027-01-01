//go:build integration

package adapters_test

import (
	"errors"
	"sync"
	"testing"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

func TestReplenishmentOnlyCountsDispensesInOneAuthorizedTank(t *testing.T) {
	x := payableHTTP(t)
	const path = "/stock/movements/list"
	tank := x.ask(t, x.owner, "/stock/tanks/save", advanceCommand(t, 0, map[string]any{"name": "Synthetic tank", "product": "DIESEL_S10", "unit": "L", "capacity_milli": 5000000}), 200, "")["tank"].(map[string]any)["id"].(string)
	req := map[string]any{"tank_id": tank, "replenishment_only": true}
	operations := matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, operations, "OPERATIONS_STAFF", "ORG", "ACTIVE")
	matrixCall(t, x.deviceFixtureState, x.router, operations, x.base+path, req, 403, "FORBIDDEN", "stock.tank.manage", nil)
	x.ask(t, x.owner, path, map[string]any{"tank_id": onboardingID(t), "replenishment_only": true}, 404, "NOT_FOUND")
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	// Use a different company's actual transaction scope with known IDs.
	// Even a service bug passing both original IDs must be stopped by RLS.
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, other.scope, func(tx pgx.Tx) error {
		_, err := intelligence.New(tx).ReplenishmentBasis(t.Context(), intelligence.ReplenishmentBasisParams{OrgID: x.org, TankID: tank})
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Error("foreign scope could inspect stock", err)
		}
		return err
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unexpected stock isolation outcome", err)
	}
	read := func() (balance, dispensed float64) {
		response := x.ask(t, x.owner, path, req, 200, "")
		if _, exists := response["movements"]; exists {
			t.Error("returned unnecessary ledger")
		}
		row := response["replenishment"].(map[string]any)
		if row["tank_id"] != tank || row["unit"] != "L" || row["days"] != float64(1) || row["capacity_milli"] != float64(5000000) {
			t.Error("wrong basis")
		}
		return row["balance_milli"].(float64), row["dispensed_milli"].(float64)
	}
	record := func(fields map[string]any) {
		cmd := advanceCommand(t, 0, fields)
		cmd["tank_id"], cmd["product"] = tank, "DIESEL_S10"
		x.ask(t, x.owner, "/stock/movements/record", cmd, 200, "")
	}
	if b, d := read(); b != 0 || d != 0 {
		t.Fatal("new tank")
	}
	record(map[string]any{"kind": "RECEIPT", "quantity_milli": 100000, "amount_centavos": 60000})
	record(map[string]any{"kind": "ADJUST", "delta_milli": -1000, "reason": "Synthetic correction"})
	var group sync.WaitGroup
	group.Go(func() {
		record(map[string]any{"kind": "DISPENSE", "quantity_milli": 1000, "asset_id": x.vehicle.AssetID, "fill": "FULL"})
	})
	if b, d := read(); b+d != 99000 {
		t.Errorf("inconsistent balance %v and dispenses %v across stock change", b, d)
	}
	group.Wait()
	if b, d := read(); b != 98000 || d != 1000 {
		t.Fatal("inconsistent forecast", b, d)
	}
	if _, exists := x.ask(t, x.owner, path, map[string]any{"tank_id": tank}, 200, "")["replenishment"]; exists {
		t.Fatal("unexpected forecast by default")
	}
	// Seed historical receipt/dispense pairs through the scoped runtime role.
	// They preserve the current tank balance. The oldest pair falls outside
	// 720 hours and the other 200 put the initial dispense beyond page one.
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		n, err := tx.Exec(t.Context(), `INSERT INTO org_fuel_tank_movements
			(org_id,id,operation_id,tank_id,kind,product,unit,delta_quantity_milli,amount_centavos,
			 pool_quantity_after_milli,pool_value_after_centavos,asset_id,author_membership_id,occurred_at)
			SELECT m.org_id,gen_random_uuid(),gen_random_uuid(),m.tank_id,a.kind,m.product,m.unit,a.delta,60,
			       m.pool_quantity_after_milli + greatest(a.delta,0),
			       m.pool_value_after_centavos + CASE WHEN a.delta>0 THEN 60 ELSE 0 END,
			       CASE WHEN a.delta<0 THEN m.asset_id END,m.author_membership_id,
			       statement_timestamp() - CASE WHEN i=0 THEN interval '721 hours' ELSE interval '2 hours' END +
			           (i*2+a.step)*interval '1 second'
			FROM org_fuel_tank_movements m CROSS JOIN generate_series(0,200) AS s(i)
			CROSS JOIN (VALUES ('RECEIPT',100,0), ('DISPENSE',-100,1)) AS a(kind,delta,step)
			WHERE m.org_id=$1 AND m.tank_id=$2 AND m.kind='DISPENSE'
			ORDER BY i,a.step`, x.org, tank)
		if err == nil && n.RowsAffected() != 402 {
			t.Error("incomplete synthetic history")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if b, d := read(); b != 98000 || d != 21000 {
		t.Fatalf("the history page truncated withdrawals or included old usage: balance %v, dispensed %v", b, d)
	}
	t.Log("201 eligible withdrawals across the history boundary")
}
