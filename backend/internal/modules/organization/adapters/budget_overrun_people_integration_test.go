//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func (x overrunFixture) give(t *testing.T, from, to matrixPerson, role string) string {
	t.Helper()
	source := x.query(t, `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL ORDER BY role<>$3 LIMIT 1`, from.member, role)
	return x.call(t, from, "/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": source, "membership_id": to.member, "role": role, "scope": "ORG", "target_id": x.scope.OrgID().String(),
		"valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}, 201, "", "")["id"].(string)
}

// other checks that a person reads who has to act, without a line or an
// amount, and that a confirmation from this person is refused.
func (x overrunFixture) other(t *testing.T, name string, p matrixPerson, path string, approve, confirmation map[string]any) {
	t.Helper()
	detail := x.refused(t, p, path, approve)
	if detail["code"] != "OTHER_PERSON" || len(detail) != 2 {
		t.Fatal(name, detail)
	}
	body := maps.Clone(confirmation)
	body["operation_id"] = onboardingID(t)
	x.call(t, p, path, body, 403, "FORBIDDEN", "budg.budget.manage")
}

// used is the delegation in the audit event and the one of the exception.
func (x overrunFixture) used(t *testing.T, body map[string]any) (audited, budget string) {
	t.Helper()
	got := strings.Split(x.query(t, `SELECT COALESCE(a.delegation_id::text,'')||' '||COALESCE(e.delegation_id::text,'') FROM org_audit_events a JOIN org_budget_exceptions e ON(e.org_id,e.operation_id)=(a.org_id,a.operation_id) WHERE a.org_id=$1 AND a.operation_id=$2::uuid`, body["operation_id"]), " ")
	return got[0], got[1]
}

// EMP-BUDG-004, B-BR-EMP-792 and 795: both rights, in a person with no other
// part in the record, whoever passed them on.
func TestBudgetExceptionNeedsAnotherPerson(t *testing.T) {
	x := overruns(t, "1000")
	fx := x.deviceFixtureState
	x.rule(t, 0, true, "0")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	matrixAssign(t, fx, author, "OWNER", "ORG", "ACTIVE") // May name another responsible employee.
	unit := x.as(t, "FINANCE", "UNIT")
	fuelingRightsSince(t, x.f, x.scope.OrgID().String(), time.Hour)
	fromAuthor, fromFinance, both := x.as(t, "APPROVER", "ORG"), x.as(t, "APPROVER", "ORG"), matrixNewPerson(t, fx, x.router)
	x.give(t, author, fromAuthor, "FINANCE")
	budgetOnly := x.give(t, x.finance, fromFinance, "FINANCE")
	whole := x.give(t, x.finance, both, "FINANCE")

	id := x.underReview(t, x.owner, "1500", "1500")
	path, approve := expenseDecision(id), x.decision(t, "APPROVE", 2)
	exception := confirmed(t, approve, x.refused(t, x.finance, path, approve))
	x.other(t, "a reviewer without the budgets", x.approver, path, approve, exception)
	x.other(t, "the budgets of one unit", unit, path, approve, exception)
	x.other(t, "a right passed on by the author", fromAuthor, path, approve, exception)
	for _, body := range []map[string]any{approve, exception} {
		x.call(t, author, path, body, 409, "SELF_APPROVAL", "")
	}
	// The budgets alone do not review.
	x.call(t, x.as(t, "DRIVER", "ORG"), path, exception, 403, "FORBIDDEN", "exp.expense.review")

	// A right passed on by somebody without a part. The review right is this
	// person's own, so the audit event names the budget delegation.
	x.call(t, fromFinance, path, exception, 200, "", "")
	if audited, budget := x.used(t, exception); audited != budgetOnly || budget != budgetOnly {
		t.Fatal("delegations", audited, budget)
	}
	next := x.underReview(t, x.owner, "300", "300")
	exception = confirmed(t, approve, x.refused(t, both, expenseDecision(next), approve))
	x.call(t, both, expenseDecision(next), exception, 200, "", "")
	if audited, budget := x.used(t, exception); audited != whole || budget != whole {
		t.Fatal("one delegation for both rights", audited, budget)
	}
	// The delegation ended: the first answer stays, and nothing new passes.
	x.call(t, x.finance, "/delegations/"+whole+"/revoke", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")

	// Two givers: the audit event keeps the one of the review right.
	two := matrixNewPerson(t, fx, x.router)
	review, money := x.give(t, x.approver, two, "APPROVER"), x.give(t, x.finance, two, "FINANCE")
	third := x.underReview(t, x.owner, "310", "310")
	exception = confirmed(t, approve, x.refused(t, two, expenseDecision(third), approve))
	x.call(t, two, expenseDecision(third), exception, 200, "", "")
	if audited, budget := x.used(t, exception); budget != money || audited != review && audited != money {
		t.Fatal("two delegations", audited, budget)
	}
	x.call(t, two, expenseDecision(third), exception, 200, "", "")

	// The responsible employee of a fueling is not its author.
	*x.purchase++
	op := x.op(t, x.syncFixtureState, x.declaredNow(t).Add(-time.Minute), func(e, p map[string]any) {
		missing("Synthetic paper note")(e, p)
		p["quantity"], p["paid_total"], p["unit_price"], p["unit_price_text"] = "61000", "700", nil, nil
		p["responsible_employee_id"] = x.finance.employee
	})
	if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
		t.Fatal("fueling refused", ack.Result(), ack.Code())
	}
	fuel := op.Snapshot().Entity.ID
	x.call(t, x.owner, fuelDecision(fuel), x.decision(t, "OPEN", 1), 200, "", "")
	exception = confirmed(t, approve, x.refused(t, x.owner, fuelDecision(fuel), approve))
	x.call(t, x.finance, fuelDecision(fuel), exception, 409, "SELF_APPROVAL", "")
	x.other(t, "a right passed on by the responsible employee", fromFinance, fuelDecision(fuel), approve, exception)
	x.call(t, x.owner, fuelDecision(fuel), exception, 200, "", "")

	// Who proposed a correction, and who has a right from them.
	manager := x.as(t, "OWNER", "ORG")
	substitute := x.as(t, "APPROVER", "ORG")
	x.give(t, x.finance, substitute, "FINANCE")
	deputy := x.as(t, "APPROVER", "ORG")
	x.give(t, manager, deputy, "FINANCE")
	change := proposal(t, 3, "61000", "900")
	x.amend(t, manager, fuel, "propose", change)
	amend := "/fuelings/" + fuel + "/amendments/decide"
	agree := verdict(t, "APPROVE", 3, change["operation_id"])
	exception = confirmed(t, agree, x.refused(t, x.owner, amend, agree))
	x.call(t, manager, amend, exception, 409, "SELF_APPROVAL", "")
	x.other(t, "a right passed on by the responsible employee of a correction", substitute, amend, agree, exception)
	x.other(t, "a right passed on by who proposed", deputy, amend, agree, exception)
	answered(t, x.amend(t, x.owner, fuel, "decide", exception), "APPROVED", 4, false)
}

