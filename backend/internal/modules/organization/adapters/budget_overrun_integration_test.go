//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// overrunFixture is a company with people of each part and one budget line.
type overrunFixture struct {
	levelsFixture
	owner, finance, approver matrixPerson
	line                     string
}

func overruns(t *testing.T, limit string) overrunFixture {
	t.Helper()
	x := overrunFixture{levelsFixture: approvalLevelsFixture(t)}
	x.owner, x.finance, x.approver = x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	fuelingRightsSince(t, x.f, x.scope.OrgID().String(), time.Hour)
	x.line = x.budget(t, limit, nil)
	return x
}

func (x overrunFixture) budget(t *testing.T, limit string, edit map[string]any) string {
	t.Helper()
	day := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600))
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day.AddDate(0, 0, -1).Format(time.DateOnly), "period_end": day.AddDate(0, 0, 2).Format(time.DateOnly), "dimension": "ORGANIZATION", "limit_centavos": limit}
	for key, value := range edit {
		body[key] = value
	}
	return x.call(t, x.owner, "/budgets/lines/create", body, 200, "", "")["line_id"].(string)
}

func overrunRule(t *testing.T, revision int, allowed bool, maximum string) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "policy_revision": revision, "allowed": allowed, "maximum_centavos": maximum}
}

func (x overrunFixture) rule(t *testing.T, revision int, allowed bool, maximum string) {
	t.Helper()
	got := x.valid(t, "EnterpriseBudgetOverrunPolicySaved", x.call(t, x.finance, "/budgets/overrun/save", overrunRule(t, revision, allowed, maximum), 200, "", ""))
	if got["policy_revision"] != float64(revision+1) {
		t.Fatal("rule not saved", got)
	}
}

// refused sends an approval that a budget refuses and answers its detail, nil
// without one. Nothing private changes.
func (x overrunFixture) refused(t *testing.T, p matrixPerson, path string, body map[string]any) map[string]any {
	t.Helper()
	before := matrixPrivateState(t, x.deviceFixtureState)
	status, answer := x.post(t, p, path, body)
	if before != matrixPrivateState(t, x.deviceFixtureState) {
		t.Fatal("a refused approval changed private state")
	}
	failure := x.valid(t, "EnterpriseError", answer)["error"].(map[string]any)
	if status != 409 || failure["code"] != "BUDGET_EXCEEDED" {
		t.Fatal("not refused by the budget", status, failure)
	}
	details := failure["details"].([]any)
	if len(details) == 0 {
		return nil
	}
	detail := details[0].(map[string]any)
	if len(details) != 1 || detail["field"] != "budget_exception" {
		t.Fatal("details", details)
	}
	return detail
}

func (x overrunFixture) post(t *testing.T, p matrixPerson, path string, body map[string]any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.Header.Set("X-CSRF", p.csrf)
	r.AddCookie(p.cookie)
	w := httptest.NewRecorder()
	x.router.ServeHTTP(w, r)
	var answer map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	return w.Code, answer
}

// confirmed adds to an approval the exception that its refusal offers.
func confirmed(t *testing.T, body, detail map[string]any) map[string]any {
	t.Helper()
	offer, ok := detail["budget"].(map[string]any)
	if !ok {
		t.Fatal("the refusal offers no exception", detail)
	}
	var lines []any
	for _, value := range offer["lines"].([]any) {
		line := value.(map[string]any)
		lines = append(lines, map[string]any{"line_id": line["line_id"], "over_centavos": line["over_centavos"]})
	}
	return excepted(t, body, int(offer["policy_revision"].(float64)), lines...)
}

func excepted(t *testing.T, body map[string]any, revision int, lines ...any) map[string]any {
	t.Helper()
	out := map[string]any{"budget_exception": map[string]any{"policy_revision": revision, "reason": "Tyre burst on the road", "lines": lines}}
	for key, value := range body {
		if key != "budget_exception" {
			out[key] = value
		}
	}
	out["operation_id"] = onboardingID(t)
	return out
}

func passed(line string, over int) map[string]any {
	return map[string]any{"line_id": line, "over_centavos": strconv.Itoa(over)}
}

func (x overrunFixture) state(t *testing.T, line string) map[string]any {
	t.Helper()
	for _, value := range x.valid(t, "EnterpriseBudgetLineListResponse", x.call(t, x.finance, "/budgets/lines/list", map[string]any{"limit": 100}, 200, "", ""))["lines"].([]any) {
		if got := value.(map[string]any); got["line_id"] == line {
			return got
		}
	}
	t.Fatal("no such line")
	return nil
}

