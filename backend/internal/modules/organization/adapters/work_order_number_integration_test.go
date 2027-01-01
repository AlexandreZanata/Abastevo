//go:build integration

package adapters_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// BR-MAINT-018: each company counts its own work orders, one by one, also when
// two people open an order at the same time. An order is corrective or
// preventive.
func TestEachCompanyCountsItsOwnWorkOrders(t *testing.T) {
	x := payableHTTP(t)
	create := func(at payableState, kind string, status int, code string) any {
		t.Helper()
		got, _ := at.ask(t, at.owner, "/maintenance/work-orders/save", advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": at.vehicle.AssetID, "kind": kind, "description": "Synthetic repair"}), status, code)["result"].(map[string]any)
		return got["number"]
	}
	create(x, "INSPECTION", 422, "VALIDATION_FAILED")
	if first, second := create(x, "CORRECTIVE", 200, ""), create(x, "PREVENTIVE", 200, ""); first != float64(1) || second != float64(2) {
		t.Fatal("first numbers", first, second)
	}
	other := x.otherCompany(t)
	other.vehicle.AssetID = matrixAssignableAsset(t, other.deviceFixtureState, x.router, other.owner)
	if first := create(other, "CORRECTIVE", 200, ""); first != float64(1) {
		t.Fatal("another company took the count of this one", first)
	}
	// The second order waits for the first one and takes the next number.
	begin := func() pgx.Tx {
		tx, err := x.f.Admin.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true)`, x.org); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	store := func(tx pgx.Tx, id string) (number int, err error) {
		err = tx.QueryRow(t.Context(), `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','REQUESTED',$4) RETURNING number`, x.org, id, x.vehicle.AssetID, x.owner.member).Scan(&number)
		return number, err
	}
	first, second, later := begin(), begin(), onboardingID(t)
	if n, err := store(first, onboardingID(t)); err != nil || n != 3 {
		t.Fatal("third order", n, err)
	}
	type stored struct {
		number int
		err    error
	}
	waiting := make(chan stored, 1)
	go func() {
		n, err := store(second, later)
		waiting <- stored{n, err}
	}()
	select {
	case got := <-waiting:
		t.Fatal("two orders took their numbers at once", got)
	case <-time.After(300 * time.Millisecond):
	}
	if err := first.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := <-waiting; got.err != nil || got.number != 4 || second.Commit(t.Context()) != nil {
		t.Fatal("fourth order", got)
	}
	// An older order keeps its number, and the next one follows it.
	plantRow(t, x.f, `UPDATE org_work_orders SET number=57,kind='INSPECTION',revision=revision+1 WHERE org_id=$1 AND number=4`, x.org)
	if next := create(x, "CORRECTIVE", 200, ""); next != float64(58) {
		t.Fatal("number after an older order", next)
	}
	if err := supplierAdminExec(t, x.f.Admin, x.org, `UPDATE org_work_orders SET number=1,revision=revision+1 WHERE org_id=$1 AND number=2`, x.org); err == nil || !strings.Contains(err.Error(), "org_work_orders_number") {
		t.Fatal("two orders with one number", err)
	}
}
