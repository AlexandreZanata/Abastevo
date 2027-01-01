//go:build integration

package adapters_test

import "testing"

func TestDriverAdvanceProposalNeedsSeparateFinanceDecision(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := advanceHTTP(t)
	driver := incidentLogin(t, x.syncFixtureState.person, x.router)
	id := x.give(t, driver.employee, "10000")
	other := x.give(t, driver.employee, "7000")
	base := "/advances/" + id + "/"
	toll := x.cost(t, "EMPLOYEE", "2300", true)
	offer := x.settling(t, 1, toll, 1, "1700")
	read := func() map[string]any { return x.ask(t, driver, base+"mine/read", map[string]any{}, 200, "") }
	if v := read(); v["open_centavos"] != "10000" || len(v["costs"].([]any)) != 1 {
		t.Fatal(v)
	}
	x.ask(t, x.owner, base+"mine/read", map[string]any{}, 404, "NOT_FOUND")
	result := x.ask(t, driver, base+"mine/propose", offer, 200, "")
	if result["replayed"] != false || x.ask(t, driver, base+"mine/propose", offer, 200, "")["replayed"] != true {
		t.Fatal(result)
	}
	x.ask(t, driver, "/advances/"+other+"/mine/propose", x.settling(t, 1, toll, 1, "1000"), 409, "CONFLICT")
	check := func(state, balance string) {
		t.Helper()
		v := read()
		if v["open_centavos"] != balance || v["proposals"].([]any)[0].(map[string]any)["state"] != state {
			t.Fatal(v)
		}
	}
	check("PENDING", "10000")
	proposal := offer["operation_id"]
	settle := x.settling(t, 1, toll, 1, "1700")
	settle["proposal_id"] = proposal
	matrixAssign(t, x.deviceFixtureState, driver, "FINANCE", "ORG", "ACTIVE")
	x.ask(t, driver, base+"settle", settle, 409, "SELF_APPROVAL")
	decline := advanceCommand(t, 1, map[string]any{"proposal_id": proposal})
	x.ask(t, driver, base+"decline", decline, 409, "SELF_APPROVAL")
	settle["amount_centavos"] = "1600"
	x.ask(t, x.finance, base+"settle", settle, 409, "CONFLICT")
	settle["amount_centavos"] = "1700"
	x.ask(t, x.finance, base+"settle", settle, 200, "")
	x.ask(t, x.finance, base+"settle", settle, 200, "")
	check("ACCEPTED", "8300")
	x.ask(t, x.finance, base+"decline", decline, 409, "CONFLICT")
	x.ask(t, x.finance, base+"reverse", x.undoing(t, 2, settle["operation_id"].(string)), 200, "")
	check("REVERSED", "10000")
	offer = x.settling(t, 3, toll, 3, "2300")
	x.ask(t, driver, base+"mine/propose", offer, 200, "")
	decline = advanceCommand(t, 3, map[string]any{"proposal_id": offer["operation_id"]})
	x.ask(t, x.finance, base+"decline", decline, 200, "")
	check("DECLINED", "10000")
}
