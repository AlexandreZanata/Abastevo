//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	expenseapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fuelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	reviewpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/adapters"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const approvedField = "approved_company_centavos"

// partial is an approval that accepts less, with its reason.
func (x levelsFixture) partial(t *testing.T, sequence int, amount any) map[string]any {
	t.Helper()
	body := x.decision(t, "APPROVE", sequence)
	body[approvedField], body["reason"] = amount, "Two hours were private"
	return body
}

// submitted records one direct expense and opens its review.
func (x expenseState) submitted(t *testing.T, paid, company string) string {
	t.Helper()
	return x.submittedAs(t, "TOLL", paid, company)
}

func (x expenseState) submittedAs(t *testing.T, category, paid, company string) string {
	t.Helper()
	op := x.directOp(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["category"], p["paid_total"], p["company_amount"] = category, paid, company
	})
	ack, err := x.processDirect(t, x.syncFixtureState, op)
	x.directAccepted(t, op, ack, err)
	return op.Snapshot().Entity.ID
}

func (x levelsFixture) underReview(t *testing.T, opener matrixPerson, paid, company string) string {
	t.Helper()
	id := x.submitted(t, paid, company)
	x.call(t, opener, "/expenses/"+id+"/review/decide", x.decision(t, "OPEN", 1), 200, "", "")
	return id
}

func (x levelsFixture) expenseView(t *testing.T, p matrixPerson, id string) map[string]any {
	t.Helper()
	return x.valid(t, "EnterpriseExpenseReviewView", x.call(t, p, "/expenses/"+id+"/review/read", map[string]any{}, 200, "", ""))
}

