//go:build integration

package adapters_test

import (
	"fmt"
	"testing"

	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
)

// capability turns the organizations capability of the company on or off.
func (x *scheduleState) capability(t *testing.T, enabled bool) {
	t.Helper()
	x.asCompany(t, x.scope.OrgID().String(), `UPDATE org_capabilities SET enabled=$2,revision=revision+1 WHERE org_id=$1 AND capability='organizations'`,
		x.scope.OrgID().String(), enabled)
}

// B-BR-EMP-858, 859: a company whose organizations capability is off asks for no
// file, and may still pause and end what it has.
func TestReportScheduleFollowsTheCapability(t *testing.T) {
	x := scheduleFixture(t)
	id := x.create(t, x.owner.member)
	other := x.create(t, x.owner.member)
	x.capability(t, false)
	x.run(t)
	if got := x.runs(t) + x.jobsOf(t) + " " + x.schedule(t, id); got != "0 ACTIVE//true/1" {
		t.Fatal("ran without the capability", got)
	}
	x.call(t, x.router, x.owner, "save", createBody(t, "WEEKLY", x.owner.member), 403, "ENTITLEMENT_REQUIRED", "")
	x.call(t, x.router, x.owner, "save", x.change(t, "PAUSE", id, 1), 200, "", "")
	x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", id, 2), 403, "ENTITLEMENT_REQUIRED", "")
	x.call(t, x.router, x.owner, "save", x.change(t, "END", id, 2), 200, "", "")
	// Turned on again, the one still running gives one report.
	x.capability(t, true)
	x.run(t)
	if got := x.jobsOf(t) + " " + x.schedule(t, other); got != "1 ACTIVE//true/1" {
		t.Fatal("after the capability returns", got)
	}
}

// B-BR-EMP-858, 861: members who only read do not use up the places of the ones
// who may receive a report.
func TestReportScheduleReadersDoNotCrowdCandidates(t *testing.T) {
	x := scheduleFixture(t)
	org := x.scope.OrgID().String()
	// Without a profile name the order is the membership id: these come first.
	const id = `('00000000-0000-4000-%s-'||lpad(n::text,12,'0'))::uuid`
	account, employee, member, assignment := fmt.Sprintf(id, "8001"), fmt.Sprintf(id, "8002"), fmt.Sprintf(id, "8003"), fmt.Sprintf(id, "8004")
	const series = ` FROM generate_series(1,101) n`
	x.asCompany(t, org, `INSERT INTO accounts(id,alias,status) SELECT `+account+`,'synreader'||n,'active'`+series)
	x.asCompany(t, org, `INSERT INTO org_employee_identities(org_id,id,state) SELECT $1::uuid,`+employee+`,'ACTIVE'`+series, org)
	x.asCompany(t, org, `INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state) SELECT $1::uuid,`+member+`,`+employee+`,`+account+`,'EXISTING_ACCOUNT','INVITED'`+series, org)
	x.asCompany(t, org, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason)
		SELECT $1::uuid,`+assignment+`,`+member+`,'SUPERVISOR','ORG',$1::uuid,clock_timestamp()-interval '1 minute',$2::uuid,'synthetic reader'`+series, org, x.owner.member)
	x.asCompany(t, org, `UPDATE org_memberships SET state='ACTIVE',revision=revision+1 WHERE org_id=$1::uuid AND state='INVITED'`, org)
	out := x.call(t, x.router, x.owner, "list", map[string]any{}, 200, "", "")
	offered := map[any]bool{}
	for _, raw := range out["candidates"].([]any) {
		offered[raw.(map[string]any)["membership_id"]] = true
	}
	if !offered[x.owner.member] || !offered[x.finance.member] || !offered[x.clerk.member] || offered["00000000-0000-4000-8003-000000000001"] {
		t.Fatal("candidates", len(offered), out["candidates"])
	}
}

// B-BR-EMP-860: the files of one schedule that fail together are told to the
// owner once, with their number.
func TestReportScheduleTellsFailuresOnce(t *testing.T) {
	x := scheduleFixture(t)
	org := x.scope.OrgID().String()
	x.create(t, x.owner.member, x.finance.member, x.clerk.member)
	x.run(t)
	x.asCompany(t, org, `DELETE FROM job_queue WHERE kind=$1`, exportpg.BuildKind)
	x.asCompany(t, org, `UPDATE org_export_jobs SET state='FAILED',failure_code='EXPORT_ATTEMPTS_EXHAUSTED' WHERE org_id=$1 AND state='QUEUED'`, org)
	x.run(t)
	x.run(t)
	if got := x.count(t, `state='FAILED'`); got != "3" {
		t.Fatal("failed runs", got)
	}
	got := x.text(t, `SELECT string_agg(r.params->>'count',',') FROM org_notification_notices n
		JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id) WHERE r.org_id=$1 AND r.kind='rpt.schedule.skipped'`)
	if got != "3" {
		t.Fatal("skipped notices", got)
	}
}
