//go:build integration

package adapters_test

import (
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
)

// BR-IDN-028. A driver leaves with a truck, a trip under way, a delegation and
// three records that the company sent back. The exit names each one and closes
// none of them.
func TestOffboardingListsTheWorkOfThePerson(t *testing.T) {
	x := delegationHTTP(t)
	d := x.syncFixtureState
	trips := tripFixtureOn(t, x.selfIntakeState)
	x.vehicle = trips.vehicle
	send := func(op protocol.Operation) string {
		t.Helper()
		if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
			t.Fatal("fixture operation", op.Snapshot().Type, ack.Result(), ack.Code())
		}
		return op.Snapshot().Entity.ID
	}
	at := trips.declaredNow(t)
	submit := func(trip string, minute int) {
		t.Helper()
		send(trips.operation(t, d, tripapp.SubmitOperationType, trip, at.Add(time.Duration(minute)*time.Minute), map[string]any{}, func(raw, _ map[string]any) {
			raw["entity"] = map[string]any{"type": tripapp.ReviewEntityType, "id": trip, "expected_revision": 1}
		}))
	}
	finished := func(minute int) string {
		t.Helper()
		start := trips.startOp(t, d, at.Add(time.Duration(minute)*time.Minute), absentReading)
		send(start)
		trip := tripOf(start)
		send(trips.finishOp(t, d, trip, at.Add(time.Duration(minute+30)*time.Minute), absentReading))
		submit(trip, minute+31)
		return trip
	}
	fuel := func(reading string) string {
		t.Helper()
		return send(x.op(t, d, x.declaredNow(t), func(_, p map[string]any) { p["reading"].(map[string]any)["value"] = reading }))
	}
	cost := func() string { t.Helper(); return send(x.directOp(t, d, x.declaredNow(t), nil)) }
	trip, corrected := finished(0), finished(60)
	fueling, cancelled, expense, again := fuel("184330000"), fuel("184340000"), cost(), cost()
	open := trips.startOp(t, d, at.Add(2*time.Hour), absentReading)
	send(open)
	back := func(path string, decisions ...string) {
		t.Helper()
		for i, kind := range decisions {
			body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": i + 1, "decision": kind}
			if kind != "OPEN" && kind != "APPROVE" {
				body["reason"] = "Conferir o valor sintético"
			}
			x.ask(t, x.owner, path+"/review/decide", body, 200, "", "")
		}
	}
	for _, id := range []string{trip, corrected} {
		back("/trips/"+id, "RETURN")
	}
	for _, path := range []string{"/fuelings/" + fueling, "/fuelings/" + cancelled, "/expenses/" + expense, "/expenses/" + again} {
		back(path, "OPEN", "RETURN")
	}
	// The author has already answered one return of each kind.
	submit(corrected, 100)
	send(syncHTTPOperation(t, x.deviceFixtureState, d.source.EnrollmentID, func(raw map[string]any) {
		raw["type"], raw["occurred_at"], raw["payload"] = "fueling.cancel", time.Now().UTC().Format(time.RFC3339Nano), map[string]any{"reason": ""}
		raw["entity"] = map[string]any{"type": "fueling", "id": cancelled, "expected_revision": 1}
	}))
	x.ask(t, incidentLogin(t, d.person, x.router), "/expenses/"+again+"/mine/resubmit", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "category": "PARKING", "payer": "EMPLOYEE", "paid_centavos": "980", "company_centavos": "800"}, 200, "", "")
	driver := matrixPerson{member: d.source.MembershipID}
	x.end(t, x.ana, x.give(t, x.ana, driver, nil))
	lent := x.give(t, x.ana, driver, nil)
	other := x.give(t, x.ana, x.joao, nil)

	base := "/memberships/" + driver.member
	view := x.ask(t, x.owner, base+"/offboarding/read", map[string]any{}, 200, "", "")
	keys := []string{}
	for _, item := range view["items"].([]any) {
		v := item.(map[string]any)
		if v["source_revision"] != float64(1) {
			t.Error("revision", v)
		}
		keys = append(keys, v["key"].(string))
	}
	want := []string{"ASSET:" + x.vehicle.AssetID, "DELEGATION:" + lent, "EXPENSE_RETURNED:" + expense, "FUELING_RETURNED:" + fueling, "TRIP:" + tripOf(open), "TRIP_RETURNED:" + trip}
	if !slices.Equal(keys, want) {
		t.Fatalf("work of the person\n got %v\nwant %v", keys, want)
	}
	// Who lends a role also leaves it behind.
	given := x.ask(t, x.owner, "/memberships/"+x.ana.member+"/offboarding/read", map[string]any{}, 200, "", "")["items"].([]any)
	if len(given) != 2 || !slices.ContainsFunc(given, func(v any) bool { return v.(map[string]any)["key"] == "DELEGATION:"+other }) {
		t.Fatal("delegations given", given)
	}
	facts := func() string {
		t.Helper()
		var v string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT concat_ws(' ',(SELECT string_agg(a.id::text||a.end_cause||coalesce(a.valid_to::text,'-'),',' ORDER BY a.id) FROM org_asset_assignments a WHERE a.org_id=$1),
 (SELECT string_agg(g.id::text||g.revision,',' ORDER BY g.id) FROM org_delegations g WHERE g.org_id=$1),(SELECT string_agg(r.id::text||r.state,',' ORDER BY r.id) FROM org_trips r WHERE r.org_id=$1),
 (SELECT count(*) FROM org_fueling_review_entries WHERE org_id=$1),(SELECT count(*) FROM org_expense_review_entries WHERE org_id=$1),(SELECT count(*) FROM org_trip_review_entries WHERE org_id=$1))`, x.org).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := facts()
	end := func(flags []string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": view["revision"], "employee_revision": view["employee_revision"], "reason": "Saída sintética",
			"handover_digest": view["handover_digest"], "flags": flags, "terminate_employee": false}
	}
	for i := range keys {
		x.ask(t, x.owner, base+"/offboarding/complete", end(slices.Delete(slices.Clone(keys), i, i+1)), 409, "OPEN_RESPONSIBILITIES", "")
	}
	result := x.ask(t, x.owner, base+"/offboarding/complete", end(keys), 200, "", "")
	if result["state"] != "ENDED" || result["handover_state"] != "PENDING_MANAGER" || len(result["items"].([]any)) != len(keys) {
		t.Fatal("exit", result)
	}
	if after := facts(); after != before {
		t.Fatalf("the exit changed the work\nbefore %s\nafter  %s", before, after)
	}
}
