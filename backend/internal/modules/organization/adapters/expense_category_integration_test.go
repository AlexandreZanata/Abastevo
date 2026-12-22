//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	expensepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func categoryBody(t *testing.T, action string, fields map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": action}
	maps.Copy(body, fields)
	return body
}

func (x splitFixture) category(t *testing.T, p matrixPerson, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	permission := ""
	if code == "FORBIDDEN" {
		permission = "org.settings.manage"
	}
	return x.valid(t, map[bool]string{true: "EnterpriseExpenseCategorySaved", false: "EnterpriseError"}[status == 200], x.call(t, p, "/expense-categories/save", body, status, code, permission))
}

// created adds a category and answers its identifier.
func (x splitFixture) created(t *testing.T, category, name string) string {
	t.Helper()
	return x.category(t, x.owner, categoryBody(t, "CREATE", map[string]any{"category": category, "name": name}), 200, "")["category_id"].(string)
}

// catalogue lists each category as fixed one, name, version and state.
func (x splitFixture) catalogue(t *testing.T) (out []string) {
	t.Helper()
	for _, v := range x.valid(t, "EnterpriseExpenseCategories", x.call(t, x.owner, "/expense-categories/list", map[string]any{}, 200, "", ""))["items"].([]any) {
		c := v.(map[string]any)
		out = append(out, fmt.Sprintf("%s %s %v %s", c["category"], c["name"], c["category_version"], c["state"]))
	}
	return out
}

// choice names the third entry of the review, or another one through edit.
func choice(t *testing.T, sequence, revision int, id string, version int) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence, "choice_revision": revision, "category_id": id}
	if version != 0 {
		body["category_version"] = version
	}
	return body
}

func (x splitFixture) choose(t *testing.T, p matrixPerson, id string, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	permission := ""
	if code == "FORBIDDEN" {
		permission = "exp.expense.review"
	}
	return x.valid(t, map[bool]string{true: "EnterpriseExpenseCategoryChosen", false: "EnterpriseError"}[status == 200], x.call(t, p, "/expenses/"+id+"/category/set", body, status, code, permission))
}

func (x splitFixture) chosen(t *testing.T, p matrixPerson, id string) (view map[string]any, now string, options []string) {
	t.Helper()
	view = x.valid(t, "EnterpriseExpenseCategoryView", x.call(t, p, "/expenses/"+id+"/category/read", map[string]any{}, 200, "", ""))
	for _, v := range view["choices"].([]any) {
		if c := v.(map[string]any); c["in_effect"] == true {
			now = c["name"].(string)
		}
	}
	for _, v := range view["options"].([]any) {
		options = append(options, v.(map[string]any)["name"].(string))
	}
	return view, now, options
}

// opened is an expense under a fixed category whose review began.
func (x splitFixture) opened(t *testing.T, category, amount string) string {
	t.Helper()
	id := x.submittedAs(t, category, amount, amount)
	x.call(t, x.finance, "/expenses/"+id+"/review/decide", x.decision(t, "OPEN", 1), 200, "", "")
	return id
}

