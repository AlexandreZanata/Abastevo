//go:build integration

package adapters_test

import (
	"strings"
	"testing"
	"time"
)

// storedSchedule writes a schedule as the release before this one could leave
// it: paused, with recipients nobody checked against the company.
func (x *scheduleState) storedSchedule(t *testing.T, state string, recipients ...string) string {
	t.Helper()
	id := onboardingID(t)
	x.asCompany(t, x.scope.OrgID().String(), `INSERT INTO org_report_schedules(org_id,id,operation_id,owner_membership_id,report_kind,cadence,recipient_membership_ids_json,state)
		VALUES($1,$2,$3,$4,$5,'WEEKLY',to_jsonb($6::text[]),$7)`, x.scope.OrgID().String(), id, onboardingID(t), x.owner.member, summaryReport, recipients, state)
	return id
}

func (x *scheduleState) fillQueue(t *testing.T, actor matrixPerson) {
	t.Helper()
	for range 3 {
		matrixCall(t, x.deviceFixtureState, x.router, actor, x.base+"/reports/exports/request",
			map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": summaryReport, "parameters": map[string]any{}}, 202, "", "", nil)
	}
}

func (x *scheduleState) count(t *testing.T, where string) string {
	t.Helper()
	return x.text(t, `SELECT count(*)::text FROM org_report_schedule_runs WHERE org_id=$1 AND `+where)
}

// B-BR-EMP-858, 859: a recipient that is not a membership of the company is
// refused at resume and never fails a pass.
func TestReportScheduleUnknownRecipient(t *testing.T) {
	x := scheduleFixture(t)
	fx := x.deviceFixtureState
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	for name, recipient := range map[string]string{"unknown": onboardingID(t), "other company": foreign.member} {
		id := x.storedSchedule(t, "PAUSED", x.owner.member, recipient)
		t.Log(name)
		x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", id, 1), 422, "VALIDATION_FAILED", "")
	}
	// One that is already running: the others get their file and the owner
	// hears once about the recipient.
	stored := x.storedSchedule(t, "ACTIVE", x.owner.member, onboardingID(t))
	x.asCompany(t, x.scope.OrgID().String(), `UPDATE org_report_schedules SET next_due_at=$2 WHERE id=$1`, stored, time.Now().Add(-time.Minute))
	x.now = time.Now()
	x.run(t)
	x.run(t)
	if got := x.runs(t) + " " + x.jobsOf(t); got != "owner:REQUESTED 1" {
		t.Fatal("valid recipient", got)
	}
	if n := x.notices(t, x.owner.member, "rpt.schedule.skipped"); n != 1 {
		t.Fatal("skipped notices", n)
	}
	if got := x.schedule(t, stored); got != "ACTIVE//true/1" {
		t.Fatal("schedule", got)
	}
	// Someone who left is still a membership: the schedule can be resumed.
	matrixAssign(t, fx, x.clerk, "DRIVER", "SELF", "ACTIVE")
	left := x.storedSchedule(t, "PAUSED", x.clerk.member)
	x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", left, 1), 200, "", "")
}

// B-BR-EMP-859: the day of waiting starts at the first refusal, not at the due
// instant, and a stop of the worker does not use it up.
func TestReportScheduleLateRunWaitsForRoom(t *testing.T) {
	x := scheduleFixture(t)
	for range 4 {
		x.create(t, x.finance.member)
	}
	x.create(t, x.finance.member)
	x.now = x.now.Add(48 * time.Hour)
	x.run(t)
	if got := x.count(t, `state='REQUESTED'`) + " " + x.count(t, `state='SKIPPED'`); got != "3 0" {
		t.Fatal("first late pass", got)
	}
	x.now = x.now.Add(72 * time.Hour)
	x.run(t)
	if got := x.count(t, `state='SKIPPED'`); got != "0" {
		t.Fatal("skipped after a stop", got)
	}
	x.build(t)
	x.now = x.now.Add(15 * time.Minute)
	x.run(t)
	if got := x.count(t, `state IN ('REQUESTED','NOTIFIED')`) + " " + x.count(t, `state='SKIPPED'`); got != "5 0" {
		t.Fatal("after room", got)
	}
}

// B-BR-EMP-859: schedules that wait for room do not hold the places of a pass.
func TestReportScheduleWaitingDoesNotBlockOthers(t *testing.T) {
	x := scheduleFixture(t)
	for range 5 {
		x.create(t, x.finance.member)
	}
	last := x.create(t, x.owner.member)
	x.asCompany(t, x.scope.OrgID().String(), `UPDATE org_report_schedules SET next_due_at=next_due_at+interval '1 second' WHERE id=$1`, last)
	x.fillQueue(t, x.finance)
	x.run(t)
	x.now = x.now.Add(15 * time.Minute)
	x.run(t)
	if got := x.count(t, `state='REQUESTED'`); got != "1" {
		t.Fatal("the owner's report waits behind a full queue", got)
	}
}

// B-BR-EMP-858, 861: only who may export and read the report is offered.
func TestReportScheduleCandidatesMayExport(t *testing.T) {
	x := scheduleFixture(t)
	fx := x.deviceFixtureState
	for _, role := range []string{"SUPERVISOR", "APPROVER"} {
		person := matrixNewPerson(t, fx, x.router)
		matrixAssign(t, fx, person, role, "ORG", "ACTIVE")
		out := x.call(t, x.router, x.owner, "list", map[string]any{}, 200, "", "")
		for _, raw := range out["candidates"].([]any) {
			if raw.(map[string]any)["membership_id"] == person.member {
				t.Fatal(role, "offered", raw)
			}
		}
	}
}

// B-BR-EMP-858: one route stores schedules, and resume respects the cap.
func TestReportScheduleCapHasNoOtherDoor(t *testing.T) {
	x := scheduleFixture(t)
	matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+"/consolidation/grants/save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "action": "REPORT_SCHEDULE", "report_kind": summaryReport,
		"cadence": "WEEKLY", "recipient_membership_ids": []string{x.owner.member},
	}, 422, "VALIDATION_FAILED", "", nil)
	stored := x.storedSchedule(t, "PAUSED", x.owner.member)
	for range 19 {
		x.create(t, x.owner.member)
	}
	// A second stored row brings the company over the cap.
	other := x.storedSchedule(t, "PAUSED", x.owner.member)
	x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", stored, 1), 200, "", "")
	x.call(t, x.router, x.owner, "save", x.change(t, "RESUME", other, 1), 409, "CONFLICT", "")
	if got := x.schedule(t, other); !strings.HasPrefix(got, "PAUSED/") {
		t.Fatal(got)
	}
}