func (x overrunFixture) exceptions(t *testing.T, line string, body map[string]any) ([]any, string) {
	t.Helper()
	got := x.valid(t, "EnterpriseBudgetExceptionListResponse", x.call(t, x.finance, "/budgets/lines/"+line+"/exceptions/list", body, 200, "", ""))
	return got["items"].([]any), got["next_cursor"].(string)
}

func expenseDecision(id string) string { return "/expenses/" + id + "/review/decide" }
func fuelDecision(id string) string    { return "/fuelings/" + id + "/review/decide" }

// EMP-BUDG-004, B-BR-EMP-790: who sets the rule, and what a rule may be.
func TestBudgetOverrunRuleThroughCompanyHTTP(t *testing.T) {
	x := overruns(t, "1000")
	auditor, unit := x.as(t, "AUDITOR", "ORG"), x.as(t, "ADMIN", "UNIT")
	const read, save = "/budgets/overrun/read", "/budgets/overrun/save"
	empty := map[string]any{}
	if got := x.valid(t, "EnterpriseBudgetOverrunPolicy", x.call(t, x.finance, read, empty, 200, "", "")); got["policy_revision"] != float64(0) || got["allowed"] != false || got["maximum_centavos"] != "0" || len(got) != 3 {
		t.Fatal("a company without a rule", got)
	}
	for _, p := range []matrixPerson{x.approver, auditor, unit} {
		x.call(t, p, read, empty, 403, "FORBIDDEN", "budg.budget.manage")
		x.call(t, p, save, overrunRule(t, 0, true, "0"), 403, "FORBIDDEN", "budg.budget.manage")
		x.call(t, p, "/budgets/lines/"+x.line+"/exceptions/list", empty, 403, "FORBIDDEN", "budg.budget.manage")
	}
	x.call(t, x.finance, read, map[string]any{"unit": "all"}, 400, "MALFORMED", "")
	for _, body := range []map[string]any{overrunRule(t, 0, false, "0"), overrunRule(t, 0, false, "100"), overrunRule(t, 0, true, "-1"), overrunRule(t, 0, true, "1000000000001"), overrunRule(t, -1, true, "0")} {
		x.call(t, x.finance, save, body, 422, "VALIDATION_FAILED", "")
	}
	for _, field := range []string{"policy_revision", "allowed", "maximum_centavos"} {
		body := overrunRule(t, 0, true, "100")
		delete(body, field)
		x.call(t, x.finance, save, body, 422, "VALIDATION_FAILED", "")
	}
	for _, maximum := range []string{"1.5", "", "01", "+1", "99999999999999999999"} {
		x.call(t, x.finance, save, overrunRule(t, 0, true, maximum), 422, "VALIDATION_FAILED", "")
	}
	number := overrunRule(t, 0, true, "0")
	number["maximum_centavos"] = 100
	x.call(t, x.finance, save, number, 400, "MALFORMED", "")
	first := overrunRule(t, 0, true, "50000")
	if got := x.valid(t, "EnterpriseBudgetOverrunPolicySaved", x.call(t, x.finance, save, first, 200, "", "")); got["policy_revision"] != float64(1) || got["replayed"] != false {
		t.Fatal("rule not saved", got)
	}
	if got := x.call(t, x.finance, save, first, 200, "", ""); got["policy_revision"] != float64(1) || got["replayed"] != true {
		t.Fatal("the change did not replay", got)
	}
	reused := overrunRule(t, 0, true, "1")
	reused["operation_id"] = first["operation_id"]
	x.call(t, x.finance, save, reused, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.owner, save, overrunRule(t, 0, true, "1"), 409, "CONFLICT", "")
	x.call(t, x.owner, save, overrunRule(t, 1, true, "50000"), 422, "VALIDATION_FAILED", "")
	// Two people with the same page: one of them wins.
	statuses := make(chan int, 2)
	var wait sync.WaitGroup
	for i, p := range []matrixPerson{x.owner, x.finance} {
		body := overrunRule(t, 1, true, strconv.Itoa(100+i))
		wait.Add(1)
		go func() {
			defer wait.Done()
			statuses <- levelsPost(x.router, p, x.base+save, body)
		}()
	}
	wait.Wait()
	if a, b := <-statuses, <-statuses; min(a, b) != 200 || max(a, b) != 409 {
		t.Fatal("two changes over one revision", a, b)
	}
	x.rule(t, 2, false, "0")
	if got := x.valid(t, "EnterpriseBudgetOverrunPolicy", x.call(t, x.owner, read, empty, 200, "", "")); got["policy_revision"] != float64(3) || got["allowed"] != false || got["maximum_centavos"] != "0" || got["changed_at"] == nil {
		t.Fatal("rule in force", got)
	}
	if got := x.query(t, `SELECT (SELECT count(*) FROM org_budget_overrun_policies WHERE org_id=$1)||' '||(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='budget.overrun_policy.changed' AND target_id=$1)`); got != "3 3" {
		t.Fatal("versions and audit", got)
	}
	// Fresh proof for the change, not for the read.
	if _, err := x.f.Admin.Exec(t.Context(), "UPDATE company_web_sessions SET authenticated_at=clock_timestamp()-interval '16 minutes',created_at=clock_timestamp()-interval '16 minutes',expires_at=clock_timestamp()+interval '7 hours' WHERE id=$1", x.finance.session); err != nil {
		t.Fatal(err)
	}
	x.call(t, x.finance, read, empty, 200, "", "")
	x.call(t, x.finance, save, overrunRule(t, 3, true, "0"), 401, "FRESH_AUTH_REQUIRED", "")

	// Another company sees and changes nothing here.
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	base := "/v1/orgs/" + other.scope.OrgID().String()
	matrixCall(t, x.deviceFixtureState, x.router, x.owner, base+save, overrunRule(t, 0, true, "0"), 404, "NOT_FOUND", "", nil)
	outsider := x.owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, x.owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	if got := matrixCall(t, x.deviceFixtureState, x.router, outsider, base+read, empty, 200, "", "", nil); got["policy_revision"] != float64(0) {
		t.Fatal("a foreign rule is visible", got)
	}
	matrixCall(t, x.deviceFixtureState, x.router, outsider, base+"/budgets/lines/"+x.line+"/exceptions/list", empty, 404, "NOT_FOUND", "", nil)
}