// storedApproval is what every total reads: how many approvals and their amount.
func (x levelsFixture) storedApproval(t *testing.T, id string) (n int, amount int64) {
	t.Helper()
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*),COALESCE(sum(company_centavos),0)::bigint FROM org_expense_review_entries WHERE expense_id=$1 AND kind='APPROVE'`, id).Scan(&n, &amount); err != nil {
		t.Fatal(err)
	}
	return n, amount
}

func fieldNames(value any) string {
	return strings.Join(slices.Sorted(maps.Keys(value.(map[string]any))), " ")
}

// EMP-APPR-004, B-BR-EMP-750, 751 and 754: the approved amount is the cost in
// the budget and in what the company owes, once; what the author submitted
// stays readable; and the installed apps receive the answer that they know.
func TestPartialApprovalOfAnExpenseThroughCompanyHTTP(t *testing.T) {
	x := approvalLevelsFixture(t)
	fx := x.deviceFixtureState
	owner, finance := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	day := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600))
	x.call(t, owner, "/budgets/lines/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day.Format(time.DateOnly), "period_end": day.AddDate(0, 0, 1).Format(time.DateOnly), "dimension": "ORGANIZATION", "limit_centavos": "4000"}, 200, "", "")
	budget := func(consumed, pending, available string) {
		t.Helper()
		line := x.call(t, owner, "/budgets/lines/list", map[string]any{}, 200, "", "")["lines"].([]any)[0].(map[string]any)
		if line["consumed_centavos"] != consumed || line["pending_centavos"] != pending || line["available_centavos"] != available {
			t.Fatal("budget line", line["consumed_centavos"], line["pending_centavos"], line["available_centavos"])
		}
	}
	id := x.underReview(t, finance, "7420", "6010")
	path := "/expenses/" + id
	decide := func(body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return x.call(t, finance, path+"/review/decide", body, status, code, "")
	}
	budget("0", "6010", "4000")

	for _, amount := range []string{"0", "-1", "6011", "7420", "04000", "4000.5", "4e3", " 4000", "1000000000001", "99999999999999999999"} {
		decide(x.partial(t, 2, amount), 422, "VALIDATION_FAILED")
	}
	for _, amount := range []any{nil, "", 4000, true, []any{"4000"}} {
		decide(x.partial(t, 2, amount), 400, "MALFORMED")
	}
	unexplained := x.partial(t, 2, "4000")
	unexplained["reason"] = ""
	decide(unexplained, 422, "VALIDATION_FAILED")
	delete(unexplained, "reason")
	decide(unexplained, 422, "VALIDATION_FAILED")
	for _, kind := range []string{"RETURN", "REJECT", "OPEN"} {
		body := x.partial(t, 2, "4000")
		body["decision"] = kind
		decide(body, 422, "VALIDATION_FAILED")
	}
	// The line cannot hold all of it. It can hold what the company accepts.
	decide(x.decision(t, "APPROVE", 2), 409, "BUDGET_EXCEEDED")
	decide(x.partial(t, 2, "4001"), 409, "BUDGET_EXCEEDED")
	budget("0", "6010", "4000")
	approval := x.partial(t, 2, "4000")
	if got := x.valid(t, "EnterpriseExpenseReviewResult", decide(approval, 200, "")); got["state"] != "APPROVED" || got["sequence"] != float64(3) || got["replayed"] != false {
		t.Fatal("partial approval", got)
	}
	if got := decide(approval, 200, ""); got["sequence"] != float64(3) || got["replayed"] != true {
		t.Fatal("the approval did not replay", got)
	}
	for _, amount := range []any{"3999", "6010"} {
		other := maps.Clone(approval)
		other[approvedField] = amount
		decide(other, 409, "OPERATION_ID_REUSED")
	}
	full := maps.Clone(approval)
	delete(full, approvedField)
	decide(full, 409, "OPERATION_ID_REUSED")
	decide(x.partial(t, 3, "3000"), 409, "CONFLICT")
	if n, amount := x.storedApproval(t, id); n != 1 || amount != 4000 {
		t.Fatal("stored approval", n, amount)
	}
	budget("4000", "0", "0")

	// The reviewer reads both amounts and the reason.
	view := x.expenseView(t, finance, id)
	history := view["history"].([]any)
	last := history[2].(map[string]any)
	if view["paid_centavos"] != "7420" || view["company_centavos"] != "6010" || view[approvedField] != "4000" || view["approvals"] != nil || len(history) != 3 {
		t.Fatal("approved expense", view)
	}
	if last["kind"] != "APPROVE" || last["company_centavos"] != "6010" || last[approvedField] != "4000" || last["reason"] != "Two hours were private" {
		t.Fatal("approval in the history", last)
	}
	for _, entry := range history[:2] {
		if e := entry.(map[string]any); e["company_centavos"] != "6010" || e[approvedField] != nil {
			t.Fatal("an earlier entry changed", e)
		}
	}
	item := func(p matrixPerson, path string, body map[string]any) map[string]any {
		t.Helper()
		items := x.valid(t, "EnterpriseExpenseReviewPage", x.call(t, p, path, body, 200, "", ""))["items"].([]any)
		if len(items) != 1 {
			t.Fatal("listed expenses", items)
		}
		return items[0].(map[string]any)
	}
	for _, got := range []map[string]any{item(finance, "/expenses/review/list", map[string]any{"state": "APPROVED"}), item(author, "/expenses/mine/list", map[string]any{"history": true})} {
		if got["company_centavos"] != "6010" || got["paid_centavos"] != "7420" || got[approvedField] != "4000" {
			t.Fatal("listed amounts", got)
		}
	}

	// An app that does not ask receives exactly the fields it knows, with the
	// submitted share in every entry.
	const rootKeys = "asset_id attachments category company_centavos expense_id history paid_centavos payer reporting_day revision sequence state"
	const entryKeys = "category company_centavos kind paid_centavos payer reason recorded_at revision sequence state"
	for _, body := range []map[string]any{{}, {"include_approved_amount": false}} {
		own := x.valid(t, "EnterpriseExpenseReviewView", x.call(t, author, path+"/mine/read", body, 200, "", ""))
		if fieldNames(own) != rootKeys || own["company_centavos"] != "6010" || own["state"] != "APPROVED" {
			t.Fatal("the answer for the installed apps changed", own)
		}
		for _, entry := range own["history"].([]any) {
			if fieldNames(entry) != entryKeys || entry.(map[string]any)["company_centavos"] != "6010" {
				t.Fatal("the history for the installed apps changed", entry)
			}
		}
	}
	own := x.valid(t, "EnterpriseExpenseReviewView", x.call(t, author, path+"/mine/read", map[string]any{"include_approved_amount": true}, 200, "", ""))
	if last := own["history"].([]any)[2].(map[string]any); fieldNames(own) != approvedField+" "+rootKeys || own[approvedField] != "4000" || own["company_centavos"] != "6010" || last[approvedField] != "4000" || last["reason"] != "Two hours were private" {
		t.Fatal("the author does not see the decision", own)
	}
	for _, body := range []map[string]any{{"include_approved_amount": "true"}, {"include_approved": true}} {
		x.call(t, author, path+"/mine/read", body, 400, "MALFORMED", "")
	}
	x.call(t, finance, path+"/review/read", map[string]any{"include_approved_amount": true}, 400, "MALFORMED", "")
	x.call(t, finance, path+"/mine/read", map[string]any{"include_approved_amount": true}, 404, "NOT_FOUND", "")

	// The company owes what it approved and nothing else.
	owed := x.call(t, finance, "/reimbursements/list", map[string]any{}, 200, "", "")
	if items := owed["items"].([]any); owed["open_centavos"] != "4000" || len(items) != 1 || items[0].(map[string]any)["remaining_centavos"] != "4000" {
		t.Fatal("reimbursement owed", owed)
	}
	pay := func(revision int, amount string, status int, code string) {
		t.Helper()
		x.call(t, finance, "/reimbursements/"+id+"/pay", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "amount_centavos": amount, "paid_on": day.Format(time.DateOnly), "method": "TRANSFER", "note": "Synthetic transfer"}, status, code, "")
	}
	pay(1, "4001", 422, "VALIDATION_FAILED")
	pay(1, "4000", 200, "")
	pay(2, "1", 422, "VALIDATION_FAILED")
	if got := x.call(t, finance, "/reimbursements/"+id+"/read", map[string]any{}, 200, "", ""); got["state"] != "SETTLED" || got["remaining_centavos"] != "0" {
		t.Fatal("settled reimbursement", got)
	}
	// The signed receipt never changes, and the audit log holds no amount.
	var paid, company int64
	var leaks int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT paid_centavos,company_centavos,(SELECT count(*) FROM org_audit_events a WHERE a.target_id=e.id AND to_jsonb(a)::text~'[^0-9a-f.-](4000|6010)[^0-9a-f.-]') FROM org_expenses e WHERE id=$1`, id).Scan(&paid, &company, &leaks); err != nil || paid != 7420 || company != 6010 || leaks != 0 {
		t.Fatal("receipt or audit", paid, company, leaks, err)
	}

	// All of the share by its amount is an approval in full, without a reason.
	x.call(t, owner, "/budgets/lines/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day.AddDate(0, 0, 40).Format(time.DateOnly), "period_end": day.AddDate(0, 0, 41).Format(time.DateOnly), "dimension": "ORGANIZATION", "limit_centavos": "1"}, 200, "", "")
	nothing := x.underReview(t, finance, "900", "0")
	x.call(t, finance, "/expenses/"+nothing+"/review/decide", x.partial(t, 2, "0"), 422, "VALIDATION_FAILED", "")
	x.call(t, finance, "/expenses/"+nothing+"/review/decide", x.partial(t, 2, "1"), 422, "VALIDATION_FAILED", "")
	if got := x.call(t, finance, "/expenses/"+nothing+"/review/decide", x.decision(t, "APPROVE", 2), 200, "", ""); got["state"] != "APPROVED" {
		t.Fatal("an expense without a company share", got)
	}
	if got := x.expenseView(t, finance, nothing); got[approvedField] != nil || got["company_centavos"] != "0" {
		t.Fatal("an approval in full names an amount", got)
	}
}

