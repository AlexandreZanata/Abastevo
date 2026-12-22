//go:build integration

package adapters_test

import (
	"slices"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/checklist"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
)

// duty is one decision about a record of the person behind the delegation.
type duty struct {
	name, path string
	body       map[string]any
	// code is the answer to a substitute of a party of the record.
	status           int
	code, permission string
}

func (x delegationState) refuse(t *testing.T, who matrixPerson, duties []duty) {
	t.Helper()
	for _, d := range duties {
		t.Run(d.name+" refused", func(t *testing.T) { x.ask(t, who, d.path, d.body, d.status, d.code, d.permission) })
	}
}

// decide proves that the same command passes through another delegation and
// that its audit event names the actor and that delegation.
func (x delegationState) decide(t *testing.T, who matrixPerson, duties []duty, delegations ...string) {
	t.Helper()
	for _, d := range duties {
		t.Run(d.name+" by another delegation", func(t *testing.T) {
			x.ask(t, who, d.path, d.body, 200, "", "")
			var actor, used string
			if err := x.f.Admin.QueryRow(t.Context(), `SELECT actor_id::text,COALESCE(delegation_id::text,'') FROM org_audit_events WHERE org_id=$1 AND (operation_id=$2 OR action IN ('find.finding.decided','maint.workorder.reviewed') AND actor_id=$3) ORDER BY recorded_at DESC LIMIT 1`, x.org, d.body["operation_id"], who.account).Scan(&actor, &used); err != nil {
				t.Fatal(err)
			}
			if actor != who.account || !slices.Contains(delegations, used) {
				t.Fatal("audit attribution", actor == who.account, used, delegations)
			}
		})
	}
}

