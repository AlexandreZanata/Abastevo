//go:build integration

package adapters_test

import "testing"

// B-BR-FIS-011. An administrator with an active finance delegation has
// ledger access but cannot use a delegated right to inspect or settle cash.
func TestFiscalCashRequiresOwnFinanceAuthority(t *testing.T) {
	x := delegationHTTP(t)
	admin := x.person(t, "ADMIN", "ORG")
	type body = map[string]any
	entry := onboardingID(t)
	x.ask(t, x.owner, fiscalPost, body{
		"schema_version": 1, "operation_id": entry, "kind": "SERVICE", "amount_centavos": 100,
	}, 200, "", "")
	grant := x.give(t, x.owner, admin, body{"role": "FINANCE"})
	if x.state(t, x.owner, grant) != "ACTIVE" {
		t.Fatal("finance delegation must be active")
	}
	x.ask(t, admin, "/fiscal/overview/read", body{}, 200, "", "")
	history := body{"entry_id": entry}
	command := body{
		"schema_version": 1, "operation_id": onboardingID(t), "kind": "SETTLE",
		"entry_id": entry, "revision": 1, "reference": "SYNTHETIC-3401",
		"method": "PIX", "amount_centavos": 100,
	}
	for _, tc := range []struct {
		path    string
		request body
	}{
		{fiscalCashRead, body{"month": "2027-01"}},
		{fiscalCashHistory, history},
		{fiscalCashRecord, command},
		{fiscalTerms, history},
		{fiscalAgenda, body{"period": "UNDATED"}},
		{accountantAgeing, body{}},
		{fiscalSchedule, body{"schema_version": 1, "operation_id": onboardingID(t), "entry_id": entry, "revision": 1, "schedule_revision": 0, "installments": []body{{"due_date": "2029-10-12", "amount_centavos": 100}}}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			x.ask(t, admin, tc.path, tc.request, 403, "FORBIDDEN", "fin.payment.record")
		})
	}
	before := x.ask(t, x.owner, fiscalCashHistory, history, 200, "", "")
	if before["item"].(body)["revision"] != float64(1) || len(before["events"].([]any)) != 0 {
		t.Fatal("delegated request changed the owner's receivable")
	}
	// A direct role permits the same command. Removing it must also block
	// replay of the receipt, even while the delegation remains active.
	matrixAssign(t, x.deviceFixtureState, admin, "FINANCE", "ORG", "ACTIVE")
	if x.ask(t, admin, fiscalCashRecord, command, 200, "", "")["replayed"] != false {
		t.Fatal("denied request retained a cash receipt")
	}
	matrixAssign(t, x.deviceFixtureState, admin, "ADMIN", "ORG", "ACTIVE")
	if x.state(t, x.owner, grant) != "ACTIVE" {
		t.Fatal("finance delegation ended during the direct role change")
	}
	x.ask(t, admin, fiscalCashRecord, command, 403, "FORBIDDEN", "fin.payment.record")
	after := x.ask(t, x.owner, fiscalCashHistory, history, 200, "", "")
	if after["item"].(body)["state"] != "SETTLED" || len(after["events"].([]any)) != 1 {
		t.Fatal("expected exactly one direct settlement")
	}
}