// B-BR-EMP-791: every other rule of the approval comes first, and only the last
// of several approvals meets the budget.
func TestBudgetExceptionKeepsTheOtherRules(t *testing.T) {
	x := overruns(t, "1000")
	x.rule(t, 0, true, "0")
	helper := x.as(t, "APPROVER", "ORG")
	x.give(t, x.finance, helper, "FINANCE")
	x.call(t, x.owner, "/approvals/policy/save", x.limits(t, 0, 1200, 0), 200, "", "")

	id := x.underReview(t, x.owner, "1500", "1500")
	path, approve := expenseDecision(id), x.decision(t, "APPROVE", 2)
	x.call(t, x.finance, path, excepted(t, approve, 1, passed(x.line, 500)), 409, "CONFLICT", "")
	first := x.call(t, x.finance, path, approve, 200, "", "")
	if first["state"] != "IN_REVIEW" || first["approval_step"] != float64(1) {
		t.Fatal("the first approval met the budget", first)
	}
	last := x.decision(t, "APPROVE", 2)
	exception := confirmed(t, last, x.refused(t, x.owner, path, last))
	// The first approver made the budget right of this person.
	x.other(t, "a right passed on by who approved first", helper, path, last, exception)
	x.call(t, x.finance, path, exception, 409, "SELF_APPROVAL", "")
	for _, replayed := range []bool{false, true} {
		if got := x.call(t, x.owner, path, exception, 200, "", ""); got["state"] != "APPROVED" || got["replayed"] != replayed {
			t.Fatal("the last approval", got)
		}
	}
	if got := x.query(t, `SELECT count(*)||' '||min(sequence) FROM org_budget_exceptions WHERE org_id=$1`); got != "1 3" {
		t.Fatal("exceptions of two approvals", got)
	}

	// The same for a fueling, whose first approval keeps its own replay.
	fuel := x.fueling(t, x.owner, "1300")
	x.call(t, x.finance, fuelDecision(fuel), excepted(t, approve, 1, passed(x.line, 1800)), 409, "CONFLICT", "")
	x.call(t, x.approver, fuelDecision(fuel), x.decision(t, "APPROVE", 2), 200, "", "")
	last = x.decision(t, "APPROVE", 2)
	x.call(t, x.finance, fuelDecision(fuel), confirmed(t, last, x.refused(t, x.finance, fuelDecision(fuel), last)), 200, "", "")
	rise := proposal(t, 3, "77000", "1400")
	x.amend(t, x.owner, fuel, "propose", rise)
	amend := "/fuelings/" + fuel + "/amendments/decide"
	x.call(t, x.finance, amend, excepted(t, verdict(t, "APPROVE", 3, rise["operation_id"]), 1, passed(x.line, 1900)), 409, "CONFLICT", "")
	x.amend(t, x.finance, fuel, "decide", verdict(t, "APPROVE", 3, rise["operation_id"]))
	final := x.as(t, "OWNER", "ORG")
	agree := verdict(t, "APPROVE", 3, rise["operation_id"])
	exception = confirmed(t, agree, x.refused(t, final, amend, agree))
	x.other(t, "who approved the correction first passed the right on", helper, amend, agree, exception)
	for _, replayed := range []bool{false, true} {
		answered(t, x.amend(t, final, fuel, "decide", exception), "APPROVED", 4, replayed)
	}

	// A closed month and a stale sequence answer before the budget does.
	small := x.underReview(t, x.owner, "110", "110")
	approve = x.decision(t, "APPROVE", 2)
	ready := confirmed(t, approve, x.refused(t, x.finance, expenseDecision(small), approve))
	stale := maps.Clone(ready)
	stale["revision"], stale["operation_id"] = 1, onboardingID(t)
	x.call(t, x.finance, expenseDecision(small), stale, 409, "CONFLICT", "")
	if status, _ := x.post(t, x.finance, expenseDecision(small), excepted(t, x.decision(t, "RETURN", 2), 1, passed(x.line, 1))); status != 422 {
		t.Fatal("a return with an exception", status)
	}
	month := x.declaredNow(t).In(time.FixedZone("synthetic", -4*3600)).Format("2006-01")
	x.call(t, x.owner, "/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
	x.call(t, x.finance, expenseDecision(small), ready, 409, "PERIOD_LOCKED", "")
}

// B-BR-EMP-796: an image, or a role, that does not run the application rules.
func TestBudgetExceptionHoldsInTheDatabase(t *testing.T) {
	x := overruns(t, "1000")
	org := x.scope.OrgID().String()
	x.rule(t, 0, true, "600")
	author := incidentLogin(t, x.syncFixtureState.person, x.router)
	id, fuel := x.underReview(t, x.owner, "1500", "1500"), x.fueling(t, x.owner, "1600")
	limited := func(err error) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23514" || pe.ConstraintName != "org_budget_limit" {
			t.Fatalf("not refused by the budget: %v", err)
		}
	}
	for _, err := range []error{x.earlierExpenseImage(t)(x.finance, id), x.earlierImage(t)(x.finance, fuel)} {
		if !errors.Is(err, budget.ErrExceeded) {
			t.Fatal("an earlier image passed the line", err)
		}
	}

	const header = `INSERT INTO org_budget_exceptions(org_id,operation_id,source_kind,source_id,sequence,policy_revision,reason,actor_membership_id,delegation_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`
	const line = `INSERT INTO org_budget_exception_lines(org_id,operation_id,line_id,over_centavos) VALUES($1,$2,$3,$4)`
	const entry = `INSERT INTO org_expense_review_entries(org_id,expense_id,operation_id,sequence,revision,kind,state,reason,actor_membership_id,category,payer,paid_centavos,company_centavos)
 SELECT $1::uuid,$2::uuid,$3::uuid,3,1,'APPROVE','APPROVED','',$4::uuid,e.category,e.payer,e.paid_centavos,e.company_centavos FROM org_expenses e WHERE e.id=$2::uuid`
	foreign := x.budget(t, "900000", nil)
	type attempt struct {
		person, actor      matrixPerson
		action, reasonCode string
		kind, reason       string
		sequence, revision int
		over               int
		line               string
		delegation         any
		skipHeader         bool
		skipLine, skipPost bool
		late, twice        bool
	}
	// written runs one approval as the runtime role, below the application.
	written := func(edit func(*attempt)) error {
		t.Helper()
		a := attempt{person: x.finance, actor: x.finance, action: "expense.review.approve", reasonCode: "budget_exception", kind: "EXPENSE", reason: "Synthetic", sequence: 3, revision: 1, over: 500, line: x.line}
		edit(&a)
		operation := onboardingID(t)
		return database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			run := func(sql string, args ...any) error { _, err := tx.Exec(t.Context(), sql, args...); return err }
			if err := run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,reason_code,request_hash) VALUES($1,$2,$3,$4,'expense.review',$5,$6,repeat('a',64))`, org, operation, a.person.account, a.action, id, a.reasonCode); err != nil {
				return err
			}
			if !a.skipHeader {
				if err := run(header, org, operation, a.kind, id, a.sequence, a.revision, a.reason, a.actor.member, a.delegation); err != nil {
					return err
				}
			}
			if !a.skipLine {
				if err := run(line, org, operation, a.line, a.over); err != nil {
					return err
				}
			}
			if !a.skipPost {
				if err := run(entry, org, id, operation, a.person.member); err != nil {
					return err
				}
			}
			if a.late {
				if err := run(line, org, operation, foreign, 1); err != nil {
					return err
				}
			}
			if err := run(`SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
				return err
			}
			return errors.New("accepted")
		})
	}
	refused := func(name, code string, edit func(*attempt)) {
		t.Helper()
		var pe *pgconn.PgError
		if err := written(edit); !errors.As(err, &pe) || pe.Code != code {
			t.Fatalf("%s: got %v, want %s", name, err, code)
		}
	}
	if err := written(func(*attempt) {}); err == nil || err.Error() != "accepted" {
		t.Fatal("a matching exception", err)
	}
	limited(written(func(a *attempt) { a.skipHeader, a.skipLine = true, true }))
	limited(written(func(a *attempt) { a.skipLine = true }))
	limited(written(func(a *attempt) { a.over = 499 }))
	limited(written(func(a *attempt) { a.over = 501 }))
	limited(written(func(a *attempt) { a.line = foreign }))
	limited(written(func(a *attempt) { a.revision = 2 }))
	refused("an exception without its approval", "23514", func(a *attempt) { a.skipPost = true })
	refused("another entry", "23514", func(a *attempt) { a.sequence = 4 })
	refused("another kind of record", "23514", func(a *attempt) { a.kind = "FUELING" })
	refused("another action", "23514", func(a *attempt) { a.action = "expense.review.return" })
	refused("an audit event without the reason", "23514", func(a *attempt) { a.reasonCode = "" })
	refused("a blank reason", "23514", func(a *attempt) { a.reason = " " })
	refused("another person in the audit event", "23514", func(a *attempt) { a.actor = x.owner })
	refused("the author", "23514", func(a *attempt) { a.person, a.actor = author, author })
	refused("a delegation of nobody", "23514", func(a *attempt) { a.delegation = onboardingID(t) })
	refused("no amount", "23514", func(a *attempt) { a.over = 0 })
	refused("a line after the approval", "23514", func(a *attempt) { a.late = true })

	// A real exception, then nothing changes it.
	x.call(t, x.finance, expenseDecision(id), excepted(t, x.decision(t, "APPROVE", 2), 1, passed(x.line, 500)), 200, "", "")
	for _, table := range []string{"org_budget_overrun_policies", "org_budget_exceptions", "org_budget_exception_lines"} {
		for _, statement := range []string{"UPDATE " + table + " SET org_id=org_id", "DELETE FROM " + table, "TRUNCATE " + table + " CASCADE"} {
			if err := unitSchemaExec(t, x.legalFixtureState, statement); err == nil {
				t.Fatal("the history accepts", statement)
			}
		}
		var visible int
		if err := x.f.Runtime.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&visible); err != nil || visible != 0 {
			t.Fatal("rows without an organization", table, visible, err)
		}
	}
	// A rule needs its own audited change by the same person.
	for name, action := range map[string]string{"another action": "budget.line.create", "somebody else": "budget.overrun_policy.changed"} {
		operation, member := onboardingID(t), x.finance.member
		if name == "somebody else" {
			member = x.owner.member
		}
		err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash) VALUES($1,$2,$3,$4,'budget.overrun_policy',$1,repeat('a',64))`, org, operation, x.finance.account, action); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `INSERT INTO org_budget_overrun_policies(org_id,revision,allowed,operation_id,changed_by) VALUES($1,2,true,$2,$3)`, org, operation, member)
			return err
		})
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23514" {
			t.Fatal(name, err)
		}
	}
}

// A failed upgrade changes nothing. After it, stored approvals and lines stay,
// and the previous image still refuses an approval above a line.
func TestBudgetOverrunUpgradeKeepsApprovals(t *testing.T) {
	const migration = "000353_organization_budget_overruns.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	org, role := x.scope.OrgID().String(), pgx.Identifier{f.RuntimeRole}.Sanitize()
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_expense_review_entries,org_approval_steps,org_approval_policies,org_audit_events,org_budget_lines TO "+role+
		";GRANT UPDATE ON org_budget_lines TO "+role+";GRANT SELECT ON org_finance_periods,org_budget_facts,org_settings_heads,org_settings_versions,org_delegations TO "+role+
		";GRANT EXECUTE ON FUNCTION org_approval_levels(uuid,bigint),org_approval_giver(uuid,uuid),org_approval_people(uuid,text,uuid,bigint) TO "+role); err != nil {
		t.Fatal(err)
	}
	budget := onboardingID(t)
	if err := database.WithOrgTx(ctx, f.Runtime, x.scope, func(tx pgx.Tx) error { return budgetLineRow(ctx, tx, org, budget, x) }); err != nil {
		t.Fatal(err)
	}
	entry := func(id, kind, state string, sequence int) error {
		t.Helper()
		return x.recorded(t, x.actor.AccountID, "expense.review", id, kind, rawEntry, sequence, kind, state, "", x.legalFixtureState.member, 2000)
	}
	closed, open := x.submitted(t, "2000", "2000"), x.submitted(t, "2000", "2000")
	for _, err := range []error{entry(closed, "OPEN", "IN_REVIEW", 2), entry(closed, "APPROVE", "APPROVED", 3), entry(open, "OPEN", "IN_REVIEW", 2)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	exceeded := func(when string) {
		t.Helper()
		var pe *pgconn.PgError
		if err := entry(open, "APPROVE", "APPROVED", 3); !errors.As(err, &pe) || pe.ConstraintName != "org_budget_limit" {
			t.Fatal("an approval above the line", when, err)
		}
	}
	exceeded("before the upgrade")
	state := func(sql string) (v string) {
		t.Helper()
		if err := f.Admin.QueryRow(ctx, sql).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	const rows = `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(r) ORDER BY expense_id,sequence) FROM org_expense_review_entries r),(SELECT jsonb_agg(to_jsonb(l) ORDER BY id) FROM org_budget_lines l))::text`
	const schema = `SELECT md5(pg_get_functiondef('org_budget_guard_approval()'::regprocedure))||(SELECT count(*) FROM pg_class WHERE relname LIKE 'org_budget_%')`
	before, source := state(rows), state(schema)
	dsn := migratorRole(t, f, "_overrun", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON organizations,org_audit_events,org_memberships,org_employee_identities,org_delegations,org_budget_lines TO $role;GRANT EXECUTE ON FUNCTION org_approval_people(uuid,text,uuid,bigint),org_fueling_amendment_people(uuid,uuid) TO $role
 ;ALTER FUNCTION org_budget_guard_approval() OWNER TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	if state(schema) != source || state(rows) != before {
		t.Fatal("the failed migration changed the prior image")
	}
	exceeded("after the failed upgrade")
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	maps.Copy(current, previous)
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000353" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if state(schema) == source || state(rows) != before {
		t.Fatal("the upgrade changed a stored approval or left the guard behind")
	}
	if _, err := f.Admin.Exec(ctx, "GRANT SELECT,INSERT ON org_budget_exceptions,org_budget_exception_lines,org_budget_overrun_policies TO "+role); err != nil {
		t.Fatal(err)
	}
	exceeded("after the upgrade")
}

// budgetLineRow stores one line that the first approval fills.
func budgetLineRow(ctx context.Context, tx pgx.Tx, org, id string, x expenseState) error {
	if _, err := tx.Exec(ctx, `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash) VALUES($1,$2,$3,'budget.line.create','budget.line',$2,repeat('a',64))`, org, id, x.actor.AccountID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO org_budget_lines(org_id,id,period_start,period_end,dimension,limit_centavos,actor_membership_id) VALUES($1,$2,current_date-2,current_date+3,'ORGANIZATION',2000,$3)`, org, id, x.legalFixtureState.member)
	return err
}