// B-BR-EMP-790, 791, 793..795: the same rule for an expense, a fueling and a
// correction, from the refusal to the line that shows what passed it.
func TestBudgetExceptionThroughCompanyHTTP(t *testing.T) {
	x := overruns(t, "20000")
	toll := x.budget(t, "0", map[string]any{"category": "TOLL"})
	// Without a rule the refusal is what it was, for everybody.
	first := x.underReview(t, x.owner, "15000", "15000")
	for _, p := range []matrixPerson{x.finance, x.approver} {
		if detail := x.refused(t, p, expenseDecision(first), x.decision(t, "APPROVE", 2)); detail != nil {
			t.Fatal("details without a rule", detail)
		}
	}
	x.refused(t, x.finance, expenseDecision(first), excepted(t, x.decision(t, "APPROVE", 2), 1, passed(toll, 15000)))

	// Only the line that is passed is named; the other one has room.
	x.rule(t, 0, true, "0")
	approve := x.decision(t, "APPROVE", 2)
	detail := x.refused(t, x.finance, expenseDecision(first), approve)
	offer := detail["budget"].(map[string]any)
	line := offer["lines"].([]any)[0].(map[string]any)
	if detail["code"] != "AVAILABLE" || offer["policy_revision"] != float64(1) || offer["maximum_centavos"] != "0" || len(offer["lines"].([]any)) != 1 ||
		line["line_id"] != toll || line["over_centavos"] != "15000" || line["limit_centavos"] != "0" || line["category"] != "TOLL" || line["dimension"] != "ORGANIZATION" || line["target_id"] != "" {
		t.Fatal("offer", detail)
	}
	exception := confirmed(t, approve, detail)
	if got := x.valid(t, "EnterpriseExpenseReviewResult", x.call(t, x.finance, expenseDecision(first), exception, 200, "", "")); got["state"] != "APPROVED" || got["sequence"] != float64(3) || got["replayed"] != false {
		t.Fatal("exception", got)
	}
	if got := x.call(t, x.finance, expenseDecision(first), exception, 200, "", ""); got["state"] != "APPROVED" || got["replayed"] != true {
		t.Fatal("the exception did not replay", got)
	}
	changed := confirmed(t, approve, detail)
	changed["operation_id"], changed["budget_exception"].(map[string]any)["reason"] = exception["operation_id"], "Another reason"
	x.call(t, x.finance, expenseDecision(first), changed, 409, "OPERATION_ID_REUSED", "")
	if got := x.state(t, toll); got["limit_centavos"] != "0" || got["consumed_centavos"] != "15000" || got["available_centavos"] != "-15000" || got["over_committed"] != true || got["exception_count"] != float64(1) {
		t.Fatal("the line above its limit", got)
	}
	if got := x.state(t, x.line); got["consumed_centavos"] != "15000" || got["available_centavos"] != "5000" || got["exception_count"] != float64(0) {
		t.Fatal("the line with room", got)
	}
	if got := x.query(t, `SELECT action||' '||reason_code||' '||(actor_id=$3)::text||' '||(delegation_id IS NULL)::text FROM org_audit_events WHERE org_id=$1 AND operation_id=$2::uuid`, exception["operation_id"], x.finance.account); got != "expense.review.approve budget_exception true true" {
		t.Fatal("audit", got)
	}

	// A fueling passes the other line, and keeps the note of its warning.
	fuel := x.fueling(t, x.owner, "9000")
	approve = x.decision(t, "APPROVE", 2)
	x.call(t, x.finance, fuelDecision(fuel), excepted(t, x.decision(t, "RETURN", 2), 1, passed(x.line, 4000)), 422, "VALIDATION_FAILED", "")
	detail = x.refused(t, x.finance, fuelDecision(fuel), approve)
	if lines := detail["budget"].(map[string]any)["lines"].([]any); len(lines) != 1 || lines[0].(map[string]any)["over_centavos"] != "4000" || lines[0].(map[string]any)["line_id"] != x.line {
		t.Fatal("lines of the fueling", detail)
	}
	if got := x.valid(t, "EnterpriseFuelingReviewResult", x.call(t, x.finance, fuelDecision(fuel), confirmed(t, approve, detail), 200, "", "")); got["state"] != "APPROVED" {
		t.Fatal("exception of a fueling", got)
	}

	// A correction: a lower amount needs nothing, a larger one does.
	lower := proposal(t, 3, "31000", "8000")
	x.amend(t, x.owner, fuel, "propose", lower)
	x.call(t, x.finance, "/fuelings/"+fuel+"/amendments/decide", excepted(t, verdict(t, "APPROVE", 3, lower["operation_id"]), 1, passed(x.line, 3000)), 409, "CONFLICT", "")
	x.call(t, x.finance, "/fuelings/"+fuel+"/amendments/decide", excepted(t, verdict(t, "REFUSE", 3, lower["operation_id"]), 1, passed(x.line, 3000)), 422, "VALIDATION_FAILED", "")
	answered(t, x.amend(t, x.finance, fuel, "decide", verdict(t, "APPROVE", 3, lower["operation_id"])), "APPROVED", 4, false)
	rise := proposal(t, 4, "31000", "8500")
	x.amend(t, x.owner, fuel, "propose", rise)
	detail = x.refused(t, x.finance, "/fuelings/"+fuel+"/amendments/decide", verdict(t, "APPROVE", 4, rise["operation_id"]))
	exception = confirmed(t, verdict(t, "APPROVE", 4, rise["operation_id"]), detail)
	for _, replayed := range []bool{false, true} {
		answered(t, x.amend(t, x.finance, fuel, "decide", exception), "APPROVED", 5, replayed)
	}
	if got := x.query(t, `SELECT action||' '||reason_code FROM org_audit_events WHERE org_id=$1 AND operation_id=$2::uuid`, exception["operation_id"]); got != "fueling.review.amend budget_exception" {
		t.Fatal("audit of the correction", got)
	}

	// The line lists what passed it, the last one first, and a void changes the
	// consumption only.
	items, next := x.exceptions(t, x.line, map[string]any{"limit": 1})
	if got := items[0].(map[string]any); len(items) != 1 || next == "" || got["record_kind"] != "FUELING" || got["record_id"] != fuel || got["sequence"] != float64(5) || got["over_centavos"] != "3500" || got["reason"] != "Tyre burst on the road" {
		t.Fatal("last exception", items)
	}
	items, end := x.exceptions(t, x.line, map[string]any{"limit": 1, "cursor": next})
	if got := items[0].(map[string]any); len(items) != 1 || end != "" || got["sequence"] != float64(3) || got["over_centavos"] != "4000" {
		t.Fatal("first exception", items)
	}
	x.call(t, x.finance, "/budgets/lines/"+toll+"/exceptions/list", map[string]any{"limit": 1, "cursor": next}, 400, "MALFORMED", "")
	x.call(t, x.finance, "/budgets/lines/"+onboardingID(t)+"/exceptions/list", map[string]any{}, 404, "NOT_FOUND", "")
	x.call(t, x.owner, "/fuelings/"+fuel+"/void", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 5, "reason": "Synthetic repeated purchase", "fuel_entered_tank": false}, 200, "", "")
	if got := x.state(t, x.line); got["consumed_centavos"] != "15000" || got["over_committed"] != false || got["exception_count"] != float64(2) {
		t.Fatal("the line after a void", got)
	}

	// Two lines at once, the smaller amount of a partial approval, and an
	// approval that is below the limit again.
	partial := x.underReview(t, x.owner, "9500", "9500")
	body := x.partial(t, 2, "7000")
	detail = x.refused(t, x.finance, expenseDecision(partial), body)
	over := map[any]any{}
	for _, value := range detail["budget"].(map[string]any)["lines"].([]any) {
		over[value.(map[string]any)["line_id"]] = value.(map[string]any)["over_centavos"]
	}
	if len(over) != 2 || over[toll] != "22000" || over[x.line] != "2000" {
		t.Fatal("lines of a lower approval", over)
	}
	x.call(t, x.finance, expenseDecision(partial), confirmed(t, body, detail), 200, "", "")
	if n, amount := x.storedApproval(t, partial); n != 1 || amount != 7000 {
		t.Fatal("the lower amount", n, amount)
	}
	parking := x.submittedAs(t, "PARKING", "100", "100")
	x.call(t, x.owner, expenseDecision(parking), x.decision(t, "OPEN", 1), 200, "", "")
	x.refused(t, x.finance, expenseDecision(parking), x.decision(t, "APPROVE", 2)) // Each one needs its own.
}

