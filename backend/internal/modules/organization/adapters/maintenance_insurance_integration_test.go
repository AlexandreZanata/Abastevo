//go:build integration

package adapters_test

import (
	"fmt"
	"testing"
)

// BR-MAINT-041/042: a claim is a dated incident record, not a cost.
func TestInsuranceClaimsNeedCoverageAndAnOpenIncident(t *testing.T) {
	x := payableHTTP(t)
	incident := x.records(t)["report"]
	day := x.value(t, "SELECT (occurred_at AT TIME ZONE entry_zone)::date::text FROM org_incident_reports WHERE org_id=$1 AND id=$2", incident)
	const path = "/maintenance/plans/"
	save := func(b map[string]any, status int, reason string) map[string]any {
		t.Helper()
		return x.ask(t, x.owner, path+"save", b, status, reason)
	}
	policy := func(from, to string, assets ...string) map[string]any {
		return advanceCommand(t, 0, map[string]any{"action": "INSURANCE_SAVE", "insurer_name": "Synthetic", "policy_number": "Synthetic 1", "valid_from": from, "expiry_day": to, "asset_ids": assets})
	}
	costs := x.costs(t)
	save(advanceCommand(t, 0, map[string]any{"action": "ENABLE_INSURANCE"}), 200, "")
	save(policy(day, daysAgo(7), x.vehicle.AssetID), 422, "VALIDATION_FAILED")
	save(policy(day, daysAgo(-3)), 422, "VALIDATION_FAILED")
	expired := save(policy(daysAgo(6), daysAgo(3), x.vehicle.AssetID), 200, "")["result"].(map[string]any)["policy_id"]
	id := save(policy(daysAgo(6), daysAgo(-3), x.vehicle.AssetID), 200, "")["result"].(map[string]any)["policy_id"]
	claim := func(p any, state, opened, settled string) map[string]any {
		return advanceCommand(t, 0, map[string]any{"action": "INSURANCE_CLAIM", "policy_id": p, "claim_state": state, "incident_report_id": incident, "insurance_claim": map[string]any{"claim_number": "Synthetic 9", "opened_on": opened, "settled_on": settled}})
	}
	save(claim(expired, "OPEN", day, ""), 422, "VALIDATION_FAILED")
	save(claim(id, "OPEN", daysAgo(3), ""), 422, "VALIDATION_FAILED")
	save(claim(id, "SETTLED", day, day), 409, "CONFLICT")
	save(advanceCommand(t, 0, map[string]any{"action": "INSURANCE_CLAIM", "policy_id": id, "claim_state": "OPEN"}), 422, "VALIDATION_FAILED")
	open := claim(id, "OPEN", day, "")
	save(open, 200, "")
	if save(open, 200, "")["replayed"] != true {
		t.Fatal("open replay")
	}
	save(claim(id, "OPEN", day, ""), 409, "CONFLICT")
	save(claim(id, "SETTLED", day, daysAgo(3)), 422, "VALIDATION_FAILED")
	save(claim(id, "SETTLED", day, ""), 422, "VALIDATION_FAILED")
	ch := make(chan int, 2)
	for _, state := range []string{"SETTLED", "DENIED"} {
		body := claim(id, state, day, day)
		go func() { ch <- matrixCallStatus(t, x.deviceFixtureState, x.router, x.owner, x.base+path+"save", body) }()
	}
	if got := fmt.Sprint(<-ch, <-ch); got != "200 409" && got != "409 200" {
		t.Fatal("competing decisions", got)
	}
	for _, details := range []bool{false, true} {
		list := x.ask(t, x.owner, path+"list", map[string]any{"insurance": true, "include_claims": details}, 200, "")
		policies := list["policies"].([]any)
		if len(policies) != 3 {
			t.Fatal("missing policies", policies)
		}
		found := false
		for _, item := range policies {
			p := item.(map[string]any)
			if !details && p["incidents"] != nil {
				t.Fatal("incident disclosed", p)
			}
			if p["policy_id"] != id {
				continue
			}
			found = true
			if p["state"] != "DUE" {
				t.Fatal("expiry", p)
			}
			if details {
				r := p["incidents"].([]any)[0].(map[string]any)
				if r["incident_report_id"] != incident || r["claim_state"] == "OPEN" || r["insurance_claim"].(map[string]any)["settled_on"] != day {
					t.Fatal("claim", r)
				}
			}
		}
		if !found {
			t.Fatal("current policy not listed")
		}
	}
	if x.costs(t) != costs {
		t.Fatal("insurance created a cost")
	}
}
