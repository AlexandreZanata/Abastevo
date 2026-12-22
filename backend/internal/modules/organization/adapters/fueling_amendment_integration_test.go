//go:build integration

package adapters_test

import (
	"errors"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// approved records one fueling and approves it as the first version.
func (x levelsFixture) approved(t *testing.T, p matrixPerson, paid string) string {
	t.Helper()
	id := x.fueling(t, p, paid)
	x.call(t, p, "/fuelings/"+id+"/review/decide", x.decision(t, "APPROVE", 2), 200, "", "")
	return id
}

func (x levelsFixture) view(t *testing.T, p matrixPerson, id string) map[string]any {
	t.Helper()
	return x.valid(t, "EnterpriseFuelingReviewView", x.call(t, p, "/fuelings/"+id+"/review/read", map[string]any{}, 200, "", ""))
}

func proposal(t *testing.T, sequence int, quantity, paid string) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "quantity": quantity, "paid_centavos": paid, "fill": "PARTIAL", "reason": "The receipt shows another value"}
}

func verdict(t *testing.T, decision string, sequence int, amendment any) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "amendment_id": amendment, "decision": decision}
	if decision == "REFUSE" {
		body["reason"] = "The receipt shows the first value"
	}
	return body
}

func withdrawal(t *testing.T, sequence int, amendment any) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "amendment_id": amendment}
}

// amend sends one command of a proposal and checks the contract of its answer.
func (x levelsFixture) amend(t *testing.T, p matrixPerson, id, command string, body map[string]any) map[string]any {
	t.Helper()
	return x.valid(t, "EnterpriseFuelingAmendmentResult", x.call(t, p, "/fuelings/"+id+"/amendments/"+command, body, 200, "", ""))
}

func answered(t *testing.T, got map[string]any, state string, sequence int, replayed bool) {
	t.Helper()
	if got["amendment_state"] != state || got["sequence"] != float64(sequence) || got["state"] != "APPROVED" || got["replayed"] != replayed {
		t.Fatalf("answer %v, want %s at %d replayed %v", got, state, sequence, replayed)
	}
}

