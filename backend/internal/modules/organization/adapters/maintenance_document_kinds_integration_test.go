//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
)

// BR-MAINT-039: an expiry is a warning unless the organization expressly
// marks that document kind as blocking. A renewal and a retirement both
// release the restriction without erasing the earlier record.
func TestMaintenanceDocumentKindPolicy(t *testing.T) {
	x := payableHTTP(t)
	const path = "/maintenance/plans/"
	save := func(b map[string]any, status int, reason string) map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"save", b, status, reason)
	}
	policy := func(days, revision int, block bool) map[string]any {
		return advanceCommand(t, revision, map[string]any{"action": "CONFIGURE_DOCUMENT_KIND", "item_kind": "INSPECTION", "lead_days": days, "blocking": block})
	}
	record := func(days int) map[string]any {
		return advanceCommand(t, 0, map[string]any{"action": "COMPLIANCE_UPSERT", "subject_kind": "ASSET", "subject_id": x.vehicle.AssetID, "item_kind": "INSPECTION", "expiry_day": daysAgo(days)})
	}
	available := func(want string) {
		t.Helper()
		data := x.ask(t, x.owner, "/fleet/assets/"+x.vehicle.AssetID+"/availability/read", map[string]any{}, 200, "")
		if err := x.schemas["EnterpriseFleetAvailability"].Value.VisitJSON(data); err != nil {
			t.Fatal(err)
		}
		if data["availability"] != want {
			t.Fatal("availability", data, want)
		}
		if want == "BLOCKED" && data["causes"].([]any)[0].(map[string]any)["kind"] != "BLOCK" {
			t.Fatal("document not an asset block", data)
		}
	}
	current := func() map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"list", map[string]any{"document_kinds": true}, 200, "")["document_kinds"].([]any)[0].(map[string]any)
	}
	id := save(record(1), 200, "")["result"].(map[string]any)["compliance_item_id"]
	available("AVAILABLE")
	matrixCall(t, x.deviceFixtureState, x.router, x.finance, x.base+path+"save", policy(5, 0, true), 403, "FORBIDDEN", "maint.plan.manage", nil)
	save(policy(181, 0, true), 422, "VALIDATION_FAILED")
	save(policy(0, 0, true), 422, "VALIDATION_FAILED")
	first := policy(12, 0, true)
	save(first, 200, "")
	if save(first, 200, "")["replayed"] != true {
		t.Fatal("kind policy replay")
	}
	if k := current(); k["lead_days"] != float64(12) || k["revision"] != float64(1) || k["blocking"] != true || k["enabled"] != true {
		t.Fatal("kind", k)
	}
	available("BLOCKED")
	save(policy(10, 0, false), 409, "CONFLICT")
	available("BLOCKED")
	save(policy(8, 1, false), 200, "")
	available("AVAILABLE")
	save(policy(8, 2, true), 200, "")
	available("BLOCKED")
	today := save(record(0), 200, "")["result"].(map[string]any)
	if today["state"] != "DUE" {
		t.Fatal("deadline counted as overdue", today)
	}
	available("AVAILABLE")
	renewal := save(record(-10), 200, "")["result"].(map[string]any)
	if renewal["state"] != "UPCOMING" {
		t.Fatal("window ignored", renewal)
	}
	save(policy(15, 3, true), 200, "")
	items := x.ask(t, x.owner, path+"list", map[string]any{}, 200, "")["compliance"].([]any)
	found := false
	for _, it := range items {
		row := it.(map[string]any)
		if row["id"] == renewal["compliance_item_id"] {
			found = true
			if row["state"] != "DUE" || row["lead_days"] != float64(15) {
				t.Fatal("existing record did not follow the new window", row)
			}
		}
	}
	if !found {
		t.Fatal("missing renewal")
	}
	for _, item := range []any{renewal["compliance_item_id"], today["compliance_item_id"]} {
		save(advanceCommand(t, 1, map[string]any{"action": "COMPLIANCE_SKIP", "compliance_item_id": item, "reason": "Synthetic correction"}), 200, "")
	}
	available("BLOCKED")
	retire := advanceCommand(t, 4, map[string]any{"action": "RETIRE_DOCUMENT_KIND", "item_kind": "INSPECTION"})
	save(retire, 200, "")
	if k := current(); k["enabled"] != false || k["blocking"] != false || k["revision"] != float64(5) {
		t.Fatal("retirement", k)
	}
	available("AVAILABLE")
	save(record(-60), 409, "CONTROL_DISABLED")
	if got := x.value(t, "SELECT count(*)::text FROM org_compliance_items WHERE org_id=$1 AND id=$2", id); got != "1" {
		t.Fatal("earlier registration deleted", got)
	}
	ch := make(chan int, 2)
	for _, days := range []int{10, 15} {
		body := policy(days, 5, false)
		go func() { ch <- matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, x.base+path+"save", body) }()
	}
	if got := fmt.Sprint(<-ch, <-ch); got != "200 409" && got != "409 200" {
		t.Fatal("competing edits", got)
	}
}