// B-BR-EMP-794: nothing passes by an exception that no longer says the truth.
func TestBudgetExceptionThatNoLongerMatches(t *testing.T) {
	x := overruns(t, "1000")
	x.rule(t, 0, true, "500")
	id := x.underReview(t, x.owner, "1400", "1400")
	path, approve := expenseDecision(id), x.decision(t, "APPROVE", 2)
	good := passed(x.line, 400)
	for name, body := range map[string]map[string]any{
		"another amount": excepted(t, approve, 1, passed(x.line, 401)),
		"a lower amount": excepted(t, approve, 1, passed(x.line, 399)),
		"another line":   excepted(t, approve, 1, passed(onboardingID(t), 400)),
		"one line more":  excepted(t, approve, 1, good, passed(onboardingID(t), 1)),
		"another rule":   excepted(t, approve, 2, good),
	} {
		if detail := x.refused(t, x.finance, path, body); detail["code"] != "AVAILABLE" || detail["budget"].(map[string]any)["lines"].([]any)[0].(map[string]any)["over_centavos"] != "400" {
			t.Fatal(name, detail)
		}
	}
	for name, body := range map[string]map[string]any{
		"no line": excepted(t, approve, 1), "no rule": excepted(t, approve, 0, good), "a repeated line": excepted(t, approve, 1, good, good), "nothing above": excepted(t, approve, 1, passed(x.line, 0)),
	} {
		if status, answer := x.post(t, x.finance, path, body); status != 422 {
			t.Fatal(name, status, answer)
		}
	}
	blank := excepted(t, approve, 1, good)
	blank["budget_exception"].(map[string]any)["reason"] = "  "
	x.call(t, x.finance, path, blank, 422, "VALIDATION_FAILED", "")
	for _, value := range []any{nil, "yes", []any{}, map[string]any{"policy_revision": 1, "reason": "Synthetic", "lines": []any{good}, "approved_by": "me"}} {
		body := excepted(t, approve, 1)
		body["budget_exception"] = value
		x.call(t, x.finance, path, body, 400, "MALFORMED", "")
	}

	// The maximum bounds the line, not one approval.
	x.call(t, x.finance, path, excepted(t, approve, 1, good), 200, "", "")
	next := x.underReview(t, x.owner, "101", "101")
	detail := x.refused(t, x.finance, expenseDecision(next), approve)
	if offer := detail["budget"].(map[string]any); detail["code"] != "ABOVE_MAXIMUM" || offer["maximum_centavos"] != "500" || offer["lines"].([]any)[0].(map[string]any)["over_centavos"] != "501" {
		t.Fatal("above the maximum", detail)
	}
	x.refused(t, x.finance, expenseDecision(next), confirmed(t, approve, detail))
	exact := x.underReview(t, x.owner, "100", "100")
	x.call(t, x.finance, expenseDecision(exact), excepted(t, approve, 1, passed(x.line, 500)), 200, "", "")

	// The rule moved between the refusal and the confirmation.
	x.rule(t, 1, true, "700")
	stale := confirmed(t, approve, detail)
	if detail = x.refused(t, x.finance, expenseDecision(next), stale); detail["code"] != "AVAILABLE" || detail["budget"].(map[string]any)["policy_revision"] != float64(2) {
		t.Fatal("a stale rule", detail)
	}
	ready := confirmed(t, approve, detail)
	x.rule(t, 2, true, "600")
	if detail = x.refused(t, x.finance, expenseDecision(next), ready); detail["code"] != "ABOVE_MAXIMUM" {
		t.Fatal("a lowered maximum", detail)
	}
	x.rule(t, 3, false, "0")
	if detail = x.refused(t, x.finance, expenseDecision(next), ready); detail != nil {
		t.Fatal("a rule that was turned off", detail)
	}

	// The line has room again: a normal approval is enough, and only that.
	x.rule(t, 4, true, "0")
	detail = x.refused(t, x.finance, expenseDecision(next), approve)
	if _, err := x.f.Admin.Exec(t.Context(), `ALTER TABLE org_budget_lines DISABLE TRIGGER USER;UPDATE org_budget_lines SET limit_centavos=5000;ALTER TABLE org_budget_lines ENABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	x.call(t, x.finance, expenseDecision(next), confirmed(t, approve, detail), 409, "CONFLICT", "")
	x.call(t, x.finance, expenseDecision(next), approve, 200, "", "")
	if got := x.query(t, `SELECT count(*)::text FROM org_budget_exceptions WHERE org_id=$1`); got != "2" {
		t.Fatal("exceptions", got)
	}
}

// Two people confirm for the same amount at once: one of them passes, and the
// other reads the new amount.
func TestConcurrentBudgetExceptions(t *testing.T) {
	x := overruns(t, "1000")
	x.rule(t, 0, true, "0")
	third := x.as(t, "OWNER", "ORG")
	for round := range 3 {
		amount := 1100 + round // Another amount, so that no two look repeated.
		ids := []string{x.underReview(t, third, strconv.Itoa(amount), strconv.Itoa(amount)), x.underReview(t, third, strconv.Itoa(amount), strconv.Itoa(amount))}
		bodies := make([]map[string]any, 2)
		people := []matrixPerson{x.owner, x.finance}
		for i, id := range ids {
			approve := x.decision(t, "APPROVE", 2)
			bodies[i] = confirmed(t, approve, x.refused(t, people[i], expenseDecision(id), approve))
		}
		statuses := make([]int, 2)
		var wait sync.WaitGroup
		for i := range ids {
			wait.Add(1)
			go func() {
				defer wait.Done()
				statuses[i] = levelsPost(x.router, people[i], x.base+expenseDecision(ids[i]), bodies[i])
			}()
		}
		wait.Wait()
		if min(statuses[0], statuses[1]) != 200 || max(statuses[0], statuses[1]) != 409 {
			t.Fatal("two exceptions for one amount", statuses)
		}
		lost := slices.Index(statuses, 409)
		detail := x.refused(t, people[lost], expenseDecision(ids[lost]), bodies[lost])
		x.call(t, people[lost], expenseDecision(ids[lost]), confirmed(t, bodies[lost], detail), 200, "", "")
	}
	if got := x.state(t, x.line); got["consumed_centavos"] != "6606" || got["available_centavos"] != "-5606" || got["exception_count"] != float64(6) {
		t.Fatal("the line after every exception", got)
	}
	// The same confirmation twice at once is one approval.
	id := x.underReview(t, third, "900", "900")
	approve := x.decision(t, "APPROVE", 2)
	body := confirmed(t, approve, x.refused(t, x.finance, expenseDecision(id), approve))
	results := make(chan int, 2)
	for range 2 {
		go func() { results <- levelsPost(x.router, x.finance, x.base+expenseDecision(id), body) }()
	}
	if a, b := <-results, <-results; a != 200 || b != 200 {
		t.Fatal("one confirmation sent twice", a, b)
	}
	if got := x.query(t, `SELECT count(*)::text FROM org_budget_exceptions WHERE org_id=$1 AND source_id=$2::uuid`, id); got != "1" {
		t.Fatal("exceptions of one approval", got)
	}
}