func (x levelsFixture) query(t *testing.T, statement string, args ...any) string {
	t.Helper()
	var out string
	if err := x.f.Admin.QueryRow(t.Context(), statement, append([]any{x.scope.OrgID().String()}, args...)...).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// EMP-FUEL-015, B-BR-EMP-760..762, 764..766: the approved version stays until
// another person approves the proposal, and nobody loses a version.
func TestFuelingAmendmentThroughCompanyHTTP(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx := x.deviceFixtureState
	owner, manager, finance, approver, auditor := x.as(t, "OWNER", "ORG"), x.as(t, "FLEET_MANAGER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG"), x.as(t, "AUDITOR", "ORG")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	matrixAssign(t, fx, author, "FLEET_MANAGER", "ORG", "ACTIVE")
	fuelingRightsSince(t, fx.f, fx.scope.OrgID().String(), time.Hour)
	refuse := func(p matrixPerson, id, command string, body map[string]any, status int, code, permission string) {
		t.Helper()
		x.call(t, p, "/fuelings/"+id+"/amendments/"+command, body, status, code, permission)
	}
	facts := func() string {
		t.Helper()
		return x.query(t, `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(r) ORDER BY fueling_id,sequence) FROM org_fueling_review_entries r WHERE org_id=$1),(SELECT jsonb_agg(to_jsonb(f) ORDER BY line_id,source_id) FROM org_budget_facts f WHERE org_id=$1),
 (SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM org_expenses e WHERE org_id=$1))::text`)
	}
	pending := x.fueling(t, owner, "20000")
	refuse(manager, pending, "propose", proposal(t, 2, "21000", "20000"), 409, "CONFLICT", "")
	id := x.approved(t, owner, "50000")
	first := x.view(t, manager, id)
	quantity := first["quantity"].(string)
	if first["voidable"] != true || first["amount_locked"] != false || len(first["amendments"].([]any)) != 0 {
		t.Fatal("an approved fueling without a proposal", first)
	}

	// What a proposal needs.
	for _, p := range []matrixPerson{approver, auditor} {
		refuse(p, id, "propose", proposal(t, 3, quantity, "40000"), 403, "FORBIDDEN", "fuel.fueling.amend")
	}
	same := proposal(t, 3, quantity, "50000")
	same["fill"] = first["fill"]
	refuse(manager, id, "propose", same, 422, "VALIDATION_FAILED", "")
	for field, values := range map[string][]any{"reason": {"", " ", strings.Repeat("a", 281)}, "fill": {"", "HALF"}, "quantity": {"0", "1.5", "-1", "01", "1000000001"}, "paid_centavos": {"", "-1", "1,00", "1000000000001"}} {
		for _, value := range values {
			body := proposal(t, 3, quantity, "40000")
			body[field] = value
			refuse(manager, id, "propose", body, 422, "VALIDATION_FAILED", "")
		}
	}
	refuse(manager, id, "propose", proposal(t, 0, quantity, "40000"), 400, "MALFORMED", "")
	extra := proposal(t, 3, quantity, "40000")
	extra["asset_id"] = x.vehicle.AssetID
	refuse(manager, id, "propose", extra, 400, "MALFORMED", "")
	refuse(manager, id, "propose", proposal(t, 2, quantity, "40000"), 409, "CONFLICT", "")
	refuse(manager, onboardingID(t), "propose", proposal(t, 3, quantity, "40000"), 404, "NOT_FOUND", "")

	before := facts()
	change := proposal(t, 3, "21500", "40000")
	answered(t, x.amend(t, manager, id, "propose", change), "PENDING", 3, false)
	answered(t, x.amend(t, manager, id, "propose", change), "PENDING", 3, true)
	reused := proposal(t, 3, "21500", "40001")
	reused["operation_id"] = change["operation_id"]
	refuse(manager, id, "propose", reused, 409, "OPERATION_ID_REUSED", "")
	refuse(finance, id, "propose", proposal(t, 3, "21000", "40001"), 409, "CONFLICT", "")
	if facts() != before {
		t.Fatal("a proposal changed the approved version")
	}
	view := x.view(t, manager, id)
	open := view["amendments"].([]any)[0].(map[string]any)
	if view["paid_centavos"] != "50000" || view["quantity"] != quantity || view["state"] != "APPROVED" || view["voidable"] != false || view["amendment_pending"] != true ||
		open["amendment_id"] != change["operation_id"] || open["state"] != "PENDING" || open["mine"] != true || open["paid_centavos"] != "40000" || open["quantity"] != "21500" || open["reason"] != change["reason"] || open["decided_at"] != nil {
		t.Fatal("the open proposal", view)
	}
	if x.view(t, finance, id)["amendments"].([]any)[0].(map[string]any)["mine"] != false {
		t.Fatal("the proposal belongs to somebody else")
	}
	void := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "reason": "Synthetic wrong vehicle", "fuel_entered_tank": false}
	x.call(t, finance, "/fuelings/"+id+"/void", void, 409, "CONFLICT", "")

	// It waits where the reviews wait.
	listed := func(body map[string]any) (found int) {
		t.Helper()
		page := x.valid(t, "EnterpriseFuelingReviewPage", x.call(t, finance, "/fuelings/review/list", body, 200, "", ""))
		for _, entry := range page["items"].([]any) {
			if item := entry.(map[string]any); item["fueling_id"] == id {
				if found++; item["amendment_pending"] != true || item["state"] != "APPROVED" || item["paid_centavos"] != "50000" {
					t.Fatal("listed proposal", item)
				}
			}
		}
		return found
	}
	if listed(map[string]any{}) != 1 {
		t.Fatal("the proposal is not in the queue")
	}

	// Who does not decide, and what a decision needs.
	refuse(manager, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"]), 409, "SELF_APPROVAL", "")
	refuse(manager, id, "decide", verdict(t, "REFUSE", 3, change["operation_id"]), 409, "SELF_APPROVAL", "")
	refuse(author, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"]), 409, "SELF_APPROVAL", "")
	refuse(auditor, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"]), 403, "FORBIDDEN", "fuel.fueling.review")
	refuse(finance, id, "decide", verdict(t, "APPROVE", 2, change["operation_id"]), 409, "CONFLICT", "")
	refuse(finance, id, "decide", verdict(t, "APPROVE", 3, onboardingID(t)), 409, "CONFLICT", "")
	refuse(finance, id, "decide", verdict(t, "RETURN", 3, change["operation_id"]), 422, "VALIDATION_FAILED", "")
	refuse(finance, id, "decide", verdict(t, "APPROVE", 3, "x"), 422, "VALIDATION_FAILED", "")
	silent := verdict(t, "REFUSE", 3, change["operation_id"])
	delete(silent, "reason")
	refuse(finance, id, "decide", silent, 422, "VALIDATION_FAILED", "")
	noted := verdict(t, "APPROVE", 3, change["operation_id"])
	noted["warning_notes"] = map[string]any{"OVER_CAPACITY": "Synthetic note for nothing"}
	refuse(finance, id, "decide", noted, 422, "VALIDATION_FAILED", "")
	refuse(finance, id, "withdraw", withdrawal(t, 3, change["operation_id"]), 403, "FORBIDDEN", "fuel.fueling.amend")

	// Refused and withdrawn proposals leave the version, and stay readable.
	no := verdict(t, "REFUSE", 3, change["operation_id"])
	answered(t, x.amend(t, approver, id, "decide", no), "REFUSED", 3, false)
	answered(t, x.amend(t, approver, id, "decide", no), "REFUSED", 3, true)
	refuse(finance, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"]), 409, "CONFLICT", "")
	refuse(manager, id, "withdraw", withdrawal(t, 3, change["operation_id"]), 409, "CONFLICT", "")
	second := proposal(t, 3, "21500", "40000")
	answered(t, x.amend(t, manager, id, "propose", second), "PENDING", 3, false)
	refuse(approver, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"]), 409, "CONFLICT", "")
	back := withdrawal(t, 3, second["operation_id"])
	answered(t, x.amend(t, manager, id, "withdraw", back), "WITHDRAWN", 3, false)
	answered(t, x.amend(t, manager, id, "withdraw", back), "WITHDRAWN", 3, true)
	if facts() != before || listed(map[string]any{}) != 0 || x.view(t, finance, id)["voidable"] != true {
		t.Fatal("an ended proposal left something in effect")
	}

	// The author may propose; the answer of the phone changes only after the approval.
	own := func() map[string]any {
		t.Helper()
		return x.valid(t, "EnterpriseOwnFuelingReview", x.call(t, author, "/fuelings/"+id+"/mine/read", map[string]any{"include_values": true}, 200, "", ""))
	}
	phone := own()
	third := proposal(t, 3, "21500", "40000")
	answered(t, x.amend(t, author, id, "propose", third), "PENDING", 3, false)
	refuse(author, id, "decide", verdict(t, "APPROVE", 3, third["operation_id"]), 409, "SELF_APPROVAL", "")
	if got := own(); got["revision"] != phone["revision"] || got["sequence"] != phone["sequence"] || got["values"].(map[string]any)["paid_centavos"] != "50000" {
		t.Fatal("the phone saw a proposal", got)
	}
	// A correction from the phone keeps its old answer for an approved fueling.
	device := func(kind string, revision int, payload map[string]any) protocol.Acknowledgement {
		t.Helper()
		return x.signed.dispatch(t, syncHTTPOperation(t, fx, x.source.EnrollmentID, func(raw map[string]any) {
			raw["type"] = kind
			raw["entity"] = map[string]any{"type": "fueling", "id": id, "expected_revision": revision}
			raw["occurred_at"] = time.Now().UTC().Format(time.RFC3339Nano)
			raw["payload"] = payload
		}), 200)
	}
	values := map[string]any{"quantity": "30000", "paid_total": "30000", "fill": "PARTIAL", "receipt_document_id": nil}
	late := device("fueling.correct", 1, values)
	yes := verdict(t, "APPROVE", 3, third["operation_id"])
	yes["reason"] = "Receipt checked"
	// Two people decide at once: one answer stands.
	statuses := make(chan int, 2)
	var wait sync.WaitGroup
	rival := verdict(t, "REFUSE", 3, third["operation_id"])
	for _, attempt := range []struct {
		who  matrixPerson
		body map[string]any
	}{{finance, yes}, {owner, rival}} {
		wait.Go(func() {
			statuses <- levelsPost(x.router, attempt.who, x.base+"/fuelings/"+id+"/amendments/decide", attempt.body)
		})
	}
	wait.Wait()
	if a, b := <-statuses, <-statuses; min(a, b) != 200 || max(a, b) != 409 {
		t.Fatal("competing decisions", a, b)
	}
	if x.view(t, finance, id)["state"] != "APPROVED" {
		t.Fatal("state after the race")
	}
	if x.query(t, `SELECT count(*)::text FROM org_fueling_review_entries WHERE org_id=$1 AND fueling_id=$2 AND kind='AMEND'`, id) == "0" {
		// The refusal won: the same correction is proposed again.
		third = proposal(t, 3, "21500", "40000")
		answered(t, x.amend(t, author, id, "propose", third), "PENDING", 3, false)
		yes = verdict(t, "APPROVE", 3, third["operation_id"])
		yes["reason"] = "Receipt checked"
		answered(t, x.amend(t, finance, id, "decide", yes), "APPROVED", 4, false)
	}
	answered(t, x.amend(t, finance, id, "decide", yes), "APPROVED", 4, true)
	reused = verdict(t, "REFUSE", 3, third["operation_id"])
	reused["operation_id"] = yes["operation_id"]
	refuse(finance, id, "decide", reused, 409, "OPERATION_ID_REUSED", "")
	view = x.view(t, owner, id)
	history := view["history"].([]any)
	last, earlier := history[3].(map[string]any), history[2].(map[string]any)
	if view["paid_centavos"] != "40000" || view["quantity"] != "21500" || view["revision"] != float64(2) || view["sequence"] != float64(4) || view["voidable"] != true ||
		len(history) != 4 || last["kind"] != "AMEND" || last["state"] != "APPROVED" || last["reason"] != "Receipt checked" || earlier["paid_centavos"] != "50000" || earlier["quantity"] != quantity {
		t.Fatal("the new version", view)
	}
	states := ""
	for _, entry := range view["amendments"].([]any) {
		states += entry.(map[string]any)["state"].(string) + " "
	}
	if !strings.HasPrefix(states, "APPROVED ") || !strings.HasSuffix(states, "WITHDRAWN REFUSED ") {
		t.Fatal("proposals kept, the last one first", states)
	}
	if got := own(); len(got) != 8 || got["state"] != "APPROVED" || got["revision"] != float64(2) || got["sequence"] != float64(4) || got["reason"] != "" || got["values"].(map[string]any)["paid_centavos"] != "40000" {
		t.Fatal("the phone after the approval", got)
	}
	for _, revision := range []int{1, 2} {
		if ack := device("fueling.correct", revision, values); ack.Result() != late.Result() || ack.Code() != late.Code() || ack.Result() == protocol.Accepted {
			t.Fatal("the phone corrected an approved fueling", ack.Result(), ack.Code(), late.Code())
		}
	}
	if ack := device("fueling.cancel", 2, map[string]any{"reason": "Synthetic cancellation"}); ack.Result() == protocol.Accepted {
		t.Fatal("the phone cancelled an approved fueling", ack.Code())
	}

	// A second correction follows the first one, and a void follows it too.
	fourth := proposal(t, 4, "21500", "41000")
	answered(t, x.amend(t, manager, id, "propose", fourth), "PENDING", 4, false)
	answered(t, x.amend(t, finance, id, "decide", verdict(t, "APPROVE", 4, fourth["operation_id"])), "APPROVED", 5, false)
	void["operation_id"], void["revision"] = onboardingID(t), 5
	if got := x.call(t, finance, "/fuelings/"+id+"/void", void, 200, "", ""); got["state"] != "VOIDED" || got["sequence"] != float64(6) {
		t.Fatal("void of an amended fueling", got)
	}
	refuse(manager, id, "propose", proposal(t, 6, "21500", "42000"), 409, "CONFLICT", "")
	if got := x.view(t, finance, id); got["paid_centavos"] != "41000" || got["state"] != "VOIDED" {
		t.Fatal("voided values", got)
	}
	if count := x.query(t, `SELECT string_agg(action||' '||n,', ' ORDER BY action) FROM (SELECT action,count(*) n FROM org_audit_events WHERE org_id=$1 AND target_id=$2 AND action LIKE 'fueling.review.amend%' GROUP BY action) a`, id); !strings.Contains(count, "fueling.review.amend 2,") || !strings.Contains(count, "amendment_withdrawn 1") {
		t.Fatal("audit", count)
	}
	for _, table := range []string{"org_fueling_amendments", "org_fueling_amendment_ends"} {
		for _, statement := range []string{`UPDATE ` + table + ` SET reason='Rewritten'`, `DELETE FROM ` + table, `TRUNCATE ` + table + ` CASCADE`} {
			if err := unitSchemaExec(t, fx.legalFixtureState, statement); err == nil {
				t.Fatal("history accepts", statement)
			}
		}
	}
}

// B-BR-EMP-762, 725: a delegation does not turn one person into two, and the
// limits hold for the proposed amount with steps of their own.
func TestFuelingAmendmentNeedsOtherPeople(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx, org := x.deviceFixtureState, x.scope.OrgID().String()
	owner, manager, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FLEET_MANAGER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	helper, another := matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router)
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	matrixAssign(t, fx, author, "FLEET_MANAGER", "ORG", "ACTIVE")
	fuelingRightsSince(t, fx.f, org, time.Hour)
	give := func(from, to matrixPerson, role string) {
		t.Helper()
		source := x.query(t, `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND role=$3`, from.member, role)
		x.call(t, from, "/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": source, "membership_id": to.member, "role": role, "scope": "ORG", "target_id": org,
			"valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}, 201, "", "")
	}
	decide := func(p matrixPerson, id string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		permission := ""
		if code == "FORBIDDEN" {
			permission = "fuel.fueling.review"
		}
		return x.call(t, p, "/fuelings/"+id+"/amendments/decide", body, status, code, permission)
	}
	give(manager, helper, "FLEET_MANAGER")
	give(finance, another, "FINANCE")

	// The proposer passed the right on: the substitute decides nothing.
	id := x.approved(t, owner, "50000")
	change := proposal(t, 3, "21500", "40000")
	x.amend(t, manager, id, "propose", change)
	for _, decision := range []string{"APPROVE", "REFUSE"} {
		decide(helper, id, verdict(t, decision, 3, change["operation_id"]), 403, "FORBIDDEN")
	}
	answered(t, x.amend(t, another, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"])), "APPROVED", 4, false)
	// A substitute proposed: the giver decides nothing.
	id = x.approved(t, owner, "50100")
	change = proposal(t, 3, "21600", "40100")
	x.amend(t, helper, id, "propose", change)
	for _, decision := range []string{"APPROVE", "REFUSE"} {
		decide(manager, id, verdict(t, decision, 3, change["operation_id"]), 409, "SELF_APPROVAL")
	}
	x.call(t, manager, "/fuelings/"+id+"/amendments/withdraw", withdrawal(t, 3, change["operation_id"]), 403, "FORBIDDEN", "fuel.fueling.amend")
	answered(t, x.amend(t, helper, id, "withdraw", withdrawal(t, 3, change["operation_id"])), "WITHDRAWN", 3, false)
	// The author passed the right on: neither side decides.
	stand := matrixNewPerson(t, fx, x.router)
	give(author, stand, "FLEET_MANAGER")
	change = proposal(t, 3, "21600", "40100")
	x.amend(t, finance, id, "propose", change)
	decide(stand, id, verdict(t, "APPROVE", 3, change["operation_id"]), 403, "FORBIDDEN")
	decide(author, id, verdict(t, "APPROVE", 3, change["operation_id"]), 409, "SELF_APPROVAL")
	decide(another, id, verdict(t, "APPROVE", 3, change["operation_id"]), 403, "FORBIDDEN")
	answered(t, x.amend(t, approver, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"])), "APPROVED", 4, false)

	// The limits read the proposed amount. A lower one needs one person even
	// when the version in effect needed two.
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 60000, 0), 200, "", "")
	rise := proposal(t, 4, "21600", "60000")
	x.amend(t, manager, id, "propose", rise)
	approvals := func(p matrixPerson) (required any, given int, open bool) {
		t.Helper()
		a := x.view(t, p, id)["amendments"].([]any)[0].(map[string]any)["approvals"].(map[string]any)
		return a["required"], len(a["given"].([]any)), a["open_to_you"].(bool)
	}
	if required, given, open := approvals(manager); required != float64(2) || given != 0 || open {
		t.Fatal("approvals seen by the proposer", required, given, open)
	}
	if required, given, open := approvals(finance); required != float64(2) || given != 0 || !open {
		t.Fatal("approvals before the first one", required, given, open)
	}
	step := verdict(t, "APPROVE", 4, rise["operation_id"])
	for _, replayed := range []bool{false, true} {
		got := x.amend(t, finance, id, "decide", step)
		if answered(t, got, "PENDING", 4, replayed); got["approval_step"] != float64(1) {
			t.Fatal("first approval", got)
		}
	}
	if got := x.view(t, finance, id); got["paid_centavos"] != "40100" || got["revision"] != float64(2) || got["approvals"] != nil {
		t.Fatal("a step changed the version in effect", got)
	}
	decide(finance, id, verdict(t, "APPROVE", 4, rise["operation_id"]), 409, "SELF_APPROVAL")
	decide(another, id, verdict(t, "APPROVE", 4, rise["operation_id"]), 403, "FORBIDDEN")
	decide(helper, id, verdict(t, "APPROVE", 4, rise["operation_id"]), 403, "FORBIDDEN")
	if _, given, open := approvals(approver); given != 1 || !open {
		t.Fatal("approvals before the last one", given, open)
	}
	answered(t, x.amend(t, approver, id, "decide", verdict(t, "APPROVE", 4, rise["operation_id"])), "APPROVED", 5, false)
	if got := x.amend(t, finance, id, "decide", step); got["approval_step"] != float64(1) || got["replayed"] != true {
		t.Fatal("the first approval did not replay after the last one", got)
	}
	if got := x.view(t, owner, id); got["paid_centavos"] != "60000" || got["revision"] != float64(3) {
		t.Fatal("the version with two approvals", got)
	}
	lower := proposal(t, 5, "21600", "59999")
	x.amend(t, manager, id, "propose", lower)
	if a := x.view(t, finance, id)["amendments"].([]any)[0].(map[string]any)["approvals"]; a != nil {
		t.Fatal("one approval is enough below the limit", a)
	}
	answered(t, x.amend(t, finance, id, "decide", verdict(t, "APPROVE", 5, lower["operation_id"])), "APPROVED", 6, false)

	// Approvals of a refused proposal do not pass to the next one.
	first := proposal(t, 6, "21600", "61000")
	x.amend(t, manager, id, "propose", first)
	x.amend(t, finance, id, "decide", verdict(t, "APPROVE", 6, first["operation_id"]))
	x.amend(t, approver, id, "decide", verdict(t, "REFUSE", 6, first["operation_id"]))
	next := proposal(t, 6, "21600", "61000")
	x.amend(t, manager, id, "propose", next)
	if required, given, open := approvals(finance); required != float64(2) || given != 0 || !open {
		t.Fatal("the next proposal inherited an approval", required, given, open)
	}
}

// B-BR-EMP-766: the rules hold in the database for an image, or a role, that
// does not run the application rules.
func TestFuelingAmendmentHoldsInTheDatabase(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx, org := x.deviceFixtureState, x.scope.OrgID().String()
	owner, manager, finance := x.as(t, "OWNER", "ORG"), x.as(t, "FLEET_MANAGER", "ORG"), x.as(t, "FINANCE", "ORG")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	fuelingRightsSince(t, fx.f, org, time.Hour)
	id := x.approved(t, owner, "50000")
	// audited runs one statement as the runtime role after an audit event of p.
	audited := func(p matrixPerson, action, statement string, args ...any) error {
		t.Helper()
		operation := onboardingID(t)
		return database.WithOrgTx(t.Context(), fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash) VALUES($1,$2,$3,$4,'fueling.review',$5,repeat('a',64))`, org, operation, p.account, "fueling.review."+action, id); err != nil {
				return err
			}
			if _, err := tx.Exec(t.Context(), statement, append([]any{org, id, operation, p.member}, args...)...); err != nil {
				return err
			}
			return errors.New("accepted")
		})
	}
	refused := func(err error, code string) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != code {
			t.Fatalf("got %v, want %s", err, code)
		}
	}
	const propose = `INSERT INTO org_fueling_amendments(org_id,fueling_id,id,actor_membership_id,sequence,quantity,paid_centavos,fill,reason) VALUES($1,$2,$3,$4,$5,$6,$7,'PARTIAL','Synthetic direct proposal')`
	const amend = `INSERT INTO org_fueling_review_entries(org_id,fueling_id,operation_id,actor_membership_id,sequence,revision,kind,state,reason,corrected_quantity,corrected_paid_centavos,corrected_fill) VALUES($1,$2,$3,$4,4,2,'AMEND','APPROVED','',1,1,'FULL')`
	const voiding = `INSERT INTO org_fueling_review_entries(org_id,fueling_id,operation_id,actor_membership_id,sequence,revision,kind,state,reason,fuel_entered_tank) VALUES($1,$2,$3,$4,4,1,'VOID','VOIDED','Synthetic direct void',false)`
	const end = `INSERT INTO org_fueling_amendment_ends(org_id,amendment_id,operation_id,actor_membership_id,outcome,reason) SELECT $1,a.id,$3,$4,$5,$6 FROM org_fueling_amendments a WHERE a.fueling_id=$2`
	refused(audited(finance, "amend", amend), "23514") // Nobody proposed it.
	refused(audited(manager, "void", propose, 3, 21500, 40000), "23514")
	refused(audited(manager, "amendment_proposed", propose, 4, 21500, 40000), "23514")
	refused(audited(manager, "amendment_proposed", propose, 3, 0, 40000), "23514")
	change := proposal(t, 3, "21500", "40000")
	x.amend(t, manager, id, "propose", change)
	refused(audited(finance, "amendment_proposed", propose, 3, 21501, 40000), "23514")
	refused(audited(finance, "void", voiding), "23514")
	for _, p := range []matrixPerson{manager, author} {
		refused(audited(p, "amend", amend), "23514")
		refused(audited(p, "amendment_refused", end, "REFUSED", "Synthetic direct refusal"), "23514")
	}
	refused(audited(finance, "approve", amend), "23514")
	refused(audited(finance, "amendment_withdrawn", end, "WITHDRAWN", ""), "23514")
	refused(audited(manager, "amendment_withdrawn", end, "REFUSED", "Synthetic direct refusal"), "23514")
	var visible int
	if err := fx.f.Runtime.QueryRow(t.Context(), `SELECT count(*) FROM org_fueling_amendments`).Scan(&visible); err != nil || visible != 0 {
		t.Fatal("a proposal is visible without its organization", visible, err)
	}
	// The earlier image cannot pass the limits of the amount either.
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 40000, 0), 200, "", "")
	refused(audited(finance, "amend", amend), "23514")
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 1, 0, 0), 200, "", "")
	// The values come from the proposal, whatever the statement carries.
	if err := audited(finance, "amend", amend); err == nil || err.Error() != "accepted" {
		t.Fatal("the approval of the proposal", err)
	}
	answered(t, x.amend(t, finance, id, "decide", verdict(t, "APPROVE", 3, change["operation_id"])), "APPROVED", 4, false)
	if got := x.view(t, owner, id); got["paid_centavos"] != "40000" || got["quantity"] != "21500" {
		t.Fatal("values of the version", got)
	}
}

// A failed upgrade changes nothing, stored reviews stay as they were and the
// previous image accepts the new head.
func TestFuelingAmendmentUpgradeKeepsReviews(t *testing.T) {
	const migration = "000351_organization_fueling_amendments.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	fuelingRightsSince(t, f, x.scope.OrgID().String(), time.Hour)
	op := x.op(t, x.syncFixtureState, x.declaredNow(t).Add(-time.Minute), missing("Synthetic paper note"))
	ack, err := x.process(t, x.syncFixtureState, op)
	x.accepted(t, op, ack, err, 0, 0)
	image := func() string {
		t.Helper()
		var v string
		if err := f.Admin.QueryRow(ctx, `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(r) ORDER BY fueling_id,sequence) FROM org_fueling_review_entries r),
 (SELECT jsonb_agg(org_fueling_warning_codes(r.org_id,r.fueling_id,r.revision) ORDER BY fueling_id,sequence) FROM org_fueling_review_entries r))::text`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := image()
	// The migrator owns what it replaces.
	dsn := migratorRole(t, f, "_amend", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON org_audit_events,org_memberships,org_employee_identities TO $role
 ;ALTER TABLE org_fueling_review_entries OWNER TO $role;ALTER TABLE org_approval_steps OWNER TO $role
 ;ALTER FUNCTION org_fueling_duplicates(uuid,uuid) OWNER TO $role;ALTER FUNCTION org_fueling_warning_codes(uuid,uuid,bigint) OWNER TO $role;ALTER FUNCTION org_fueling_review_decision_source() OWNER TO $role
 ;ALTER FUNCTION org_approval_step_guard() OWNER TO $role;ALTER FUNCTION org_review_levels_guard() OWNER TO $role;ALTER FUNCTION org_budget_guard_approval() OWNER TO $role
 ;GRANT SELECT ON org_fuelings,org_fueling_warnings TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('org_fueling_amendments') IS NULL AND to_regclass('org_fueling_amendment_ends') IS NULL AND to_regprocedure('org_fueling_amendment_open(uuid,uuid)') IS NULL
 AND NOT EXISTS(SELECT 1 FROM pg_trigger WHERE tgname='org_review_levels_amend') AND position('AMEND' in pg_get_functiondef('org_fueling_review_decision_source()'::regprocedure))=0`).Scan(&clean); err != nil || !clean || image() != before {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000351" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM org_fueling_amendments) AND NOT EXISTS(SELECT 1 FROM org_fueling_amendment_ends)`).Scan(&clean); err != nil || !clean || image() != before {
		t.Fatal("the upgrade changed a stored review", err)
	}
}