// The full share by its amount needs no reason and leaves no trace of a cut.
func TestApprovalOfTheWholeShareByItsAmount(t *testing.T) {
	x := approvalLevelsFixture(t)
	finance := x.as(t, "FINANCE", "ORG")
	id := x.underReview(t, finance, "7420", "6010")
	body := x.decision(t, "APPROVE", 2)
	body[approvedField] = "6010"
	x.call(t, finance, "/expenses/"+id+"/review/decide", body, 200, "", "")
	if view := x.expenseView(t, finance, id); view[approvedField] != nil || view["history"].([]any)[2].(map[string]any)[approvedField] != nil {
		t.Fatal("an approval in full names an amount", view)
	}
	if n, amount := x.storedApproval(t, id); n != 1 || amount != 6010 {
		t.Fatal("stored approval", n, amount)
	}
}

// B-BR-EMP-751: the indicators and the files count the approved amount, and a
// file asked for before the approval does not.
func TestPartialApprovalInIndicatorsAndExports(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := expenseFixture(t)
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	opts := enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{51}, 32), Pool: fx.f.Runtime, Accounts: &accounts, ExportStorage: exportStorageConfig(t)}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, opts); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(opts)
	if err != nil {
		t.Fatal(err)
	}
	active := map[string]jobs.Handler{}
	for _, h := range handlers {
		active[h.Kind()] = h
	}
	dispatcher := jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Kind: exportpg.BuildKind, Handlers: active, WorkerID: "partial-approval-test", LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
	owner := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	post := func(path string, body map[string]any, status int) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, owner, "/v1/orgs/"+x.scope.OrgID().String()+path, body, status, "", "", nil)
	}
	figures := func() map[string]any {
		t.Helper()
		out := map[string]any{}
		for _, entry := range post("/intelligence/kpis/overview", map[string]any{"dimension": "ORG", "include_pending": false}, 200)["overview"].(map[string]any)["values"].([]any) {
			item := entry.(map[string]any)
			out[item["indicator_id"].(string)] = item["display_value"]
		}
		return out
	}
	build := func(kind string) []byte {
		t.Helper()
		id := post("/reports/exports/request", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": kind, "parameters": map[string]any{}}, 202)["export"].(map[string]any)["export_id"].(string)
		if found, err := dispatcher.RunOnce(t.Context()); err != nil || !found {
			t.Fatal("export worker", found, err)
		}
		grant := post("/reports/exports/"+id+"/access", map[string]any{}, 200)
		data, err := base64.StdEncoding.DecodeString(post("/reports/exports/"+id+"/content", map[string]any{"capability": grant["capability"]}, 200)["content_base64"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	rows := func() [][]string {
		t.Helper()
		records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(build("fin.accounting_competence.csv")), "\ufeff"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return records[1:]
	}
	part, whole := x.submittedAs(t, "MAINTENANCE", "7420", "6010"), x.submitted(t, "1250", "1250")
	decide := func(id, kind string, sequence int, more map[string]any) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "decision": kind}
		maps.Copy(body, more)
		post("/expenses/"+id+"/review/decide", body, 200)
	}
	decide(part, "OPEN", 1, nil)
	decide(whole, "OPEN", 1, nil)
	if got := rows(); len(got) != 0 {
		t.Fatal("a cost under review was exported", got)
	}
	decide(part, "APPROVE", 2, map[string]any{approvedField: "4000", "reason": "Two hours were private"})
	decide(whole, "APPROVE", 2, nil)
	if got := figures(); got["IND-008"] != "5250" || got["IND-011"] != "4000" || got["IND-013"] != "0" {
		t.Fatal("indicators", got)
	}
	var amounts []string
	for _, row := range rows() {
		amounts = append(amounts, row[7]+"/"+row[8]+"/"+row[9])
	}
	slices.Sort(amounts)
	if strings.Join(amounts, " ") != "1250/1250/APPROVED 7420/4000/APPROVED" {
		t.Fatal("exported amounts", amounts)
	}
	if !bytes.Contains(build("rpt.period_summary.pdf"), []byte("Approved operating cost: 5250 centavos")) {
		t.Fatal("the summary of the period counts another amount")
	}
}

// B-BR-EMP-752: the limits judge the submitted share, and an amount only goes
// down from one approval to the next.
func TestPartialApprovalThroughSeveralPeople(t *testing.T) {
	x := approvalLevelsFixture(t)
	owner, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 1000, 3000), 200, "", "")
	decide := func(p matrixPerson, id string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return x.valid(t, map[bool]string{true: "EnterpriseExpenseReviewResult", false: "EnterpriseError"}[status == 200], x.call(t, p, "/expenses/"+id+"/review/decide", body, status, code, ""))
	}
	given := func(p matrixPerson, id string) []any {
		t.Helper()
		return x.expenseView(t, p, id)["approvals"].(map[string]any)["given"].([]any)
	}
	counted := func(id string, n int, amount int64) {
		t.Helper()
		if gotN, got := x.storedApproval(t, id); gotN != n || got != amount {
			t.Fatal("counted approvals", gotN, got)
		}
	}
	// An amount below the limit does not save the second person.
	id := x.underReview(t, finance, "2500", "2000")
	step := x.partial(t, 2, "900")
	if got := decide(finance, id, step, 200, ""); got["state"] != "IN_REVIEW" || got["approval_step"] != float64(1) {
		t.Fatal("one person closed a cost that needs two", got)
	}
	if got := decide(finance, id, step, 200, ""); got["approval_step"] != float64(1) || got["replayed"] != true {
		t.Fatal("the first approval did not replay", got)
	}
	counted(id, 0, 0)
	// The next person sees the amount and why, and it is not yet the cost.
	view := x.expenseView(t, approver, id)
	if first := given(approver, id)[0].(map[string]any); first[approvedField] != "900" || first["reason"] != "Two hours were private" || view[approvedField] != nil || view["company_centavos"] != "2000" {
		t.Fatal("the amount of the first approval", view)
	}
	own := x.call(t, author, "/expenses/"+id+"/mine/read", map[string]any{"include_approved_amount": true}, 200, "", "")
	if own["approvals"] != nil || own[approvedField] != nil || own["state"] != "IN_REVIEW" {
		t.Fatal("the author sees an approval that is not the decision", own)
	}
	decide(approver, id, x.decision(t, "APPROVE", 2), 409, "CONFLICT")
	for _, amount := range []string{"901", "1999", "2000"} {
		decide(approver, id, x.partial(t, 2, amount), 409, "CONFLICT")
	}
	decide(approver, id, x.partial(t, 2, "2001"), 422, "VALIDATION_FAILED")
	silent := x.partial(t, 2, "900")
	delete(silent, "reason")
	decide(approver, id, silent, 422, "VALIDATION_FAILED")
	if len(given(approver, id)) != 1 {
		t.Fatal("a refused approval was kept")
	}
	if got := decide(approver, id, x.partial(t, 2, "900"), 200, ""); got["state"] != "APPROVED" || got["sequence"] != float64(3) {
		t.Fatal("last approval", got)
	}
	counted(id, 1, 900)
	if view := x.expenseView(t, owner, id); view[approvedField] != "900" || view["approvals"].(map[string]any)["given"].([]any)[0].(map[string]any)[approvedField] != "900" {
		t.Fatal("closed review", view)
	}

	// In full, then less, then still less: the last one counts.
	high := x.underReview(t, finance, "5000", "3000")
	decide(finance, high, x.decision(t, "APPROVE", 2), 200, "")
	decide(approver, high, x.partial(t, 2, "2500"), 200, "")
	if steps := given(owner, high); steps[0].(map[string]any)[approvedField] != nil || steps[1].(map[string]any)[approvedField] != "2500" {
		t.Fatal("steps", steps)
	}
	decide(owner, high, x.decision(t, "APPROVE", 2), 409, "CONFLICT")
	decide(owner, high, x.partial(t, 2, "2501"), 409, "CONFLICT")
	decide(owner, high, x.partial(t, 2, "2400"), 200, "")
	counted(high, 1, 2400)

	// A lower amount in the middle binds the next step as well.
	middle := x.underReview(t, finance, "5000", "3000")
	decide(finance, middle, x.partial(t, 2, "2000"), 200, "")
	decide(approver, middle, x.decision(t, "APPROVE", 2), 409, "CONFLICT")
	decide(approver, middle, x.partial(t, 2, "2000"), 200, "")
	decide(owner, middle, x.partial(t, 2, "2000"), 200, "")
	counted(middle, 1, 2000)

	// A corrected version starts again without the earlier amounts.
	returned := x.underReview(t, finance, "2500", "2000")
	decide(finance, returned, x.partial(t, 2, "900"), 200, "")
	decide(approver, returned, x.decision(t, "RETURN", 2), 200, "")
	x.call(t, author, "/expenses/"+returned+"/mine/resubmit", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "category": "TOLL", "payer": "EMPLOYEE", "paid_centavos": "2500", "company_centavos": "1500"}, 200, "", "")
	decide(finance, returned, x.decision(t, "OPEN", 4), 200, "")
	decide(finance, returned, x.decision(t, "APPROVE", 5), 200, "")
	decide(approver, returned, x.decision(t, "APPROVE", 5), 200, "")
	counted(returned, 1, 1500)

	// A limit that is gone does not bring the full amount back.
	open := x.underReview(t, finance, "2500", "2000")
	decide(finance, open, x.partial(t, 2, "900"), 200, "")
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 1, 0, 0), 200, "", "")
	decide(approver, open, x.decision(t, "APPROVE", 2), 409, "CONFLICT")
	decide(approver, open, x.partial(t, 2, "800"), 200, "")
	counted(open, 1, 800)
}

