//go:build integration

package adapters_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// BR-MAINT-022, BR-REV-008, EDR-012: the quote of a work order follows the
// approval limits of the company. An approval that is not the last one keeps the
// order waiting; another person gives the next one; a new quote starts again.
func TestAQuoteAboveTheLimitNeedsAnotherPerson(t *testing.T) {
	x := payableHTTP(t)
	worker := func(role string) matrixPerson {
		t.Helper()
		v := matrixNewPerson(t, x.deviceFixtureState, x.router)
		matrixAssign(t, x.deviceFixtureState, v, role, "ORG", "ACTIVE")
		return v
	}
	admin, first, second := worker("ADMIN"), worker("FINANCE"), worker("FINANCE")
	substitute := matrixNewPerson(t, x.deviceFixtureState, x.router)
	var source string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND role='FINANCE'`, x.org, first.member).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if status, out := x.send(first, "/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": source, "membership_id": substitute.member, "role": "FINANCE", "scope": "ORG", "target_id": x.org,
		"valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}); status != 201 {
		t.Fatal("delegation", status, out)
	}
	plantRow(t, x.f, `INSERT INTO org_approval_policies(org_id,revision,second_centavos,operation_id,changed_by) VALUES($1,1,100000,gen_random_uuid(),$2)`, x.org, x.owner.member)
	save := func(who matrixPerson, fields map[string]any, want int) map[string]any {
		t.Helper()
		fields["schema_version"], fields["operation_id"] = 1, onboardingID(t)
		status, out := x.send(who, "/maintenance/work-orders/save", fields)
		if status != want {
			t.Fatal(fields["action"], status, out)
		}
		result, _ := out["result"].(map[string]any)
		return result
	}
	quoted := func(cents int64) string {
		t.Helper()
		id := save(x.owner, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "kind": "CORRECTIVE", "description": "Synthetic engine repair"}, 200)["work_order_id"].(string)
		save(admin, map[string]any{"action": "QUOTE", "work_order_id": id, "revision": 1, "selected_quote_cents": cents}, 200)
		return id
	}
	decide := func(who matrixPerson, id string, revision, cents int64, operation string) (int, map[string]any) {
		t.Helper()
		return x.send(who, "/maintenance/work-orders/review/decide", map[string]any{"schema_version": 1, "operation_id": operation, "work_order_id": id, "revision": revision,
			"decision": "APPROVE", "approved_cents": cents, "reason": "Synthetic approval"})
	}
	code := func(out map[string]any) any { e, _ := out["error"].(map[string]any); return e["code"] }
	waits := func(step string, who matrixPerson, id string, given int, open bool) map[string]any {
		t.Helper()
		_, out := x.send(who, "/maintenance/work-orders/review/list", map[string]any{"work_order_id": id})
		orders, _ := out["work_orders"].([]any)
		if len(orders) != 1 {
			t.Fatal(step, out)
		}
		order := orders[0].(map[string]any)
		approvals, _ := order["approvals"].(map[string]any)
		if order["state"] != "QUOTED" || approvals == nil || approvals["required"] != float64(2) || len(approvals["given"].([]any)) != given || approvals["open_to_you"] != open {
			t.Fatal(step, order["state"], approvals)
		}
		return order
	}

	small := quoted(99_999)
	if status, out := decide(first, small, 2, 99_999, onboardingID(t)); status != 200 || out["work_order"].(map[string]any)["state"] != "APPROVED" || out["work_order"].(map[string]any)["approvals"] != nil {
		t.Fatal("one person below the limit", status, out)
	}

	order := quoted(100_000)
	waits("nobody approved", first, order, 0, true)
	waits("the requester", x.owner, order, 0, false)
	waits("the selector", admin, order, 0, false)
	// An application image from before the steps cannot approve alone.
	_, err := x.f.Admin.Exec(t.Context(), `UPDATE org_work_orders SET state='APPROVED',approved_cents=selected_quote_cents,reviewer_membership_id=$2,revision=revision+1 WHERE id=$1`, order, first.member)
	var refused *pgconn.PgError
	if !errors.As(err, &refused) || refused.Code != "23514" || refused.ConstraintName != "org_approval_levels" {
		t.Fatal("an older image approved alone", err)
	}
	operation := onboardingID(t)
	for _, replayed := range []bool{false, true} {
		status, out := decide(first, order, 2, 100_000, operation)
		answer, _ := out["work_order"].(map[string]any)
		if status != 200 || out["replayed"] != replayed || answer["state"] != "QUOTED" || answer["revision"] != float64(2) || answer["approved_cents"] != nil || answer["approvals"] == nil {
			t.Fatal("the first approval", replayed, status, out)
		}
	}
	waits("one approved", first, order, 1, false)
	x.says(t, "EnterpriseF6WorkOrderList", "/maintenance/work-orders/review/list", map[string]any{"work_order_id": order})
	given := waits("one approved, the other reads", second, order, 1, true)["approvals"].(map[string]any)["given"].([]any)[0].(map[string]any)
	if given["reason"] != "Synthetic approval" || given["recorded_at"] == "" {
		t.Fatal("the approval has no moment or reason", given)
	}
	save(x.owner, map[string]any{"action": "START", "work_order_id": order, "revision": 2}, 409)
	for name, who := range map[string]matrixPerson{"the same person": first, "the substitute of the first": substitute, "the requester": x.owner, "the selector": admin} {
		if status, out := decide(who, order, 2, 100_000, onboardingID(t)); status != 409 || code(out) != "SELF_APPROVAL" {
			t.Fatal(name, status, out)
		}
	}
	// A hold of the vehicle changes the order and not the quote.
	save(x.owner, map[string]any{"action": "START_HOLD", "work_order_id": order, "revision": 2}, 200)
	waits("the vehicle stopped", second, order, 1, true)
	status, out := decide(second, order, 3, 100_000, onboardingID(t))
	if answer, _ := out["work_order"].(map[string]any); status != 200 || answer["state"] != "APPROVED" || answer["approved_cents"] != float64(100_000) || answer["approvals"] != nil {
		t.Fatal("the second person", status, out)
	}

	again := quoted(150_000)
	if status, out := decide(first, again, 2, 150_000, onboardingID(t)); status != 200 {
		t.Fatal(status, out)
	}
	save(admin, map[string]any{"action": "QUOTE", "work_order_id": again, "revision": 2, "selected_quote_cents": int64(160_000)}, 200)
	waits("a new quote", first, again, 0, true)
	if status, out := decide(second, again, 3, 160_000, onboardingID(t)); status != 200 || out["work_order"].(map[string]any)["state"] != "QUOTED" {
		t.Fatal("the new quote needs two people again", status, out)
	}
	// Anyone who reviews the order may return it at any time.
	if status, out := x.send(first, "/maintenance/work-orders/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "work_order_id": again, "revision": 3,
		"decision": "RETURN", "reason": "Synthetic return"}); status != 200 || out["work_order"].(map[string]any)["quote_required"] != true {
		t.Fatal("return", status, out)
	}
}

// BR-MAINT-022, BR-REV-007: the server of 3.1.117 writes a quote on the order
// and no row in its history. An approval of the quote before it does not count.
func TestAnApprovalDoesNotCountForAQuoteOfTheEarlierServer(t *testing.T) {
	x := payableHTTP(t)
	worker := func(role string) matrixPerson {
		t.Helper()
		v := matrixNewPerson(t, x.deviceFixtureState, x.router)
		matrixAssign(t, x.deviceFixtureState, v, role, "ORG", "ACTIVE")
		return v
	}
	admin, first, second := worker("ADMIN"), worker("FINANCE"), worker("FINANCE")
	plantRow(t, x.f, `INSERT INTO org_approval_policies(org_id,revision,second_centavos,operation_id,changed_by) VALUES($1,1,100000,gen_random_uuid(),$2)`, x.org, x.owner.member)
	const save, decide = "/maintenance/work-orders/save", "/maintenance/work-orders/review/decide"
	approve := func(who matrixPerson, order string, revision int, cents int64) map[string]any {
		t.Helper()
		return x.ask(t, who, decide, advanceCommand(t, revision, map[string]any{"work_order_id": order, "decision": "APPROVE", "approved_cents": cents, "reason": "Synthetic approval"}), 200, "")["work_order"].(map[string]any)
	}
	for name, later := range map[string]struct {
		cents int64
		until any
	}{"another total": {9_000_000, "2099-01-31"}, "another validity": {100_000, "2099-02-28"}, "no validity": {100_000, nil}, "same terms selected again": {100_000, "2099-01-31"}} {
		order := x.ask(t, x.owner, save, advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic engine repair"}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
		x.ask(t, admin, save, advanceCommand(t, 1, map[string]any{"action": "QUOTE", "work_order_id": order, "selected_quote_cents": 100_000, "quote_valid_until": "2099-01-31"}), 200, "")
		if got := approve(first, order, 2, 100_000); got["state"] != "QUOTED" {
			t.Fatal(name, "the first approval", got)
		}
		// The QUOTE of 3.1.117: its statement and its command.
		for _, statement := range []struct {
			sql  string
			args []any
		}{
			{`UPDATE org_work_orders SET state='QUOTED',reviewer_membership_id=NULL,reason='',selected_quote_cents=$3,quote_valid_until=$4,supplier_id=COALESCE($5::uuid,supplier_id),revision=revision+1 WHERE org_id=$1 AND id=$2`, []any{x.org, order, later.cents, later.until, nil}},
			{`INSERT INTO org_f6_commands(org_id,scope_kind,operation_id,entity_id,request_hash,result_json)
 VALUES($1,'maint.wo.save',gen_random_uuid(),$2::uuid,repeat('0',64),jsonb_build_object('work_order_id',$2::uuid,'state','QUOTED','revision',3,'selector_membership_id',$3::text))`, []any{x.org, order, admin.member}},
		} {
			if err := supplierAdminExec(t, x.f.Admin, x.org, statement.sql, statement.args...); err != nil {
				t.Fatal(name, err)
			}
		}
		listed := x.ask(t, first, "/maintenance/work-orders/review/list", map[string]any{"work_order_id": order}, 200, "")["work_orders"].([]any)[0].(map[string]any)
		quotes, _ := listed["quotes"].([]any)
		if len(quotes) != 2 || quotes[0].(map[string]any)["revision"] != float64(3) ||
			quotes[0].(map[string]any)["selected"] != true || quotes[0].(map[string]any)["total_cents"] != float64(later.cents) ||
			quotes[1].(map[string]any)["selected"] != false {
			t.Error(name, "the current quote is missing from the history", quotes)
		}
		if a := listed["approvals"].(map[string]any); a["required"] != float64(2) || len(a["given"].([]any)) != 0 || a["open_to_you"] != true {
			t.Error(name, "an approval of the quote before it", a)
		}
		// The earlier server cannot approve it with the one person who is left.
		err := supplierAdminExec(t, x.f.Admin, x.org, `UPDATE org_work_orders SET state='APPROVED',approved_cents=selected_quote_cents,reviewer_membership_id=$3,revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, order, second.member)
		var refused *pgconn.PgError
		if !errors.As(err, &refused) || refused.ConstraintName != "org_approval_levels" {
			t.Error(name, "the earlier server approved with one person", err)
			continue
		}
		if got := approve(second, order, 3, later.cents); got["state"] != "QUOTED" {
			t.Fatal(name, "one person approved it", got)
		}
		if got := approve(first, order, 3, later.cents); got["state"] != "APPROVED" || got["approved_cents"] != float64(later.cents) {
			t.Fatal(name, "two people", got)
		}
	}
}

