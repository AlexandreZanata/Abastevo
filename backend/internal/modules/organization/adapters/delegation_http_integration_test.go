//go:build integration

package adapters_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	permission "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// delegationState is the composed panel under the deployed runtime role with
// a fleet manager who goes away and a driver who takes over (EMP-AUTH-007).
type delegationState struct {
	heldCostState
	ana, joao matrixPerson
	org, base string
}

func delegationHTTP(t *testing.T) delegationState {
	t.Helper()
	x := delegationState{heldCostState: heldCostHTTP(t)}
	x.org = x.scope.OrgID().String()
	x.base = "/v1/orgs/" + x.org
	x.ana, x.joao = x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
	return x
}

// person is one more signed-in member; without a role only a driver.
func (x delegationState) person(t *testing.T, role, scope string) matrixPerson {
	t.Helper()
	p := matrixNewPerson(t, x.deviceFixtureState, x.router)
	if role != "" {
		matrixAssign(t, x.deviceFixtureState, p, role, scope, "ACTIVE")
	}
	return p
}

func (x delegationState) source(t *testing.T, p matrixPerson) string {
	t.Helper()
	var id string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL ORDER BY valid_from DESC LIMIT 1`, x.org, p.member).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (x delegationState) command(t *testing.T, from, to matrixPerson, edit map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": x.source(t, from), "membership_id": to.member, "role": "SUPERVISOR", "scope": "ORG", "target_id": x.org,
		"valid_to": time.Now().UTC().Add(48 * time.Hour).Format(time.RFC3339), "reason": "Férias sintéticas"}
	for key, value := range edit {
		if value == nil {
			delete(body, key)
		} else {
			body[key] = value
		}
	}
	return body
}

func (x delegationState) ask(t *testing.T, who matrixPerson, path string, body any, status int, code, permission string) map[string]any {
	t.Helper()
	return matrixCall(t, x.deviceFixtureState, x.router, who, x.base+path, body, status, code, permission, nil)
}

// give creates one delegation through the route and returns its identity.
func (x delegationState) give(t *testing.T, from, to matrixPerson, edit map[string]any) string {
	t.Helper()
	v := x.ask(t, from, "/delegations/create", x.command(t, from, to, edit), 201, "", "")
	return v["id"].(string)
}

func (x delegationState) end(t *testing.T, who matrixPerson, id string) map[string]any {
	t.Helper()
	return x.ask(t, who, "/delegations/"+id+"/revoke", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "")
}

// reviews opens the review queue: 200 only with trip.trip.review.
func (x delegationState) reviews(t *testing.T, who matrixPerson) int {
	t.Helper()
	status, v := x.send(t, who, x.base+"/trips/review/list", map[string]any{"limit": 1})
	if status != 200 && !strings.Contains(fmt.Sprint(v), "trip.trip.review") {
		t.Fatal("unexpected refusal", status, v)
	}
	return status
}

func (x delegationState) state(t *testing.T, who matrixPerson, id string) string {
	t.Helper()
	for _, item := range x.ask(t, who, "/delegations/list", map[string]any{"history": true}, 200, "", "")["items"].([]any) {
		if v := item.(map[string]any); v["id"] == id {
			return v["state"].(string)
		}
	}
	return "ABSENT"
}

func (x delegationState) sql(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := unitSchemaExec(t, x.legalFixtureState, sql, args...); err != nil {
		t.Fatal(sql, err)
	}
}

func (x delegationState) membership(t *testing.T, p matrixPerson, state string) {
	t.Helper()
	x.sql(t, `UPDATE org_memberships SET state=$3,suspension_origin=CASE WHEN $3='SUSPENDED' THEN 'MANAGER' ELSE '' END,end_reason=CASE WHEN $3='ENDED' THEN 'OFFBOARDED' ELSE '' END,revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, p.member, state)
}

