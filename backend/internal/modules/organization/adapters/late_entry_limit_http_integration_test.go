//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
	"time"

	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// B-BR-EMP-743: the company decides about a fueling that waited in the review
// of late work after it changed the limit. The limit of the receipt decides,
// on both sides, and what the company chose since then does not.
func TestHeldFuelingKeepsTheLateLimitOfItsReceipt(t *testing.T) {
	const day = 24 * time.Hour
	x := heldCostHTTP(t)
	d, org := x.syncFixtureState, x.scope.OrgID().String()
	fuelingRightsSince(t, x.f, org, 60*day)
	x.f.GrantLateIntake(t)
	if err := lateEndMembership(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	limit := func(days int) {
		t.Helper()
		if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_finding_settings(org_id,late_entry_days) VALUES($1,$2) ON CONFLICT(org_id) DO UPDATE SET late_entry_days=$2`, org, days); err != nil {
			t.Fatal(err)
		}
	}
	quantity := 100
	held := func() protocol.Operation {
		t.Helper()
		quantity++
		op := x.op(t, d, x.declaredNow(t).Add(-3*day), func(e, p map[string]any) {
			missing("Synthetic paper note")(e, p)
			p["quantity"], p["paid_total"], p["unit_price"] = fmt.Sprint(quantity*1000), fmt.Sprint(quantity), nil
		})
		if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.AcceptedForReview || ack.Code() != syncapp.LateHeldCode {
			t.Fatal("held fueling", ack.Result(), ack.Code())
		}
		return op
	}
	late := func(op protocol.Operation) bool {
		t.Helper()
		var item string
		var warned bool
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT review_item_id::text FROM org_sync_acknowledgements WHERE org_id=$1 AND operation_id=$2`, org, op.ID()).Scan(&item); err != nil {
			t.Fatal(err)
		}
		x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "ACCEPT", ""), 200, "")
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM org_fueling_warnings w JOIN org_fuelings f ON (f.org_id,f.id)=(w.org_id,w.fueling_id) WHERE f.org_id=$1 AND f.operation_id=$2 AND w.code='LATE_ENTRY')`, org, op.ID()).Scan(&warned); err != nil {
			t.Fatal(err)
		}
		return warned
	}

	// Three days late: inside the seven days of a company without settings,
	// then outside one day, then inside thirty.
	first := held()
	limit(1)
	second := held()
	limit(30)
	third := held()
	// A setting saved with the same days ends no limit.
	limit(30)
	limit(0)
	for _, c := range []struct {
		when string
		op   protocol.Operation
		want bool
	}{{"without settings", first, false}, {"limit of one day", second, true}, {"limit of thirty days", third, false}} {
		if late(c.op) != c.want {
			t.Error(c.when, "warning", !c.want)
		}
	}
	var past string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT string_agg(p->>'days',' ' ORDER BY n) FROM org_finding_settings,jsonb_array_elements(late_entry_past) WITH ORDINALITY i(p,n) WHERE org_id=$1`, org).Scan(&past); err != nil || past != "7 1 30" {
		t.Fatal("limits that ended", past, err)
	}
}