// Two people at once, one of them in full: whatever the order, the amount that
// somebody lowered never comes back, and one approval counts.
func TestConcurrentPartialApprovals(t *testing.T) {
	x := approvalLevelsFixture(t)
	owner, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	type attempt struct {
		who  matrixPerson
		body map[string]any
	}
	together := func(id string, attempts ...attempt) []int {
		t.Helper()
		statuses := make([]int, len(attempts))
		start := make(chan struct{})
		var wait sync.WaitGroup
		for i, a := range attempts {
			wait.Go(func() {
				<-start
				statuses[i] = levelsPost(x.router, a.who, x.base+"/expenses/"+id+"/review/decide", a.body)
			})
		}
		close(start)
		wait.Wait()
		return statuses
	}
	// One person is enough: one of the two amounts counts.
	for range 3 {
		id := x.underReview(t, finance, "2500", "2000")
		got := together(id, attempt{finance, x.partial(t, 2, "900")}, attempt{approver, x.decision(t, "APPROVE", 2)})
		want := int64(900)
		if got[1] == 200 {
			want = 2000
		}
		if n, amount := x.storedApproval(t, id); got[0]+got[1] != 200+409 || n != 1 || amount != want {
			t.Fatal("two decisions at once", got, n, amount)
		}
	}
	// The same delivery twice is one approval.
	id := x.underReview(t, finance, "2500", "2000")
	twice := x.partial(t, 2, "900")
	if got := together(id, attempt{finance, twice}, attempt{finance, twice}); got[0] != 200 || got[1] != 200 {
		t.Fatal("a repeated delivery", got)
	}
	if n, amount := x.storedApproval(t, id); n != 1 || amount != 900 {
		t.Fatal("a repeated delivery counted", n, amount)
	}
	// Two people are needed. In full first: both count and the lower one wins.
	// Lower first: the approval in full conflicts and the review stays open.
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 1000, 0), 200, "", "")
	for range 4 {
		id := x.underReview(t, finance, "2500", "2000")
		got := together(id, attempt{finance, x.partial(t, 2, "900")}, attempt{approver, x.decision(t, "APPROVE", 2)})
		n, amount := x.storedApproval(t, id)
		if got[0] != 200 || !(got[1] == 200 && n == 1 && amount == 900 || got[1] == 409 && n == 0) {
			t.Fatal("two approvals at once", got, n, amount)
		}
	}
}