// BUC-EMP-380. Ana goes on holiday and João takes over a part of her work.
func TestDelegationThroughComposedCompanyHTTP(t *testing.T) {
	x := delegationHTTP(t)
	ivo, carlos, auditor := x.person(t, "ADMIN", "ORG"), x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "AUDITOR", "ORG")
	if x.reviews(t, x.joao) != 403 {
		t.Fatal("a driver reviews trips")
	}

	options := x.ask(t, x.ana, "/delegations/list", map[string]any{"options": true}, 200, "", "")["options"].(map[string]any)
	sources := options["sources"].([]any)
	if options["maximum_days"] != float64(90) || len(sources) != 1 || fmt.Sprint(sources[0].(map[string]any)["roles"]) != "[FLEET_MANAGER SUPERVISOR]" || sources[0].(map[string]any)["assignment_id"] != x.source(t, x.ana) ||
		len(options["units"].([]any)) == 0 || options["more_substitutes"] != false {
		t.Fatal("options", options)
	}
	people := []string{}
	for _, p := range options["substitutes"].([]any) {
		people = append(people, p.(map[string]any)["membership_id"].(string))
		if len(p.(map[string]any)) != 2 {
			t.Fatal("a substitute shows more than the name", p)
		}
	}
	if slices.Contains(people, x.ana.member) || len(people) > 0 && !slices.Contains(people, x.joao.member) {
		t.Fatal("substitutes", people)
	}

	body := x.command(t, x.ana, x.joao, map[string]any{"scope": "UNIT", "target_id": x.unit})
	created := x.ask(t, x.ana, "/delegations/create", body, 201, "", "")
	id := created["id"].(string)
	if id != body["operation_id"] || created["state"] != "ACTIVE" || created["replayed"] != false || created["may_revoke"] != true || created["revision"] != float64(1) || created["reason"] != body["reason"] || created["scope_name"] == "" ||
		created["delegate"].(map[string]any)["membership_id"] != x.joao.member || created["delegator"].(map[string]any)["membership_id"] != x.ana.member {
		t.Fatal("created", created)
	}
	if again := x.ask(t, x.ana, "/delegations/create", body, 201, "", ""); again["replayed"] != true || again["id"] != id || again["valid_from"] != created["valid_from"] {
		t.Fatal("replay", again)
	}
	other := x.command(t, x.ana, x.joao, map[string]any{"operation_id": body["operation_id"], "role": "FLEET_MANAGER"})
	x.ask(t, x.ana, "/delegations/create", other, 409, "OPERATION_ID_REUSED", "")
	x.ask(t, x.ana, "/delegations/create", x.command(t, x.ana, x.joao, map[string]any{"scope": "UNIT", "target_id": x.unit}), 409, "CONFLICT", "")

	if x.reviews(t, x.joao) != 200 {
		t.Fatal("the delegation does not open the queue")
	}
	status, context := x.send(t, x.joao, "/v1/org-access/contexts/read", map[string]any{"organization_id": x.org, "membership_id": x.joao.member})
	if status != 200 || !slices.Contains(context["scoped_permissions"].([]any), any("trip.trip.review")) || slices.Contains(context["permissions"].([]any), any("trip.trip.review")) {
		t.Fatal("panel hints", status, context)
	}
	notices := x.inbox(t, x.joao)
	if len(notices) != 1 || !strings.Contains(notices[0], "GIVEN") || !strings.Contains(notices[0], "SUPERVISOR") || len(x.inbox(t, x.ana)) != 0 {
		t.Fatal("notice", notices)
	}

	// What was received is not a held role: no passing on, no list, no end.
	x.ask(t, x.joao, "/delegations/create", x.command(t, x.ana, carlos, nil), 403, "FORBIDDEN", "auth.delegation.manage")
	x.ask(t, x.joao, "/delegations/list", map[string]any{}, 403, "FORBIDDEN", "auth.delegation.manage")
	revoke := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}
	path := "/delegations/" + id + "/revoke"
	x.ask(t, x.joao, path, revoke, 403, "FORBIDDEN", "auth.delegation.manage")
	x.ask(t, auditor, path, revoke, 403, "FORBIDDEN", "auth.delegation.manage")
	// Another manager neither sees nor ends it; an administrator does both.
	x.ask(t, carlos, path, revoke, 404, "NOT_FOUND", "")
	if x.state(t, carlos, id) != "ABSENT" || x.state(t, ivo, id) != "ACTIVE" || x.state(t, x.ana, id) != "ACTIVE" {
		t.Fatal("visibility")
	}
	x.ask(t, x.ana, path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2}, 409, "CONFLICT", "")
	x.ask(t, x.ana, "/delegations/"+onboardingID(t)+"/revoke", revoke, 404, "NOT_FOUND", "")

	ended := x.ask(t, ivo, path, revoke, 200, "", "")
	if ended["state"] != "ENDED" || ended["revision"] != float64(2) || ended["ended_at"] == nil || ended["may_revoke"] != false {
		t.Fatal("ended", ended)
	}
	if again := x.ask(t, ivo, path, revoke, 200, "", ""); again["replayed"] != true || again["ended_at"] != ended["ended_at"] {
		t.Fatal("end replay", again)
	}
	x.ask(t, x.ana, path, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2}, 409, "CONFLICT", "")
	if x.reviews(t, x.joao) != 403 {
		t.Fatal("the end was not immediate")
	}
	if a, j := x.inbox(t, x.ana), x.inbox(t, x.joao); len(a) != 1 || len(j) != 2 || !strings.Contains(a[0], "ENDED") {
		t.Fatal("end notices", a, j)
	}
	if n := len(x.ask(t, x.ana, "/delegations/list", map[string]any{}, 200, "", "")["items"].([]any)); n != 0 || x.state(t, x.ana, id) != "ENDED" {
		t.Fatal("history", n)
	}

	// A fresh proof is required for every route of this area.
	x.sql(t, `UPDATE company_web_sessions SET authenticated_at=clock_timestamp()-interval '16 minutes',created_at=clock_timestamp()-interval '16 minutes',expires_at=clock_timestamp()+interval '7 hours' WHERE id=$1`, carlos.session)
	x.ask(t, carlos, "/delegations/list", map[string]any{}, 401, "FRESH_AUTH_REQUIRED", "")
	x.ask(t, carlos, "/delegations/create", x.command(t, carlos, x.joao, nil), 401, "FRESH_AUTH_REQUIRED", "")

	var events, leaked int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE to_jsonb(a)::text LIKE '%Férias%' OR delegation_id IS NOT NULL OR target_id<>$2 OR target_type<>'delegation') FROM org_audit_events a WHERE org_id=$1 AND action LIKE 'auth.delegation.%'`, x.org, id).Scan(&events, &leaked); err != nil || events != 2 || leaked != 0 {
		t.Fatal("audit", events, leaked, err)
	}
}

func (x delegationState) inbox(t *testing.T, who matrixPerson) []string {
	t.Helper()
	status, v := x.send(t, who, "/v1/orgs/"+x.org+"/memberships/"+who.member+"/notifications/self/list", map[string]any{})
	if status != 200 {
		t.Fatal("inbox", status, v)
	}
	out := []string{}
	for _, item := range v["notices"].([]any) {
		if s := fmt.Sprint(item); strings.Contains(s, "auth.delegation.changed") {
			out = append(out, s)
		}
	}
	return out
}

// B-BR-EMP-720..722, BUC-EMP-383: every refusal leaves nothing behind.
func TestDelegationRefusals(t *testing.T) {
	x := delegationHTTP(t)
	ivo, norte := x.person(t, "ADMIN", "ORG"), x.person(t, "SUPERVISOR", "UNIT")
	owner, finance := x.owner, x.person(t, "FINANCE", "ORG")
	sul := allocationUnit(t, x.legalFixtureState, "SUL")
	at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339Nano) }
	const day = 24 * time.Hour

	suspended, ended := x.person(t, "", ""), x.person(t, "FLEET_MANAGER", "ORG")
	x.membership(t, suspended, "SUSPENDED")
	endedSource := x.source(t, ended)
	x.sql(t, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, endedSource)
	x.sql(t, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'FLEET_MANAGER','ORG',$1,clock_timestamp(),$4,'Synthetic second')`, x.org, onboardingID(t), ended.member, x.legalFixtureState.member)
	outsider := onboardingID(t)

	for _, tc := range []struct {
		name         string
		from         matrixPerson
		edit         map[string]any
		status       int
		code, detail string
	}{
		{"owner is never passed", owner, map[string]any{"role": "OWNER"}, 422, "VALIDATION_FAILED", ""},
		{"administrator is never passed", owner, map[string]any{"role": "ADMIN"}, 422, "VALIDATION_FAILED", ""},
		{"a driver role is not a delegation", owner, map[string]any{"role": "DRIVER"}, 422, "VALIDATION_FAILED", ""},
		{"finance is more than an administrator has", ivo, map[string]any{"role": "FINANCE"}, 403, "FORBIDDEN", ""},
		{"a manager has no approver", x.ana, map[string]any{"role": "APPROVER"}, 403, "FORBIDDEN", ""},
		{"finance has no supervisor", finance, map[string]any{"role": "SUPERVISOR"}, 403, "FORBIDDEN", ""},
		{"wider than the own unit", norte, map[string]any{}, 403, "FORBIDDEN", ""},
		{"another unit", norte, map[string]any{"scope": "UNIT", "target_id": sul}, 403, "FORBIDDEN", ""},
		{"another scope of the same company", norte, map[string]any{"scope": "ASSET", "target_id": x.vehicle.AssetID}, 403, "FORBIDDEN", ""},
		{"the assignment of someone else", x.ana, map[string]any{"assignment_id": x.source(t, ivo)}, 403, "FORBIDDEN", ""},
		{"an ended assignment", ended, map[string]any{"assignment_id": endedSource}, 403, "FORBIDDEN", ""},
		{"an unknown assignment", x.ana, map[string]any{"assignment_id": onboardingID(t)}, 403, "FORBIDDEN", ""},
		{"own records", x.ana, map[string]any{"scope": "SELF", "target_id": x.joao.member}, 422, "VALIDATION_FAILED", ""},
		{"the company as a unit", x.ana, map[string]any{"scope": "UNIT"}, 422, "VALIDATION_FAILED", ""},
		{"an unknown unit", x.ana, map[string]any{"scope": "UNIT", "target_id": onboardingID(t)}, 404, "NOT_FOUND", ""},
		{"to oneself", x.ana, map[string]any{"membership_id": x.ana.member}, 422, "VALIDATION_FAILED", "membership_id SELF"},
		{"to a suspended member", x.ana, map[string]any{"membership_id": suspended.member}, 422, "VALIDATION_FAILED", "membership_id NOT_ACTIVE"},
		{"to nobody", x.ana, map[string]any{"membership_id": outsider}, 404, "NOT_FOUND", ""},
		{"without an end", x.ana, map[string]any{"valid_to": nil}, 422, "VALIDATION_FAILED", ""},
		{"an end in the past", x.ana, map[string]any{"valid_to": at(-time.Minute)}, 422, "VALIDATION_FAILED", ""},
		{"an end before the start", x.ana, map[string]any{"valid_from": at(3 * day), "valid_to": at(2 * day)}, 422, "VALIDATION_FAILED", ""},
		{"a start in the past", x.ana, map[string]any{"valid_from": at(-10 * time.Minute)}, 422, "VALIDATION_FAILED", ""},
		{"longer than the company allows", x.ana, map[string]any{"valid_to": at(90*day + time.Hour)}, 422, "VALIDATION_FAILED", "valid_to BEYOND_MAXIMUM"},
		{"longer than ever", x.ana, map[string]any{"valid_from": at(400 * day), "valid_to": at(600 * day)}, 422, "VALIDATION_FAILED", "valid_to BEYOND_MAXIMUM"},
		{"without a reason", x.ana, map[string]any{"reason": "  "}, 422, "VALIDATION_FAILED", ""},
		{"an unknown field", x.ana, map[string]any{"permission": "org.lifecycle.close"}, 400, "MALFORMED", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := matrixPrivateState(t, x.deviceFixtureState)
			status, v := x.send(t, tc.from, x.base+"/delegations/create", x.command(t, tc.from, x.joao, tc.edit))
			e, _ := v["error"].(map[string]any)
			if status != tc.status || e["code"] != tc.code {
				t.Fatal("answer", status, v)
			}
			detail := ""
			for _, item := range e["details"].([]any) {
				d := item.(map[string]any)
				detail = strings.TrimSpace(fmt.Sprint(d["field"], " ", d["code"]))
			}
			if detail != tc.detail {
				t.Fatal("detail", detail)
			}
			if matrixPrivateState(t, x.deviceFixtureState) != before {
				t.Fatal("a refused delegation left something behind")
			}
		})
	}
	if x.reviews(t, x.joao) != 403 {
		t.Fatal("a refused delegation has an effect")
	}

	x.give(t, x.ana, x.joao, map[string]any{"valid_to": at(90*day - time.Hour)})
	// Narrower than the assignment is accepted, and so is the same unit.
	x.give(t, ivo, x.joao, map[string]any{"role": "APPROVER"})
	x.give(t, norte, x.joao, map[string]any{"scope": "UNIT", "target_id": x.unit})
	x.give(t, owner, x.joao, map[string]any{"role": "FINANCE"})
	x.give(t, x.ana, x.joao, map[string]any{"scope": "ASSET", "target_id": x.vehicle.AssetID})
}

