package apicontract

import (
	"fmt"
	"maps"
	"testing"
)

// B-BR-FIS-281 and 282. The company form can submit a single allocation
// command or close an account without cash. These shapes must stay disjoint
// from one another and from the existing single-payment commands.
func TestFiscalSettlementContracts(t *testing.T) {
	doc := loadSpec(t)
	type obj = map[string]any
	check := func(name string, valid bool, body obj) {
		t.Helper()
		schema := doc.Components.Schemas["EnterpriseFiscalCash"+name]
		if schema == nil || schema.Value == nil {
			t.Fatal("missing cash schema", name)
		}
		if (schema.Value.VisitJSON(body) == nil) != valid {
			t.Fatalf("unexpected %s validation for %v, want valid=%v", name, body["kind"], valid)
		}
	}
	with := func(body obj, field string, value any) obj {
		c := maps.Clone(body)
		c[field] = value
		return c
	}
	minus := func(body obj, field string) obj { c := maps.Clone(body); delete(c, field); return c }
	const (
		op    = "7b0e2a54-0000-4000-8000-000000002811"
		entry = "7b0e2a54-0000-4000-8000-000000002812"
		est   = "7b0e2a54-0000-4000-8000-000000002813"
	)
	part := obj{"entry_id": entry, "revision": 1.0, "principal_centavos": 1000.0, "interest_centavos": 50.0, "discount_centavos": 20.0, "fee_centavos": 10.0}
	allocate := obj{"schema_version": 1.0, "operation_id": op, "revision": 1.0, "kind": "ALLOCATE", "direction": "IN", "method": "PIX", "reference": "SYNTHETIC-2811", "amount_centavos": 1020.0, "allocations": []any{part}}
	closeDebt := obj{"schema_version": 1.0, "operation_id": op, "revision": 1.0, "kind": "WRITE_OFF", "entry_id": entry, "amount_centavos": 1000.0, "write_off_reason": "FORGIVEN"}
	for _, cmd := range []obj{allocate, closeDebt} {
		check("Record", true, cmd)
		for k := range cmd {
			check("Record", false, minus(cmd, k))
			check("Record", false, with(cmd, k, nil))
		}
		check("Record", true, with(with(cmd, "establishment_id", est), "occurred_on", "2027-01-03"))
		for k, v := range (obj{"establishment_id": "ALL", "transaction_centavos": 1020.0, "original_id": op, "org_id": est}) {
			check("Record", false, with(cmd, k, v))
		}
	}
	for k := range part {
		check("Record", false, with(allocate, "allocations", []any{minus(part, k)}))
		check("Record", false, with(allocate, "allocations", []any{with(part, k, nil)}))
	}
	for k, vs := range map[string][]any{
		"revision": {0.0}, "principal_centavos": {0.0, 1e12 + 1}, "discount_centavos": {-1.0, 1.5}, "interest_centavos": {1e12 + 1, "123"}, "fee_centavos": {-1.0, 1e12 + 1}, "reference": {"SYNTHETIC-2811"},
	} {
		for _, v := range vs {
			check("Record", false, with(allocate, "allocations", []any{with(part, k, v)}))
		}
	}
	lines := make([]any, 21)
	for i := range lines {
		lines[i] = with(part, "entry_id", fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", i+1))
	}
	check("Record", true, with(with(allocate, "allocations", lines[:20]), "amount_centavos", 20400.0))
	for _, bad := range []any{[]any{}, lines, []any{part, part}, []any{nil}} {
		check("Record", false, with(allocate, "allocations", bad))
	}
	for k, v := range (obj{"entry_id": entry, "write_off_reason": "FORGIVEN"}) {
		check("Record", false, with(allocate, k, v))
	}
	check("Record", true, with(closeDebt, "write_off_reason", "UNCOLLECTIBLE"))
	for k, v := range (obj{"method": "PIX", "reference": "SYNTHETIC-2811", "direction": "OUT", "allocations": []any{part}, "write_off_reason": "free text"}) {
		check("Record", false, with(closeDebt, k, v))
	}
	settle := minus(with(allocate, "kind", "SETTLE"), "allocations")
	delete(settle, "direction")
	settle["entry_id"] = entry
	check("Record", true, settle)
	for k, v := range (obj{"allocations": []any{part}, "write_off_reason": "FORGIVEN", "establishment_id": est}) {
		check("Record", false, with(settle, k, v))
	}

	// An allocated payment and its reversal are cash movements. A write-off
	// and its reversal carry the reason and principal only in account history.
	event := obj{"operation_id": op, "original_id": "", "kind": "SETTLE", "method": "PIX", "direction": "IN", "amount_centavos": 1020.0, "matched": false, "reversed": false, "recorded_at": "2027-01-03T01:00:00Z"}
	fields := []string{"principal_centavos", "interest_centavos", "discount_centavos", "fee_centavos"}
	for _, k := range fields {
		event[k] = part[k]
	}
	reverse := with(with(with(event, "original_id", entry), "kind", "REVERSE"), "direction", "OUT")
	for _, e := range []obj{event, reverse} {
		check("Event", true, e)
		check("MovementEvent", true, e)
		for _, k := range fields {
			check("Event", false, minus(e, k))
		}
		check("Event", false, with(e, "write_off_reason", "FORGIVEN"))
		check("Event", false, with(e, "amount_centavos", 0.0))
	}
	check("Event", false, with(reverse, "kind", "MATCH"))
	check("Event", false, with(event, "kind", "REFUND"))
	for _, e := range []obj{with(event, "kind", "WRITE_OFF"), reverse} {
		maps.Copy(e, obj{"method": "OTHER", "amount_centavos": 0.0, "interest_centavos": 0.0, "discount_centavos": 0.0, "fee_centavos": 0.0, "write_off_reason": "UNCOLLECTIBLE"})
		check("Event", true, e)
		check("MovementEvent", false, e)
		check("Event", false, minus(e, "write_off_reason"))
		for k, v := range (obj{"method": "PIX", "amount_centavos": 1000.0, "matched": true, "interest_centavos": 1.0, "fee_centavos": 1.0, "discount_centavos": 1.0, "write_off_reason": "free text"}) {
			check("Event", false, with(e, k, v))
		}
	}
	overview := obj{"month": "2027-01", "items": []any{}, "more": false, "next_cursor": "", "receivable_centavos": "0", "payable_centavos": "0", "inflow_centavos": "0", "outflow_centavos": "0", "net_centavos": "0", "unmatched": 0.0}
	check("Overview", true, overview)
	both := with(with(overview, "financial_income_centavos", "-100"), "financial_expense_centavos", "0")
	check("Overview", true, both)
	for _, k := range []string{"financial_income_centavos", "financial_expense_centavos"} {
		check("Overview", false, minus(both, k))
		for _, bad := range []any{0.0, "1.20", "00", "-0", nil} {
			check("Overview", false, with(both, k, bad))
		}
	}
}