// recorded writes one row of the review with its audit event, below every rule
// of the application.
func (x expenseState) recorded(t *testing.T, account, target, id, kind, statement string, args ...any) error {
	t.Helper()
	catalog, err := audit.NewCatalog(append(expensepg.ReviewAuditDefinitions(), fuelpg.ReviewAuditDefinitions()...))
	if err != nil {
		t.Fatal(err)
	}
	operation := onboardingID(t)
	event := audit.Event{OperationID: operation, ActorID: account, Action: target + "." + strings.ToLower(kind), TargetType: target, TargetID: id, RequestHash: strings.Repeat("a", 64)}
	return database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		_, err := auditpg.NewStore(x.f.Runtime, catalog).RecordChangeTx(t.Context(), tx, x.scope, event, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement, append([]any{x.scope.OrgID().String(), id, operation}, args...)...)
			return err
		})
		return err
	})
}

const (
	rawEntry = `INSERT INTO org_expense_review_entries(org_id,expense_id,operation_id,sequence,revision,kind,state,reason,actor_membership_id,category,payer,paid_centavos,company_centavos)
 SELECT $1::uuid,$2::uuid,$3::uuid,$4,1,$5,$6,$7,$8::uuid,e.category,e.payer,e.paid_centavos,$9 FROM org_expenses e WHERE e.id=$2::uuid`
	rawStep = `INSERT INTO org_approval_steps(org_id,source_kind,source_id,operation_id,revision,sequence,step,reason,warning_notes,actor_membership_id,approved_centavos)
 VALUES($1::uuid,'EXPENSE',$2::uuid,$3::uuid,1,2,$4,$5,'{}',$6::uuid,$7)`
)