// B-BR-EMP-723: the effect ends with everything behind it, by the server
// clock and without a new sign-in. The two authority reads agree on each.
func TestDelegationLivesOnlyWithTheRightBehindIt(t *testing.T) {
	x := delegationHTTP(t)
	set := func(p matrixPerson, state string) { t.Helper(); x.membership(t, p, state) }
	agree := func(p matrixPerson, want int) {
		t.Helper()
		if got := x.received(t, p); got != want {
			t.Fatal("received assignments", got, want)
		}
	}
	for _, tc := range []struct {
		name string
		stop func(from, to matrixPerson, source, id string)
		// resume undoes a reversible cause.
		resume func(from, to matrixPerson)
		state  string
	}{
		{"delegator suspended", func(from, _ matrixPerson, _, _ string) { set(from, "SUSPENDED") }, func(from, _ matrixPerson) { set(from, "ACTIVE") }, "INEFFECTIVE"},
		{"assignment ended", func(_, _ matrixPerson, source, _ string) {
			x.sql(t, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND id=$2`, x.org, source)
		}, nil, "INEFFECTIVE"},
		{"delegator leaves", func(from, _ matrixPerson, _, _ string) {
			x.sql(t, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, x.org, from.member)
			set(from, "ENDED")
		}, nil, "INEFFECTIVE"},
		{"delegator account blocked", func(from, _ matrixPerson, _, _ string) {
			if _, err := x.f.Admin.Exec(t.Context(), `UPDATE accounts SET status='suspended' WHERE id=$1`, from.account); err != nil {
				t.Fatal(err)
			}
		}, func(from, _ matrixPerson) {
			if _, err := x.f.Admin.Exec(t.Context(), `UPDATE accounts SET status='active' WHERE id=$1`, from.account); err != nil {
				t.Fatal(err)
			}
		}, "INEFFECTIVE"},
		{"delegator account being deleted", func(from, _ matrixPerson, _, _ string) {
			if _, err := x.f.Admin.Exec(t.Context(), `INSERT INTO payment_billing_exits(id,account_id,operation_key,reason,state,requested_at,last_event_at) VALUES($1,$2,'synthetic-delegation','ACCOUNT_DELETION','PENDING',clock_timestamp(),clock_timestamp())`, onboardingID(t), from.account); err != nil {
				t.Fatal(err)
			}
		}, nil, "INEFFECTIVE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
			source := x.source(t, from)
			id := x.give(t, from, to, nil)
			if x.reviews(t, to) != 200 {
				t.Fatal("no effect")
			}
			agree(to, 1)
			tc.stop(from, to, source, id)
			if x.reviews(t, to) != 403 || x.state(t, x.owner, id) != tc.state {
				t.Fatal("still in effect", x.state(t, x.owner, id))
			}
			agree(to, 0)
			if tc.resume != nil {
				tc.resume(from, to)
				if x.reviews(t, to) != 200 {
					t.Fatal("not resumed")
				}
				agree(to, 1)
			}
		})
	}

	t.Run("a new assignment does not revive it", func(t *testing.T) {
		from, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
		x.give(t, from, to, nil)
		matrixAssign(t, x.deviceFixtureState, from, "FLEET_MANAGER", "ORG", "ACTIVE")
		if x.reviews(t, to) != 403 {
			t.Fatal("revived")
		}
	})
	t.Run("substitute suspended", func(t *testing.T) {
		from, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
		id := x.give(t, from, to, nil)
		set(to, "SUSPENDED")
		if status, _ := x.send(t, to, x.base+"/trips/review/list", map[string]any{"limit": 1}); status != 403 && status != 404 {
			t.Fatal("a suspended substitute acts", status)
		}
		if x.state(t, from, id) != "INEFFECTIVE" {
			t.Fatal("state", x.state(t, from, id))
		}
		agree(to, 0)
	})
	t.Run("the server clock starts and ends it", func(t *testing.T) {
		from, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
		start := lifecycleDBNow(t, x.legalFixtureState).Add(1500 * time.Millisecond)
		id := x.give(t, from, to, map[string]any{"valid_from": start.Format(time.RFC3339Nano), "valid_to": start.Add(2 * time.Second).Format(time.RFC3339Nano)})
		if x.reviews(t, to) != 403 || x.state(t, from, id) != "SCHEDULED" {
			t.Fatal("before the start")
		}
		sleep := func(until time.Time) {
			if _, err := x.f.Admin.Exec(t.Context(), `SELECT pg_sleep(GREATEST(0,EXTRACT(epoch FROM($1::timestamptz-clock_timestamp())))+0.01)`, until); err != nil {
				t.Fatal(err)
			}
		}
		sleep(start)
		if x.reviews(t, to) != 200 {
			t.Fatal("not started")
		}
		sleep(start.Add(2 * time.Second))
		if x.reviews(t, to) != 403 || x.state(t, from, id) != "ENDED" {
			t.Fatal("not ended", x.state(t, from, id))
		}
		agree(to, 0)
		x.ask(t, from, "/delegations/"+id+"/revoke", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 409, "CONFLICT", "")
	})
	t.Run("a finite assignment ends it first", func(t *testing.T) {
		from, to := x.person(t, "", ""), x.person(t, "", "")
		until := lifecycleDBNow(t, x.legalFixtureState).Add(2 * time.Second)
		x.sql(t, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,valid_to,assigned_by,reason) VALUES($1,$2,$3,'FLEET_MANAGER','ORG',$1,clock_timestamp(),$4,$5,'Synthetic finite')`, x.org, onboardingID(t), from.member, until, x.legalFixtureState.member)
		var source string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND role='FLEET_MANAGER'`, x.org, from.member).Scan(&source); err != nil {
			t.Fatal(err)
		}
		x.give(t, from, to, map[string]any{"assignment_id": source})
		if x.reviews(t, to) != 200 {
			t.Fatal("no effect")
		}
		if _, err := x.f.Admin.Exec(t.Context(), `SELECT pg_sleep(GREATEST(0,EXTRACT(epoch FROM($1::timestamptz-clock_timestamp())))+0.01)`, until); err != nil {
			t.Fatal(err)
		}
		if x.reviews(t, to) != 403 {
			t.Fatal("outlived the assignment")
		}
	})
	t.Run("a suspended company", func(t *testing.T) {
		from, to := x.person(t, "FLEET_MANAGER", "ORG"), x.person(t, "", "")
		id := x.give(t, from, to, map[string]any{"role": "FLEET_MANAGER"})
		x.sql(t, `UPDATE organizations SET state='SUSPENDED',suspension_reason='SECURITY',revision=revision+1 WHERE org_id=$1`, x.org)
		if x.reviews(t, to) != 200 {
			t.Fatal("reads stop with the company")
		}
		x.ask(t, from, "/delegations/create", x.command(t, from, x.joao, nil), 403, "ORG_SUSPENDED", "")
		if v := x.end(t, from, id); v["state"] != "ENDED" {
			t.Fatal("a suspended company cannot take a right back", v)
		}
		if x.reviews(t, to) != 403 {
			t.Fatal("still in effect")
		}
	})
}

// received counts the delegated assignments of a member and refuses any
// difference between the two authority reads.
func (x delegationState) received(t *testing.T, p matrixPerson) int {
	t.Helper()
	store := accesspg.NewStore(x.f.Runtime)
	delegated := func(assignments []permission.Assignment) []string {
		ids := []string{}
		for _, a := range assignments {
			v, err := a.Snapshot(x.scope)
			if err != nil {
				t.Fatal(err)
			}
			if a.Delegated() {
				ids = append(ids, v.ID)
			}
		}
		slices.Sort(ids)
		return ids
	}
	candidates, err := store.Candidates(t.Context(), x.scope, p.member)
	if err != nil {
		t.Fatal(err)
	}
	first := delegated(candidates)
	authority, err := store.LoadAuthority(t.Context(), x.scope, p.account)
	if err != nil {
		t.Fatal(err)
	}
	if second := delegated(authority.Assignments); !slices.Equal(first, second) {
		t.Fatal("the two authority reads differ", first, second)
	}
	return len(first)
}