// BR-MAINT-022: a selection that predates 000701 has an immutable command
// but no quote history. The first approval must survive a workshop hold.
func TestAHoldKeepsTheFirstApprovalOfAPreUpgradeQuote(t *testing.T) {
	x := payableHTTP(t)
	worker := func(role string) matrixPerson {
		t.Helper()
		v := matrixNewPerson(t, x.deviceFixtureState, x.router)
		matrixAssign(t, x.deviceFixtureState, v, role, "ORG", "ACTIVE")
		return v
	}
	admin, first, second := worker("ADMIN"), worker("FINANCE"), worker("FINANCE")
	plantRow(t, x.f, `INSERT INTO org_approval_policies(org_id,revision,second_centavos,operation_id,changed_by) VALUES($1,1,100000,gen_random_uuid(),$2)`, x.org, x.owner.member)
	const save, decide = "/maintenance/work-orders/save", "/maintenance/work-orders/review/decide"
	order := x.ask(t, x.owner, save, advanceCommand(t, 0, map[string]any{"action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic repair"}), 200, "")["result"].(map[string]any)["work_order_id"].(string)
	// Seed the command before the quoted state to reproduce the stored
	// rows of a pre-upgrade order without disabling the new trigger.
	if err := supplierAdminExec(t, x.f.Admin, x.org, `INSERT INTO org_f6_commands(org_id,scope_kind,operation_id,entity_id,request_hash,result_json)
 VALUES($1,'maint.wo.save',gen_random_uuid(),$2::uuid,repeat('0',64),jsonb_build_object('work_order_id',$2::uuid,'state','QUOTED','revision',2,'selector_membership_id',$3::text))`, x.org, order, admin.member); err != nil {
		t.Fatal(err)
	}
	if err := supplierAdminExec(t, x.f.Admin, x.org, `UPDATE org_work_orders SET state='QUOTED',selected_quote_cents=100000,revision=2 WHERE org_id=$1 AND id=$2`, x.org, order); err != nil {
		t.Fatal(err)
	}
	var recorded bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM org_work_order_quotes WHERE org_id=$1 AND work_order_id=$2)`, x.org, order).Scan(&recorded); err != nil || recorded {
		t.Fatal("expected a legacy selection without history", recorded, err)
	}
	approve := func(who matrixPerson, revision int) string {
		t.Helper()
		return x.ask(t, who, decide, advanceCommand(t, revision, map[string]any{"work_order_id": order, "decision": "APPROVE", "approved_cents": 100_000, "reason": "Synthetic approval"}), 200, "")["work_order"].(map[string]any)["state"].(string)
	}
	if state := approve(first, 2); state != "QUOTED" {
		t.Fatal("the first person alone approved the quote", state)
	}
	x.ask(t, x.owner, save, advanceCommand(t, 2, map[string]any{"action": "START_HOLD", "work_order_id": order}), 200, "")
	if state := approve(second, 3); state != "APPROVED" {
		t.Fatal("the hold lost the first approval of the pre-upgrade quote", state)
	}
}