// B-BR-EMP-753: the database refuses each amount that the rules refuse.
func TestTheDatabaseHoldsTheApprovedAmount(t *testing.T) {
	x := approvalLevelsFixture(t)
	owner, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	const why = "Two hours were private"
	entry := func(p matrixPerson, id, kind, state, reason string, company int64) error {
		t.Helper()
		return x.recorded(t, p.account, "expense.review", id, kind, rawEntry, 3, kind, state, reason, p.member, company)
	}
	step := func(p matrixPerson, id string, number int, reason string, approved any) error {
		t.Helper()
		return x.recorded(t, p.account, "expense.review", id, "APPROVE", rawStep, number, reason, p.member, approved)
	}
	refused := func(err error, constraint string) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23514" || pe.ConstraintName != constraint {
			t.Fatalf("got %v, want a refusal by %q", err, constraint)
		}
	}
	id := x.underReview(t, finance, "2500", "2000")
	refused(entry(finance, id, "APPROVE", "APPROVED", why, 0), "")
	refused(entry(finance, id, "APPROVE", "APPROVED", why, -1), "")
	refused(entry(finance, id, "APPROVE", "APPROVED", why, 2001), "")
	refused(entry(finance, id, "APPROVE", "APPROVED", "", 900), "")
	refused(entry(finance, id, "RETURN", "RETURNED", why, 900), "")
	refused(entry(finance, id, "REJECT", "REJECTED", why, 900), "")
	if err := entry(finance, id, "APPROVE", "APPROVED", why, 1); err != nil {
		t.Fatal("one centavo", err)
	}
	none := x.underReview(t, finance, "2500", "0")
	refused(entry(finance, none, "APPROVE", "APPROVED", why, 1), "")

	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 1000, 2000), 200, "", "")
	held := x.underReview(t, finance, "2500", "2000")
	// The submitted share needs three people, whatever amount is approved.
	refused(entry(finance, held, "APPROVE", "APPROVED", why, 900), "org_approval_levels")
	refused(step(finance, held, 1, why, 0), "org_approval_steps_amount")
	refused(step(finance, held, 1, "", 900), "org_approval_steps_amount")
	refused(step(finance, held, 1, why, 2000), "org_approval_amount")
	refused(step(finance, held, 1, why, 2001), "org_approval_amount")
	if err := step(finance, held, 1, why, 900); err != nil {
		t.Fatal("first step", err)
	}
	refused(entry(approver, held, "APPROVE", "APPROVED", why, 900), "org_approval_levels")
	refused(step(approver, held, 2, "", nil), "org_approval_amount")
	refused(step(approver, held, 2, why, 901), "org_approval_amount")
	if err := step(approver, held, 2, why, 850); err != nil {
		t.Fatal("second step", err)
	}
	refused(entry(owner, held, "APPROVE", "APPROVED", "", 2000), "org_approval_amount")
	refused(entry(owner, held, "APPROVE", "APPROVED", why, 851), "org_approval_amount")
	if err := entry(owner, held, "APPROVE", "APPROVED", why, 850); err != nil {
		t.Fatal("last approval", err)
	}
	// A fueling is approved as it is.
	fuelingRightsSince(t, x.f, x.scope.OrgID().String(), time.Hour)
	fueling := x.fueling(t, finance, "95000")
	statement := strings.Replace(rawStep, "'EXPENSE'", "'FUELING'", 1)
	refused(x.recorded(t, finance.account, "fueling.review", fueling, "APPROVE", statement, 1, why, finance.member, 900), "org_approval_steps_amount")
	for _, statement := range []string{`UPDATE org_approval_steps SET approved_centavos=1`, `UPDATE org_expense_review_entries SET company_centavos=1`} {
		if err := unitSchemaExec(t, x.legalFixtureState, statement); err == nil {
			t.Fatal("the history accepts", statement)
		}
	}
}