// B-BR-EMP-725..726, BUC-EMP-382. No delegation decides a record of the
// person who gave it; one given by somebody else does, under its own name.
func TestDelegationNeverDecidesTheGiversRecords(t *testing.T) {
	x := delegationHTTP(t)
	d := x.syncFixtureState
	trips := tripFixtureOn(t, x.selfIntakeState)
	run := runFixtureOn(t, handlingState{incidentState: incidentFixtureOn(t, eventFixtureOn(t, trips))})
	accepted := func(op protocol.Operation, want string) protocol.Acknowledgement {
		t.Helper()
		ack := x.signed.dispatch(t, op, 200)
		if ack.Result() != want {
			t.Fatal("fixture operation", op.Snapshot().Type, ack.Result(), ack.Code())
		}
		return ack
	}
	at := trips.declaredNow(t)
	first := trips.startOp(t, d, at, absentReading)
	accepted(first, protocol.Accepted)
	accepted(trips.finishOp(t, d, tripOf(first), at.Add(time.Hour), absentReading), protocol.Accepted)
	late := accepted(run.eventOp(t, d, tripOf(first), "NOTE", "Observação tardia", at.Add(2*time.Hour), nil), protocol.AcceptedForReview)
	accepted(trips.operation(t, d, tripapp.SubmitOperationType, tripOf(first), at.Add(90*time.Minute), map[string]any{}, func(raw, _ map[string]any) {
		raw["entity"] = map[string]any{"type": tripapp.ReviewEntityType, "id": tripOf(first), "expected_revision": 1}
	}), protocol.Accepted)
	open := trips.startOp(t, d, at.Add(2*time.Hour), absentReading)
	accepted(open, protocol.Accepted)
	report := run.reportOp(t, d, damagePayload(trips.vehicle.AssetID, nil), trips.declaredNow(t), nil)
	accepted(report, protocol.Accepted)
	run.blockingRun(t, run.template(t, checklist.Departure, organizationTarget()))
	fuel := x.op(t, d, x.declaredNow(t), nil)
	accepted(fuel, protocol.Accepted)
	toll, owed := x.directOp(t, d, x.declaredNow(t), nil), x.directOp(t, d, x.declaredNow(t), func(_, p map[string]any) {
		p["payer"], p["paid_total"], p["company_amount"] = "EMPLOYEE", "3250", "3250"
	})
	accepted(toll, protocol.Accepted)
	accepted(owed, protocol.Accepted)
	if _, _, _, err := storeMeterHeldReview(t, d, meterReviewStore(t, d), meterObservedCommand(t, x.vehicle, lifecycleDBNow(t, x.legalFixtureState).Add(-time.Second).Truncate(time.Microsecond), 7)); err != nil {
		t.Fatal("held reading", err)
	}
	command := func(revision int, fields map[string]any) map[string]any {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision}
		for k, v := range fields {
			body[k] = v
		}
		return body
	}
	one := func(sql string) string {
		t.Helper()
		var id string
		if err := x.f.Admin.QueryRow(t.Context(), sql, x.org).Scan(&id); err != nil {
			t.Fatal(sql, err)
		}
		return id
	}
	owedID := owed.Snapshot().Entity.ID
	for i, decision := range []string{"OPEN", "APPROVE"} {
		x.ask(t, x.owner, "/expenses/"+owedID+"/review/decide", command(i+1, map[string]any{"decision": decision}), 200, "", "")
	}
	day := one(`SELECT reporting_day::text FROM org_expenses WHERE org_id=$1 AND payer='EMPLOYEE'`)
	today := one(`SELECT timezone(time_zone,clock_timestamp())::date::text FROM organizations WHERE org_id=$1`)
	giving := func(amount string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "employee_id": d.person.employee, "amount_centavos": amount, "given_on": today, "method": "PIX", "reason": "Synthetic"}
	}
	advance := x.ask(t, x.owner, "/advances/give", giving("9000"), 200, "", "")["advance_id"].(string)

	// The driver answers for the whole company too, and passes that on.
	orphan := accepted(x.op(t, d, x.declaredNow(t), tank(onboardingID(t), "184195000")), protocol.AcceptedForReview)
	borrowed := accepted(x.op(t, d, x.declaredNow(t), func(e, p map[string]any) {
		tank(onboardingID(t), "184196000")(e, p)
		p["responsible_employee_id"] = x.owner.employee
	}), protocol.AcceptedForReview)
	driver := incidentLogin(t, d.person, x.router)
	x.sql(t, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'OWNER','ORG',$1,clock_timestamp(),$4,'Synthetic second owner')`, x.org, onboardingID(t), driver.member, x.legalFixtureState.member)
	for _, role := range []string{"FLEET_MANAGER", "FINANCE", "APPROVER"} {
		x.give(t, driver, x.joao, map[string]any{"role": role})
	}
	second := x.driver(t)
	signed := x.signed
	signed.syncFixtureState = second
	x.assign(t, second.person.employee, x.vehicle.AssetID, fleet.PrimaryAssignment, nil, nil)
	const forbidden = "FORBIDDEN"
	drivers := []duty{
		{"trip review", "/trips/" + tripOf(first) + "/review/decide", command(1, map[string]any{"decision": "APPROVE", "reason": ""}), 403, forbidden, "trip.trip.review"},
		{"held event", "/sync/reviews/trips/" + late.Snapshot().ReviewItemID + "/resolve", command(1, map[string]any{"decision": "REFUSE", "reason": "Synthetic"}), 403, forbidden, "trip.trip.review"},
		{"closing the open trip", "/trips/" + tripOf(open) + "/close", command(1, map[string]any{"reason": "Synthetic", "missing_reading_reason": "Synthetic"}), 403, forbidden, "trip.trip.close_for_other"},
		{"incident", "/incidents/reports/" + one(`SELECT id::text FROM org_incident_reports WHERE org_id=$1`) + "/decide", command(1, map[string]any{"action": "ACKNOWLEDGE"}), 403, forbidden, "check.incident.manage"},
		{"blocking checklist", "/checklists/runs/" + one(`SELECT id::text FROM org_checklist_runs WHERE org_id=$1`) + "/release", command(1, map[string]any{"reason": "Synthetic"}), 403, forbidden, "check.incident.manage"},
		{"fueling review", "/fuelings/" + fuel.Snapshot().Entity.ID + "/review/decide", command(1, map[string]any{"decision": "OPEN"}), 403, forbidden, "fuel.fueling.review"},
		{"expense review", "/expenses/" + toll.Snapshot().Entity.ID + "/review/decide", command(1, map[string]any{"decision": "OPEN"}), 403, forbidden, "exp.expense.review"},
		{"held reading", "/sync/reviews/meter-readings/" + one(`SELECT i.id::text FROM org_sync_review_items i JOIN org_meter_held_readings h ON (h.org_id,h.review_item_id)=(i.org_id,i.id) WHERE i.org_id=$1`) + "/resolve", command(1, map[string]any{"decision": "REFUSE", "reason": "Synthetic"}), 403, forbidden, "meter.reading.correct"},
		{"held fueling", "/sync/reviews/fuelings/" + orphan.Snapshot().ReviewItemID + "/resolve", heldDecision(t, "REFUSE", "Synthetic"), 403, forbidden, "fuel.fueling.review"},
		{"reimbursement", "/reimbursements/" + owedID + "/pay", command(1, map[string]any{"amount_centavos": "3250", "paid_on": day, "method": "TRANSFER", "note": ""}), 409, "SELF_APPROVAL", ""},
		{"advance", "/advances/give", giving("1000"), 409, "SELF_APPROVAL", ""},
		{"return of an advance", "/advances/" + advance + "/return", command(1, map[string]any{"amount_centavos": "100", "returned_on": today, "method": "CASH"}), 409, "SELF_APPROVAL", ""},
	}
	x.refuse(t, x.joao, drivers)
	// Reading them stays open: the substitute sees the whole queue.
	for _, path := range []string{"/trips/" + tripOf(first) + "/review/read", "/fuelings/" + fuel.Snapshot().Entity.ID + "/review/read", "/expenses/" + toll.Snapshot().Entity.ID + "/review/read"} {
		x.ask(t, x.joao, path, map[string]any{}, 200, "", "")
	}

	// The owner asked for a repair, chose its quote and raised a finding.
	bia := x.person(t, "", "")
	for _, role := range []string{"FLEET_MANAGER", "FINANCE", "APPROVER"} {
		x.give(t, x.owner, bia, map[string]any{"role": role})
	}
	order := x.ask(t, x.owner, "/maintenance/work-orders/save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE", "asset_id": x.vehicle.AssetID, "kind": "CORRECTIVE", "description": "Freio"}, 200, "", "")["result"].(map[string]any)["work_order_id"].(string)
	x.ask(t, x.owner, "/maintenance/work-orders/save", command(1, map[string]any{"action": "QUOTE", "work_order_id": order, "selected_quote_cents": 50000, "quote_valid_until": time.Now().UTC().Add(48 * time.Hour).Format(time.DateOnly), "tolerance_percent": 10}), 200, "", "")
	finding := x.ask(t, x.owner, "/intelligence/findings/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "RAISE_OR_DETECT", "synthetic_signal_kind": "FT-001", "subject_key": "fuel:delegation", "asset_id": x.vehicle.AssetID, "author_membership_id": x.owner.member}, 200, "", "")["result"].(map[string]any)["finding_id"].(string)
	owners := []duty{
		{"work order", "/maintenance/work-orders/review/decide", command(2, map[string]any{"work_order_id": order, "decision": "APPROVE", "approved_cents": 50000, "reason": "Synthetic"}), 409, "SELF_APPROVAL", ""},
		{"finding", "/intelligence/findings/decide", command(1, map[string]any{"action": "CONFIRM", "finding_id": finding, "reason": "Synthetic"}), 409, "SELF_APPROVAL", ""},
	}
	owners = append(owners, duty{"held fueling of the giver", "/sync/reviews/fuelings/" + borrowed.Snapshot().ReviewItemID + "/resolve", heldDecision(t, "REFUSE", "Synthetic"), 409, "SELF_APPROVAL", ""})
	x.refuse(t, bia, owners)
	x.refuse(t, bia, []duty{{"handing a trip to the giver", "/trips/" + tripOf(open) + "/handover", command(1, map[string]any{"receiver_membership_id": x.owner.member, "reason": "Synthetic"}), 409, "SELF_APPROVAL", ""}})

	// Somebody without a part in the records gives the same roles.
	other := x.person(t, "OWNER", "ORG")
	ids := map[string][]string{}
	for _, to := range []matrixPerson{x.joao, bia} {
		for _, role := range []string{"FLEET_MANAGER", "FINANCE", "APPROVER"} {
			ids[to.member] = append(ids[to.member], x.give(t, other, to, map[string]any{"role": role}))
		}
	}
	x.decide(t, x.joao, drivers, ids[x.joao.member]...)
	x.decide(t, bia, owners, ids[bia.member]...)

	// An own role needs no delegation, and the trail names none.
	matrixAssign(t, x.deviceFixtureState, x.joao, "SUPERVISOR", "ORG", "ACTIVE")
	x.decide(t, x.joao, []duty{{name: "own right", path: drivers[3].path, body: command(2, map[string]any{"action": "TREAT", "note": "Synthetic"})}}, "")

	// Nor does a delegation let anybody decide the own record.
	author := incidentLogin(t, second.person, x.router)
	x.give(t, other, author, map[string]any{"role": "FLEET_MANAGER"})
	own := signed.dispatch(t, x.op(t, second, x.declaredNow(t), tank(onboardingID(t), "184197000")), 200)
	x.refuse(t, author, []duty{{"the own held fueling", "/sync/reviews/fuelings/" + own.Snapshot().ReviewItemID + "/resolve", heldDecision(t, "ACCEPT", ""), 409, "SELF_APPROVAL", ""}})
}