// EMP-EXP-003, B-BR-EMP-810 and 811: the catalogue of the company.
func TestExpenseCategoriesThroughCompanyHTTP(t *testing.T) {
	x := expenseSplitFixture(t)
	if got := x.catalogue(t); got != nil {
		t.Fatal("a new company", got)
	}
	first := categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "  Lavagem   rápida "})
	got := x.category(t, x.owner, first, 200, "")
	wash := got["category_id"].(string)
	if wash != first["operation_id"] || got["category_version"] != float64(1) || got["replayed"] != false {
		t.Fatal("created", got)
	}
	if got := x.category(t, x.owner, first, 200, ""); got["category_id"] != wash || got["replayed"] != true {
		t.Fatal("replay", got)
	}
	reused := maps.Clone(first)
	reused["name"] = "Pneus"
	x.category(t, x.owner, reused, 409, "OPERATION_ID_REUSED")
	on := func(version int, more map[string]any) map[string]any {
		fields := map[string]any{"category_id": wash, "category_version": version}
		maps.Copy(fields, more)
		return fields
	}
	for name, body := range map[string]map[string]any{
		"no name":             categoryBody(t, "CREATE", map[string]any{"category": "OTHER"}),
		"long name":           categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": strings.Repeat("é", 61)}),
		"invisible character": categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "Lavagem\u200b"}),
		"fuel":                categoryBody(t, "CREATE", map[string]any{"category": "FUEL", "name": "Aditivo"}),
		"new with a version":  categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "Pneus", "category_version": 1}),
		"another fixed one":   categoryBody(t, "RENAME", on(1, map[string]any{"name": "Lavagem", "category": "TOLL"})),
		"no change":           categoryBody(t, "RENAME", on(1, map[string]any{"name": "Lavagem rápida"})),
		"unknown action":      categoryBody(t, "RESTORE", on(1, nil)),
		"without version":     categoryBody(t, "RETIRE", map[string]any{"category_id": wash}),
		"not an identifier":   categoryBody(t, "RETIRE", map[string]any{"category_id": "wash", "category_version": 1}),
		"revision":            categoryBody(t, "RETIRE", on(1, map[string]any{"revision": 1})),
	} {
		t.Run(name, func(t *testing.T) { x.category(t, x.owner, body, 422, "VALIDATION_FAILED") })
	}
	// The panel says that the name is in use, so the answer names the field.
	taken := func(body map[string]any) {
		t.Helper()
		if status, answer := levelsAnswer(x.router, x.owner, x.base+"/expense-categories/save", body); status != 422 || !strings.Contains(answer, `"details":[{"field":"name","code":"DUPLICATE"}]`) {
			t.Fatal("a name in use", body, status, answer)
		}
	}
	taken(categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "Lavagem rápida"}))
	taken(categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "LAVAGEM  RÁPIDA"}))
	taken(categoryBody(t, "CREATE", map[string]any{"category": "TOLL", "name": "lavagem rápida"}))
	x.category(t, x.owner, categoryBody(t, "RENAME", map[string]any{"category_id": onboardingID(t), "category_version": 1, "name": "Pneus"}), 404, "NOT_FOUND")

	tyres := x.created(t, "MAINTENANCE", "Pneus")
	taken(categoryBody(t, "RENAME", on(1, map[string]any{"name": "PNEUS"})))
	// The same name in another case is a new version, not another category.
	x.category(t, x.owner, categoryBody(t, "RENAME", on(1, map[string]any{"name": "Lavagem Rápida"})), 200, "")
	x.category(t, x.owner, categoryBody(t, "RENAME", on(1, map[string]any{"name": "Lava"})), 409, "CONFLICT")
	x.category(t, x.owner, categoryBody(t, "RETIRE", on(1, nil)), 409, "CONFLICT")
	x.category(t, x.owner, categoryBody(t, "RETIRE", on(2, nil)), 200, "")
	x.category(t, x.owner, categoryBody(t, "RETIRE", on(3, nil)), 422, "VALIDATION_FAILED")
	x.category(t, x.owner, categoryBody(t, "RENAME", on(3, map[string]any{"name": "Lava"})), 422, "VALIDATION_FAILED")
	// Its name is free, for a different category.
	if again := x.created(t, "TOLL", "Lavagem rápida"); again == wash {
		t.Fatal("a retired category came back")
	}
	if got := x.catalogue(t); !slices.Equal(got, []string{"TOLL Lavagem rápida 1 ACTIVE", "MAINTENANCE Pneus 1 ACTIVE", "OTHER Lavagem Rápida 3 RETIRED"}) {
		t.Fatal("catalogue", got, tyres)
	}
	var events, names int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE to_jsonb(a)::text ILIKE '%lavagem%') FROM org_audit_events a WHERE target_id=$1 AND action='expense.category.changed' AND target_type='expense.category'`, wash).Scan(&events, &names); err != nil || events != 3 || names != 0 {
		t.Fatal("audit", events, names, err)
	}

	// Who sets the rules of the company, over all of it.
	for _, role := range []string{"FINANCE", "AUDITOR", "FLEET_MANAGER", "SUPERVISOR", "DRIVER"} {
		p := x.as(t, role, "ORG")
		x.call(t, p, "/expense-categories/list", map[string]any{}, 403, "FORBIDDEN", "org.settings.manage")
		x.category(t, p, categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "Taxa " + role}), 403, "FORBIDDEN")
	}
	admin := x.as(t, "ADMIN", "ORG")
	x.category(t, admin, categoryBody(t, "RETIRE", map[string]any{"category_id": tyres, "category_version": 1}), 200, "")

	// At most 100 active ones; the retired ones do not count.
	org := x.scope.OrgID().String()
	if _, err := x.f.Admin.Exec(t.Context(), `BEGIN;SET LOCAL session_replication_role=replica;
 INSERT INTO org_expense_categories(org_id,id,version,category,name,state,operation_id,actor_membership_id) SELECT '`+org+`',gen_random_uuid(),1,'OTHER','Synthetic '||i,'ACTIVE',gen_random_uuid(),'`+x.owner.member+`' FROM generate_series(1,98) i;COMMIT`); err != nil {
		t.Fatal(err)
	}
	last := x.created(t, "OTHER", "Pedágio de balsa")
	x.category(t, x.owner, categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": "Uma a mais"}), 403, "LIMIT_REACHED")
	x.category(t, x.owner, categoryBody(t, "RENAME", map[string]any{"category_id": last, "category_version": 1, "name": "Balsa"}), 200, "")
	x.category(t, x.owner, categoryBody(t, "RETIRE", map[string]any{"category_id": last, "category_version": 2}), 200, "")
	x.created(t, "OTHER", "Uma a mais")
	if got := x.catalogue(t); len(got) != 103 || !strings.HasSuffix(got[99], " ACTIVE") || got[100] != "OTHER Balsa 3 RETIRED" {
		t.Fatal("a full catalogue", len(got), got[99:])
	}
	// Another company starts without them.
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	outsider := x.owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, x.owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + other.scope.OrgID().String()
	if got := matrixCall(t, x.deviceFixtureState, x.router, outsider, base+"/expense-categories/list", map[string]any{}, 200, "", "", nil); len(got["items"].([]any)) != 0 {
		t.Fatal("another company reads the catalogue", got)
	}
	matrixCall(t, x.deviceFixtureState, x.router, outsider, base+"/expense-categories/save", categoryBody(t, "RETIRE", map[string]any{"category_id": tyres, "category_version": 2}), 404, "NOT_FOUND", "", nil)
}

// B-BR-EMP-812 to 814: the reviewer sets it, the record keeps it and nothing
// that counts by the fixed category moves.
func TestCompanyCategoryOfAnExpense(t *testing.T) {
	x := expenseSplitFixture(t)
	wash, tyres, ferry := x.created(t, "OTHER", "Lavagem"), x.created(t, "OTHER", "Pneus"), x.created(t, "TOLL", "Balsa")
	id := x.opened(t, "OTHER", "4310")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	own := func() string {
		t.Helper()
		return fieldNames(x.call(t, author, "/expenses/"+id+"/mine/read", map[string]any{}, 200, "", ""))
	}
	reviewFields, authorFields := fieldNames(x.expenseView(t, x.finance, id)), own()
	view, now, options := x.chosen(t, x.finance, id)
	if view["category"] != "OTHER" || view["sequence"] != float64(2) || view["choice_revision"] != float64(0) || now != "" || !slices.Equal(options, []string{"Lavagem", "Pneus"}) {
		t.Fatal("before a choice", view)
	}
	for name, body := range map[string]map[string]any{
		"another fixed category": choice(t, 2, 0, ferry, 1),
		"not of the company":     choice(t, 2, 0, onboardingID(t), 1),
		"not an identifier":      choice(t, 2, 0, "Lavagem", 1),
		"without version":        choice(t, 2, 0, wash, 0),
		"removal with a version": choice(t, 2, 0, "NONE", 1),
	} {
		t.Run(name, func(t *testing.T) { x.choose(t, x.finance, id, body, 422, "VALIDATION_FAILED") })
	}
	missing := choice(t, 2, 0, wash, 1)
	delete(missing, "choice_revision")
	x.choose(t, x.finance, id, missing, 422, "VALIDATION_FAILED")
	x.choose(t, x.finance, id, choice(t, 1, 0, wash, 1), 409, "CONFLICT")
	x.choose(t, x.finance, id, choice(t, 2, 1, wash, 1), 409, "CONFLICT")
	x.choose(t, x.finance, id, choice(t, 2, 0, "NONE", 0), 409, "CONFLICT")

	first := choice(t, 2, 0, wash, 1)
	if got := x.choose(t, x.finance, id, first, 200, ""); got["choice_revision"] != float64(1) || got["replayed"] != false {
		t.Fatal("choice", got)
	}
	if got := x.choose(t, x.finance, id, first, 200, ""); got["choice_revision"] != float64(1) || got["replayed"] != true {
		t.Fatal("replay", got)
	}
	reused := maps.Clone(first)
	reused["category_id"] = tyres
	x.choose(t, x.finance, id, reused, 409, "OPERATION_ID_REUSED")
	x.choose(t, x.finance, id, choice(t, 2, 1, wash, 1), 422, "VALIDATION_FAILED")

	// The approval, a new name and the end of the category change no record.
	day := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600))
	line := x.call(t, x.owner, "/budgets/lines/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": day.AddDate(0, 0, -1).Format(time.DateOnly), "period_end": day.AddDate(0, 0, 2).Format(time.DateOnly),
		"dimension": "ORGANIZATION", "category": "OTHER", "limit_centavos": "9000"}, 200, "", "")["line_id"].(string)
	x.call(t, x.finance, "/expenses/"+id+"/review/decide", x.decision(t, "APPROVE", 2), 200, "", "")
	x.consumes(t, "with a company category", map[string]string{line: "4310"})
	x.category(t, x.owner, categoryBody(t, "RENAME", map[string]any{"category_id": wash, "category_version": 1, "name": "Lavagem completa"}), 200, "")
	if _, now, options := x.chosen(t, x.owner, id); now != "Lavagem" || !slices.Equal(options, []string{"Lavagem completa", "Pneus"}) {
		t.Fatal("a rename changed an old record", now, options)
	}
	x.choose(t, x.finance, id, choice(t, 3, 1, wash, 1), 409, "CONFLICT")
	x.category(t, x.owner, categoryBody(t, "RETIRE", map[string]any{"category_id": wash, "category_version": 2}), 200, "")
	x.choose(t, x.finance, id, choice(t, 3, 1, wash, 2), 409, "CONFLICT")
	x.choose(t, x.finance, id, choice(t, 3, 1, wash, 3), 422, "VALIDATION_FAILED")
	if _, now, options := x.chosen(t, x.finance, id); now != "Lavagem" || !slices.Equal(options, []string{"Pneus"}) {
		t.Fatal("a retired category left the record", now, options)
	}
	// Corrected by another reviewer, and removed.
	x.choose(t, x.owner, id, choice(t, 3, 1, tyres, 1), 200, "")
	x.choose(t, x.owner, id, choice(t, 3, 2, "NONE", 0), 200, "")
	x.choose(t, x.owner, id, choice(t, 3, 3, "NONE", 0), 409, "CONFLICT")
	view, now, _ = x.chosen(t, x.finance, id)
	history := view["choices"].([]any)
	if now != "" || len(history) != 3 || history[0].(map[string]any)["name"] != "Lavagem" || history[1].(map[string]any)["name"] != "Pneus" || history[2].(map[string]any)["name"] != nil {
		t.Fatal("history", view)
	}
	x.consumes(t, "after every change", map[string]string{line: "4310"})
	// What every other reader receives.
	if got := fieldNames(x.expenseView(t, x.finance, id)); got != reviewFields {
		t.Fatal("the review answer changed", got)
	}
	if got := own(); got != authorFields {
		t.Fatal("the answer of the author changed", got)
	}
	var fixed string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT string_agg(DISTINCT c,',') FROM (SELECT category AS c FROM org_expenses WHERE id=$1 UNION ALL SELECT category FROM org_expense_review_entries WHERE expense_id=$1) v`, id).Scan(&fixed); err != nil || fixed != "OTHER" {
		t.Fatal("the fixed category changed", fixed, err)
	}

	// Sent again under another fixed category: it ends, also after going back.
	returned := x.opened(t, "OTHER", "5320")
	x.choose(t, x.finance, returned, choice(t, 2, 0, tyres, 1), 200, "")
	sequence := 2
	for _, category := range []string{"TOLL", "OTHER"} {
		x.call(t, x.finance, "/expenses/"+returned+"/review/decide", x.decision(t, "RETURN", sequence), 200, "", "")
		x.call(t, author, "/expenses/"+returned+"/mine/resubmit", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": sequence + 1, "category": category, "payer": "COMPANY", "paid_centavos": "5320", "company_centavos": "5320"}, 200, "", "")
		x.call(t, x.finance, "/expenses/"+returned+"/review/decide", x.decision(t, "OPEN", sequence+2), 200, "", "")
		sequence += 3
		view, now, options := x.chosen(t, x.finance, returned)
		if now != "" || view["category"] != category || len(view["choices"].([]any)) != 1 || options[0] != map[string]string{"TOLL": "Balsa", "OTHER": "Pneus"}[category] {
			t.Fatal("sent again as", category, view)
		}
	}
	x.choose(t, x.finance, returned, choice(t, sequence, 1, "NONE", 0), 409, "CONFLICT")
	x.choose(t, x.finance, returned, choice(t, sequence, 1, tyres, 1), 200, "")

	// A locked month keeps what it closed with.
	month := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600)).Format("2006-01")
	x.call(t, x.owner, "/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	x.choose(t, x.finance, id, choice(t, 3, 3, tyres, 1), 409, "PERIOD_LOCKED")
	if _, now, _ := x.chosen(t, x.finance, returned); now != "Pneus" {
		t.Fatal("a locked month lost the category", now)
	}
}