// earlierExpenseImage decides as an application image that knows neither the
// approved amount nor the levels.
func (x levelsFixture) earlierExpenseImage(t *testing.T) func(p matrixPerson, id string) error {
	t.Helper()
	fx := x.deviceFixtureState
	catalog, err := audit.NewCatalog(expensepg.ReviewAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	pool := fx.f.RuntimePool(t, 2)
	store := expensepg.ReviewStore{Pool: pool, Audit: auditpg.NewStore(pool, catalog), Periods: reviewpg.PeriodGate{},
		Authority: orgpg.ExpenseReviewAuthority{Memberships: fx.store.Memberships, Roles: fx.store.Roles, Capabilities: fx.flags, Structure: &orgpg.ResourceStructure{Kind: orgpg.ExpenseReviewStructure, Pool: pool}}}
	return func(p matrixPerson, id string) error {
		_, _, err := store.WriteReview(t.Context(), fx.scope, orgapp.CompanyActor{AccountID: p.account, SessionID: p.session}, p.member, expenseapp.ReviewDecide, id, onboardingID(t), expenseapp.ReviewInput{Decision: review.Approve, ExpectedSequence: 2})
		return err
	}
}

// An image without the amount approves in full, as before, and cannot raise
// what somebody lowered.
func TestAnEarlierImageApprovesAnExpenseInFull(t *testing.T) {
	x := approvalLevelsFixture(t)
	owner, finance, approver := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG"), x.as(t, "APPROVER", "ORG")
	approve := x.earlierExpenseImage(t)
	plain := x.underReview(t, finance, "2500", "2000")
	if err := approve(finance, plain); err != nil {
		t.Fatal("an earlier image cannot approve", err)
	}
	if view := x.expenseView(t, finance, plain); view["state"] != "APPROVED" || view[approvedField] != nil {
		t.Fatal("an approval of an earlier image", view)
	}
	x.call(t, owner, "/approvals/policy/save", x.limits(t, 0, 1000, 0), 200, "", "")
	whole, lowered := x.underReview(t, finance, "2500", "2000"), x.underReview(t, finance, "2500", "2000")
	x.call(t, finance, "/expenses/"+whole+"/review/decide", x.decision(t, "APPROVE", 2), 200, "", "")
	if err := approve(approver, whole); err != nil {
		t.Fatal("an earlier image cannot give the last approval in full", err)
	}
	x.call(t, finance, "/expenses/"+lowered+"/review/decide", x.partial(t, 2, "900"), 200, "", "")
	var refused *pgconn.PgError
	if err := approve(approver, lowered); !errors.As(err, &refused) || refused.Code != "23514" || refused.ConstraintName != "org_approval_amount" {
		t.Fatal("an earlier image raised the amount", err)
	}
	if n, _ := x.storedApproval(t, lowered); n != 0 {
		t.Fatal("the refused approval stayed")
	}
}

// A failed upgrade leaves the previous functions and column set, the reviews
// stay as they were, and the previous image accepts the new head.
func TestPartialApprovalUpgradeKeepsReviews(t *testing.T) {
	const migration = "000350_organization_partial_approval.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_expense_review_entries,org_approval_steps,org_approval_policies,org_audit_events TO "+role+
		";GRANT UPDATE ON org_budget_lines TO "+role+";GRANT SELECT ON org_finance_periods,org_budget_lines,org_budget_facts,org_settings_heads,org_settings_versions,org_delegations TO "+role+
		";GRANT EXECUTE ON FUNCTION org_approval_levels(uuid,bigint),org_approval_giver(uuid,uuid),org_approval_people(uuid,text,uuid,bigint) TO "+role); err != nil {
		t.Fatal(err)
	}
	entry := func(id, kind, state, reason string, sequence int, company int64) {
		t.Helper()
		if err := x.recorded(t, x.actor.AccountID, "expense.review", id, kind, rawEntry, sequence, kind, state, reason, x.legalFixtureState.member, company); err != nil {
			t.Fatal(kind, err)
		}
	}
	closed, open := x.submitted(t, "2500", "2000"), x.submitted(t, "2500", "2000")
	entry(closed, "OPEN", "IN_REVIEW", "", 2, 2000)
	entry(closed, "APPROVE", "APPROVED", "", 3, 2000)
	entry(open, "OPEN", "IN_REVIEW", "", 2, 2000)
	image := func() string {
		t.Helper()
		var v string
		if err := f.Admin.QueryRow(ctx, `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(r) ORDER BY expense_id,sequence) FROM org_expense_review_entries r),(SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM org_expenses e))::text`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	const guards = `SELECT string_agg(md5(pg_get_functiondef(p.oid)),',' ORDER BY p.proname)||(SELECT count(*) FROM pg_attribute WHERE attrelid='org_approval_steps'::regclass AND attnum>0 AND NOT attisdropped) FROM pg_proc p WHERE p.proname IN('org_expense_review_source','org_approval_step_guard','org_review_levels_guard')`
	schema := func() (v string) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, guards).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before, source := image(), schema()
	dsn := migratorRole(t, f, "_partial", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;ALTER TABLE org_approval_steps OWNER TO $role;ALTER FUNCTION org_expense_review_source() OWNER TO $role;ALTER FUNCTION org_approval_step_guard() OWNER TO $role;ALTER FUNCTION org_review_levels_guard() OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	if schema() != source || image() != before {
		t.Fatal("the failed migration changed the prior image")
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	maps.Copy(current, previous)
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000350" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if schema() == source || image() != before {
		t.Fatal("the upgrade changed a stored review or left a guard behind")
	}
	// A review opened before the upgrade is decided after it, with an amount.
	entry(open, "APPROVE", "APPROVED", "Two hours were private", 3, 900)
}