// B-BR-EMP-812: whoever reviews this expense, and nobody else.
func TestCompanyCategoryFollowsTheReviewRight(t *testing.T) {
	x := expenseSplitFixture(t)
	org := x.scope.OrgID().String()
	wash, tyres := x.created(t, "OTHER", "Lavagem"), x.created(t, "OTHER", "Pneus")
	id := x.opened(t, "OTHER", "4310")
	approver := func(asset string) matrixPerson {
		p := matrixNewPerson(t, x.deviceFixtureState, x.router)
		if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'APPROVER','ASSET',$4,$5,$6,'Synthetic approver of one vehicle')`,
			org, onboardingID(t), p.member, asset, time.Now().UTC(), x.deviceFixtureState.member); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mine, elsewhere := approver(x.vehicle.AssetID), approver(x.truck(t, "Truck north", "NOR1T01", true))
	x.choose(t, mine, id, choice(t, 2, 0, wash, 1), 200, "")
	if _, now, _ := x.chosen(t, mine, id); now != "Lavagem" {
		t.Fatal("the reviewer of the vehicle", now)
	}
	x.call(t, elsewhere, "/expenses/"+id+"/review/read", map[string]any{}, 403, "FORBIDDEN", "exp.expense.review")
	x.call(t, elsewhere, "/expenses/"+id+"/category/read", map[string]any{}, 403, "FORBIDDEN", "exp.expense.review")
	x.choose(t, elsewhere, id, choice(t, 2, 1, tyres, 1), 403, "FORBIDDEN")
	for _, role := range []string{"AUDITOR", "FLEET_MANAGER", "SUPERVISOR", "DRIVER"} {
		p := x.as(t, role, "ORG")
		x.call(t, p, "/expenses/"+id+"/category/read", map[string]any{}, 403, "FORBIDDEN", "exp.expense.review")
		x.choose(t, p, id, choice(t, 2, 1, tyres, 1), 403, "FORBIDDEN")
	}
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	matrixAssign(t, x.deviceFixtureState, author, "FINANCE", "ORG", "ACTIVE")
	x.choose(t, author, id, choice(t, 2, 1, tyres, 1), 409, "SELF_APPROVAL")
	helper := matrixNewPerson(t, x.deviceFixtureState, x.router)
	var source string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, org, author.member).Scan(&source); err != nil {
		t.Fatal(err)
	}
	x.call(t, author, "/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": source, "membership_id": helper.member, "role": "FINANCE", "scope": "ORG", "target_id": org,
		"valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}, 201, "", "")
	// The answer that the review gives them, although they may read it.
	x.chosen(t, helper, id)
	x.call(t, helper, "/expenses/"+id+"/review/decide", x.decision(t, "APPROVE", 2), 403, "FORBIDDEN", "exp.expense.review")
	x.choose(t, helper, id, choice(t, 2, 1, tyres, 1), 403, "FORBIDDEN")
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	outsider := x.owner
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, x.owner.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	for path, in := range map[string]map[string]any{"read": {}, "set": choice(t, 2, 1, tyres, 1)} {
		matrixCall(t, x.deviceFixtureState, x.router, outsider, "/v1/orgs/"+other.scope.OrgID().String()+"/expenses/"+id+"/category/"+path, in, 404, "NOT_FOUND", "", nil)
	}
	if view, now, _ := x.chosen(t, x.finance, id); now != "Lavagem" || view["choice_revision"] != float64(1) {
		t.Fatal("a refused person changed the category", view)
	}
}

func TestConcurrentExpenseCategories(t *testing.T) {
	x := expenseSplitFixture(t)
	type attempt struct {
		who  matrixPerson
		path string
		body map[string]any
	}
	together := func(attempts ...attempt) []int {
		t.Helper()
		statuses := make([]int, len(attempts))
		start := make(chan struct{})
		var wait sync.WaitGroup
		for i, a := range attempts {
			wait.Go(func() {
				<-start
				statuses[i] = levelsPost(x.router, a.who, x.base+a.path, a.body)
			})
		}
		close(start)
		wait.Wait()
		return statuses
	}
	const save = "/expense-categories/save"
	admin := x.as(t, "ADMIN", "ORG")
	for i := range 4 {
		name := fmt.Sprintf("Taxa %d", i)
		got := together(attempt{x.owner, save, categoryBody(t, "CREATE", map[string]any{"category": "OTHER", "name": name})}, attempt{admin, save, categoryBody(t, "CREATE", map[string]any{"category": "TOLL", "name": strings.ToUpper(name)})})
		if got[0]+got[1] != 200+422 {
			t.Fatal("one name twice", got)
		}
	}
	wash, tyres := x.created(t, "OTHER", "Lavagem"), x.created(t, "OTHER", "Pneus")
	id := x.opened(t, "OTHER", "4310")
	set := "/expenses/" + id + "/category/set"
	at := 0
	for range 3 {
		got := together(attempt{x.finance, set, choice(t, 2, at, wash, 1)}, attempt{x.owner, set, choice(t, 2, at, tyres, 1)})
		if got[0]+got[1] != 200+409 {
			t.Fatal("two choices at once", got)
		}
		x.choose(t, x.owner, id, choice(t, 2, at+1, "NONE", 0), 200, "")
		at += 2
	}
	// A category retired while somebody chooses it: the choice came before, or
	// there is none.
	got := together(attempt{x.finance, set, choice(t, 2, at, wash, 1)}, attempt{x.owner, save, categoryBody(t, "RETIRE", map[string]any{"category_id": wash, "category_version": 1})})
	_, now, _ := x.chosen(t, x.owner, id)
	if got[1] != 200 || got[0] != 200 && got[0] != 409 || (now == "Lavagem") != (got[0] == 200) {
		t.Fatal("chosen while it was retired", got, now)
	}
	twice := categoryBody(t, "RETIRE", map[string]any{"category_id": tyres, "category_version": 1})
	if got := together(attempt{x.owner, save, twice}, attempt{x.owner, save, twice}); got[0] != 200 || got[1] != 200 {
		t.Fatal("a repeated delivery", got)
	}
}

const (
	rawCategory = `INSERT INTO org_expense_categories(org_id,id,operation_id,version,category,name,state,actor_membership_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8::uuid)`
	rawChoice   = `INSERT INTO org_expense_category_choices(org_id,expense_id,operation_id,revision,review_sequence,category,category_id,category_version,actor_membership_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7::uuid,$8,$9::uuid)`
)

// categorised writes below every rule of the application.
func (x expenseState) categorised(t *testing.T, account, target, id, statement string, args ...any) error {
	t.Helper()
	catalog, err := audit.NewCatalog(expensepg.CategoryAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	operation := onboardingID(t)
	event := audit.Event{OperationID: operation, ActorID: account, Action: target + ".changed", TargetType: target, TargetID: id, RequestHash: strings.Repeat("c", 64)}
	return database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		_, err := auditpg.NewStore(x.f.Runtime, catalog).RecordChangeTx(t.Context(), tx, x.scope, event, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement, append([]any{x.scope.OrgID().String(), id, operation}, args...)...)
			return err
		})
		return err
	})
}

// The database refuses by itself what the rules refuse.
func TestTheDatabaseHoldsTheCategories(t *testing.T) {
	x := expenseSplitFixture(t)
	refused := func(name string, err error, code, constraint string) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != code || constraint != "" && pe.ConstraintName != constraint {
			t.Fatalf("%s: got %v, want %s %s", name, err, code, constraint)
		}
	}
	p, author := x.owner, x.syncFixtureState.person
	wash, ferry := x.created(t, "OTHER", "Lavagem"), x.created(t, "TOLL", "Balsa")
	version := func(account, id string, args ...any) error {
		return x.categorised(t, account, "expense.category", id, rawCategory, args...)
	}
	refused("a name in use", version(p.account, onboardingID(t), 1, "OTHER", "LAVAGEM", "ACTIVE", p.member), "23505", "org_expense_categories_name")
	refused("born retired", version(p.account, onboardingID(t), 1, "OTHER", "Pneus", "RETIRED", p.member), "23514", "")
	refused("a gap", version(p.account, wash, 3, "OTHER", "Lava", "ACTIVE", p.member), "23514", "")
	refused("a repeated version", version(p.account, wash, 1, "OTHER", "Lava", "ACTIVE", p.member), "23514", "")
	refused("another fixed category", version(p.account, wash, 2, "TOLL", "Lava", "ACTIVE", p.member), "23514", "")
	refused("retired with another name", version(p.account, wash, 2, "OTHER", "Lava", "RETIRED", p.member), "23514", "")
	refused("no change", version(p.account, wash, 2, "OTHER", "Lavagem", "ACTIVE", p.member), "23514", "")
	refused("fuel", version(p.account, onboardingID(t), 1, "FUEL", "Aditivo", "ACTIVE", p.member), "23514", "")
	refused("spaces", version(p.account, onboardingID(t), 1, "OTHER", " Pneus", "ACTIVE", p.member), "23514", "")
	refused("decomposed name", version(p.account, onboardingID(t), 1, "OTHER", "A\u0301gua", "ACTIVE", p.member), "23514", "")
	refused("another actor", version(x.finance.account, wash, 2, "OTHER", "Lava", "ACTIVE", p.member), "23514", "")
	if err := version(p.account, wash, 2, "OTHER", "Lavagem", "RETIRED", p.member); err != nil {
		t.Fatal("a valid end", err)
	}
	refused("after the end", version(p.account, wash, 3, "OTHER", "Lava", "ACTIVE", p.member), "23514", "")

	tyres := x.created(t, "OTHER", "Pneus")
	id := x.opened(t, "OTHER", "4310")
	set := func(account string, args ...any) error {
		return x.categorised(t, account, "expense.category_choice", id, rawChoice, args...)
	}
	f := x.finance
	refused("retired", set(f.account, 1, 2, "OTHER", wash, 2, f.member), "23503", "")
	refused("an earlier version", set(f.account, 1, 2, "OTHER", wash, 1, f.member), "23503", "")
	refused("under another fixed category", set(f.account, 1, 2, "OTHER", ferry, 1, f.member), "23503", "")
	refused("not the category of the expense", set(f.account, 1, 2, "TOLL", ferry, 1, f.member), "23514", "")
	refused("another entry", set(f.account, 1, 1, "OTHER", tyres, 1, f.member), "23514", "")
	refused("a gap of the choice", set(f.account, 2, 2, "OTHER", tyres, 1, f.member), "23514", "")
	refused("nothing to remove", set(f.account, 1, 2, "OTHER", nil, nil, f.member), "23514", "")
	refused("half a category", set(f.account, 1, 2, "OTHER", tyres, nil, f.member), "23503", "")
	refused("the author", set(author.auth.Account.ID, 1, 2, "OTHER", tyres, 1, author.member), "23514", "")
	refused("another person", set(x.owner.account, 1, 2, "OTHER", tyres, 1, f.member), "23514", "")
	if err := set(f.account, 1, 2, "OTHER", tyres, 1, f.member); err != nil {
		t.Fatal("a valid choice", err)
	}
	for _, table := range []string{"org_expense_categories", "org_expense_category_choices"} {
		for _, statement := range []string{"UPDATE " + table + " SET category='FINE'", "DELETE FROM " + table} {
			if code := sqlState(t, x.legalFixtureState, x.scope, statement); code != "42501" {
				t.Fatal("the runtime changes the history", statement, code)
			}
			if _, err := x.f.Admin.Exec(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "55000") {
				t.Fatal("the history accepts", statement, err)
			}
		}
	}
	var forced int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM pg_class WHERE relname IN('org_expense_categories','org_expense_category_choices') AND relrowsecurity AND relforcerowsecurity`).Scan(&forced); err != nil || forced != 2 {
		t.Fatal("row security", forced, err)
	}
	other := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	var seen int
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, other.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_expense_categories)+(SELECT count(*) FROM org_expense_category_choices)`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatal("another company reads the categories", seen, err)
	}
}

// A failed upgrade leaves nothing, and an expense from before it receives a
// category after it.
func TestExpenseCategoryUpgrade(t *testing.T) {
	const migration = "000355_organization_expense_categories.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	role := pgx.Identifier{f.RuntimeRole}.Sanitize()
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_audit_events TO "+role+";GRANT SELECT ON org_finance_periods,org_expense_review_entries,org_delegations TO "+role+";GRANT EXECUTE ON FUNCTION org_approval_giver(uuid,uuid) TO "+role); err != nil {
		t.Fatal(err)
	}
	id := x.submittedAs(t, "OTHER", "2500", "2000")
	stored := func() (v string) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, `SELECT to_jsonb(e)::text FROM org_expenses e WHERE id=$1`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := stored()
	dsn := migratorRole(t, f, "_category", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON organizations,org_expenses,org_audit_events,org_memberships TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var left int
	if err := f.Admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_class WHERE relname LIKE 'org_expense_categor%')+(SELECT count(*) FROM pg_proc WHERE proname LIKE 'org_expense_category%')`).Scan(&left); err != nil || left != 0 {
		t.Fatal("the failed migration left something", left, err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	maps.Copy(current, previous)
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000355" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_expense_categories,org_expense_category_choices TO "+role); err != nil {
		t.Fatal(err)
	}
	wash := onboardingID(t)
	account, member := x.actor.AccountID, x.legalFixtureState.member
	if err := x.categorised(t, account, "expense.category", wash, rawCategory, 1, "OTHER", "Lavagem", "ACTIVE", member); err != nil {
		t.Fatal("a category after the upgrade", err)
	}
	if err := x.categorised(t, account, "expense.category_choice", id, rawChoice, 1, 1, "OTHER", wash, 1, member); err != nil {
		t.Fatal("an expense from before the upgrade", err)
	}
	if stored() != before {
		t.Fatal("the upgrade changed a stored expense")
	}
	// The image from before still records expenses.
	x.submittedAs(t, "TOLL", "2600", "2100")
}
