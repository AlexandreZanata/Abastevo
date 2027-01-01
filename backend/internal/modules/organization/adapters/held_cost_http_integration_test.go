//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/go-chi/chi/v5"
)

// heldCostState is the composed company panel and signed route under the
// deployed runtime role, with one signed driver device (B-BR-EMP-637).
type heldCostState struct {
	expenseState
	router        chi.Router
	owner         matrixPerson
	signed        meterIntakeHTTPFixture
	fuels, spends string
}

func heldCostHTTP(t *testing.T) heldCostState {
	t.Helper()
	x, router, owner := budgetHTTP(t)
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	server.Client().Timeout = 12 * time.Second
	base := "/v1/orgs/" + x.scope.OrgID().String()
	return heldCostState{expenseState: x, router: router, owner: owner, signed: meterIntakeHTTPFixture{syncFixtureState: x.syncFixtureState, server: server, path: base + "/sync/operations"},
		fuels: base + "/sync/reviews/fuelings", spends: base + "/sync/reviews/expenses"}
}

func (x heldCostState) call(t *testing.T, who matrixPerson, path string, body any, status int, code string) map[string]any {
	t.Helper()
	missing := ""
	if code == "FORBIDDEN" {
		missing = "exp.expense.review"
		if strings.HasPrefix(path, x.fuels) {
			missing = "fuel.fueling.review"
		}
	}
	return matrixCall(t, x.deviceFixtureState, x.router, who, path, body, status, code, missing, nil)
}

func (x heldCostState) queue(t *testing.T, path, state string) []any {
	t.Helper()
	items, ok := x.call(t, x.owner, path+"/list", map[string]any{"limit": 50, "state": state}, 200, "")["items"].([]any)
	if !ok {
		t.Fatal("held cost queue has no items field")
	}
	return items
}

func heldDecision(t *testing.T, kind, reason string) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "decision": kind, "reason": reason}
}

// tank is the 48 L the driver paid in cash at a synthetic place.
func tank(trip string, value string) func(envelope, payload map[string]any) {
	return func(e, p map[string]any) {
		p["quantity"], p["paid_total"], p["unit_price"], p["payer"], p["payment_method"] = "48000", "29520", "6150", "EMPLOYEE", "CASH"
		p["reading"].(map[string]any)["value"] = value
		if trip != "" {
			e["soft_references"] = []any{map[string]any{"type": "trip", "id": trip}}
		}
	}
}

type heldFacts struct{ Fuelings, Readings, Expenses, Entries, Links, Effects, Held int }

func (x heldCostState) facts(t *testing.T, op protocol.Operation) heldFacts {
	t.Helper()
	var f heldFacts
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_fuelings WHERE org_id=$1 AND operation_id=$2),(SELECT count(*) FROM org_meter_readings WHERE org_id=$1 AND operation_id=$2),
 (SELECT count(*) FROM org_expenses WHERE org_id=$1 AND operation_id=$2 AND review_state='SUBMITTED'),(SELECT count(*) FROM org_fueling_review_entries WHERE org_id=$1 AND operation_id=$2),
 (SELECT count(*) FROM org_trip_cost_links WHERE org_id=$1 AND operation_id=$2),(SELECT count(*) FROM org_sync_effects WHERE org_id=$1 AND operation_id=$2),
 (SELECT count(*) FROM org_held_costs WHERE org_id=$1 AND operation_id=$2)`, x.scope.OrgID().String(), op.ID()).
		Scan(&f.Fuelings, &f.Readings, &f.Expenses, &f.Entries, &f.Links, &f.Effects, &f.Held); err != nil {
		t.Fatal(err)
	}
	return f
}

// BUC-EMP-348. The driver records 48 L and a toll, loses access and only then
// connects. The company sees both with their values, accepts one and refuses
// the other; the accepted cost enters the normal review once.
func TestHeldCostsAfterAccessEndedWaitForOneCompanyDecision(t *testing.T) {
	x := heldCostHTTP(t)
	d := x.syncFixtureState
	trips := tripFixtureOn(t, x.selfIntakeState)
	x.vehicle = trips.vehicle
	start := trips.startOp(t, d, trips.declaredNow(t), nil)
	if a := x.signed.dispatch(t, start, 200); a.Result() != protocol.Accepted {
		t.Fatal("trip source rejected", a.Result(), a.Code())
	}
	auditor, foreign := matrixNewPerson(t, x.deviceFixtureState, x.router), matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, auditor, "AUDITOR", "ORG", "ACTIVE")
	x.f.GrantLateIntake(t)
	if err := lateEndMembership(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	var ended time.Time
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT ended_at FROM org_memberships WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), d.source.MembershipID).Scan(&ended); err != nil {
		t.Fatal(err)
	}
	before := ended.UTC().Add(-time.Millisecond)
	fueling := x.op(t, d, before, tank(tripOf(start), "184330000"))
	toll := x.directOp(t, d, before, func(_, p map[string]any) { p["asset_id"] = x.vehicle.AssetID })
	after := x.op(t, d, ended.UTC().Add(time.Second), tank("", "184340000"))
	unknown := x.op(t, d, before, func(e, p map[string]any) { tank("", "184335000")(e, p); p["asset_id"] = onboardingID(t) })
	stranger := x.op(t, d, before, func(e, p map[string]any) {
		tank("", "184336000")(e, p)
		p["responsible_employee_id"] = onboardingID(t)
	})
	batch := []protocol.Operation{fueling, toll, after, unknown, stranger}
	acks, body, _ := lateHTTPBatch(t, x.signed, 200, batch...)
	for i, want := range []struct{ result, code string }{
		{protocol.AcceptedForReview, syncapp.LateHeldCode}, {protocol.AcceptedForReview, syncapp.LateHeldCode},
		{protocol.Rejected, syncapp.LateMembershipEndedCode}, {protocol.Rejected, "MALFORMED"}, {protocol.Rejected, "MALFORMED"},
	} {
		if acks[i].Result() != want.result || acks[i].Code() != want.code {
			t.Fatal("late cost receipt", i, acks[i].Result(), acks[i].Code())
		}
	}
	if _, again, _ := lateHTTPBatch(t, x.signed, 200, batch...); !bytes.Equal(body, again) {
		t.Fatal("a resend changed a held receipt")
	}
	if a, b := x.facts(t, fueling), x.facts(t, toll); a != (heldFacts{Held: 1}) || b != (heldFacts{Held: 1}) {
		t.Fatalf("a held cost stored a fact: %+v %+v", a, b)
	}
	item, tollItem := acks[0].Snapshot().ReviewItemID, acks[1].Snapshot().ReviewItemID

	items := x.queue(t, x.fuels, "OPEN")
	if len(items) != 1 {
		t.Fatal("fueling queue", len(items))
	}
	view := items[0].(map[string]any)
	cost := view["cost"].(map[string]any)
	if view["review_item_id"] != item || view["code"] != syncapp.LateHeldCode || view["own_item"] != false || view["blocked_reason"] != nil || view["asset_label"] == "" ||
		cost["quantity_milli"] != "48000" || cost["paid_centavos"] != "29520" || cost["payer"] != "EMPLOYEE" || cost["reading"].(map[string]any)["value"] != "184330000" ||
		view["trip"].(map[string]any)["linkable"] != true || view["author"].(map[string]any)["employee_id"] != d.person.employee || view["responsible"].(map[string]any)["employee_id"] != d.person.employee {
		t.Fatal("held fueling view", view)
	}
	if items := x.queue(t, x.spends, ""); len(items) != 1 || items[0].(map[string]any)["review_item_id"] != tollItem || items[0].(map[string]any)["cost"].(map[string]any)["category"] == nil {
		t.Fatal("expense queue", items)
	}
	// Each queue keeps to its own permission, records and organization.
	for _, path := range []string{x.fuels, x.spends} {
		x.call(t, auditor, path+"/list", map[string]any{}, 403, "FORBIDDEN")
		x.call(t, foreign, path+"/list", map[string]any{}, 403, "FORBIDDEN")
	}
	x.call(t, auditor, x.fuels+"/"+item+"/resolve", heldDecision(t, "REFUSE", "Synthetic"), 403, "FORBIDDEN")
	x.call(t, x.owner, x.spends+"/"+item+"/read", map[string]any{}, 404, "NOT_FOUND")
	x.call(t, x.owner, x.fuels+"/"+tollItem+"/read", map[string]any{}, 404, "NOT_FOUND")
	x.call(t, x.owner, x.fuels+"/"+onboardingID(t)+"/read", map[string]any{}, 404, "NOT_FOUND")
	x.call(t, x.owner, "/v1/orgs/"+onboardingID(t)+"/sync/reviews/fuelings/"+item+"/read", map[string]any{}, 404, "NOT_FOUND")
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "REFUSE", ""), 422, "VALIDATION_FAILED")
	stale := heldDecision(t, "ACCEPT", "")
	stale["revision"] = 2
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", stale, 409, "CONFLICT")

	accept := heldDecision(t, "ACCEPT", "")
	first := x.call(t, x.owner, x.fuels+"/"+item+"/resolve", accept, 200, "")
	resolution := first["resolution"].(map[string]any)
	if first["replayed"] != false || resolution["outcome"] != "ACCEPTED" || resolution["entity_revision"] != float64(1) {
		t.Fatal("accepted resolution", first)
	}
	if replay := x.call(t, x.owner, x.fuels+"/"+item+"/resolve", accept, 200, ""); replay["replayed"] != true || fmt.Sprint(replay["resolution"]) != fmt.Sprint(first["resolution"]) {
		t.Fatal("accepted replay", replay)
	}
	accept["reason"] = "Synthetic other"
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", accept, 409, "OPERATION_ID_REUSED")
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "REFUSE", "Synthetic"), 409, "CONFLICT")
	if f := x.facts(t, fueling); f != (heldFacts{Fuelings: 1, Readings: 1, Expenses: 1, Entries: 1, Links: 1, Effects: 1, Held: 1}) {
		t.Fatalf("accepted fueling facts: %+v", f)
	}
	var exact bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT f.received_at=a.received_at AND r.received_at=a.received_at AND f.review_state='SUBMITTED' AND f.revision=1 AND f.quantity=48000 AND f.paid_centavos=29520
  AND f.author_membership_id=$3 AND e.received_at=a.received_at AND e.paid_centavos=29520 AND r.value=184330000
 FROM org_fuelings f JOIN org_sync_acknowledgements a USING(org_id,operation_id) JOIN org_expenses e USING(org_id,operation_id) JOIN org_meter_readings r USING(org_id,operation_id)
 WHERE f.org_id=$1 AND f.operation_id=$2`, x.scope.OrgID().String(), fueling.ID(), d.source.MembershipID).Scan(&exact); err != nil || !exact {
		t.Fatal("accepted fueling lost its signed values or receipt", err)
	}
	base := "/v1/orgs/" + x.scope.OrgID().String()
	review := x.call(t, x.owner, base+"/fuelings/"+fueling.Snapshot().Entity.ID+"/review/read", map[string]any{}, 200, "")
	if review["state"] != "SUBMITTED" || review["linked_to_trip"] != true || review["quantity"] != "48000" {
		t.Fatal("accepted fueling is not in the normal review", review)
	}

	refused := x.call(t, x.owner, x.spends+"/"+tollItem+"/resolve", heldDecision(t, "REFUSE", "Pedágio de outro veículo"), 200, "")
	if refused["resolution"].(map[string]any)["outcome"] != "REFUSED" || x.facts(t, toll) != (heldFacts{Held: 1}) {
		t.Fatal("refused toll stored a cost", refused)
	}
	if got := x.call(t, x.owner, x.spends+"/"+tollItem+"/read", map[string]any{}, 200, ""); got["state"] != "RESOLVED_REFUSED" || got["resolution"].(map[string]any)["reason"] != "Pedágio de outro veículo" {
		t.Fatal("refused toll read", got)
	}
	if len(x.queue(t, x.fuels, "OPEN"))+len(x.queue(t, x.spends, "OPEN")) != 0 || len(x.queue(t, x.fuels, "RESOLVED_ACCEPTED")) != 1 || len(x.queue(t, x.spends, "RESOLVED_REFUSED")) != 1 {
		t.Fatal("resolved items stayed open")
	}
	if _, again, _ := lateHTTPBatch(t, x.signed, 200, batch...); !bytes.Equal(body, again) {
		t.Fatal("a decision changed the original receipt")
	}
	var audits int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='offl.review.resolved'`, x.scope.OrgID().String()).Scan(&audits); err != nil || audits != 2 {
		t.Fatal("one audit event per decision", audits, err)
	}
}

// A changed assignment and a disposed vehicle are decided by somebody else; an
// unknown trip is accepted without a link, and two reviewers resolve once.
func TestHeldCostsOfACurrentMemberAreNeverDecidedByTheAuthor(t *testing.T) {
	x := heldCostHTTP(t)
	d := x.syncFixtureState
	author := incidentLogin(t, d.person, x.router)
	matrixAssign(t, x.deviceFixtureState, author, "ADMIN", "ORG", "ACTIVE")
	deliver := func(who syncFixtureState, op protocol.Operation, result, code string) string {
		t.Helper()
		signed := x.signed
		signed.syncFixtureState = who
		ack := signed.dispatch(t, op, 200)
		if ack.Result() != result || ack.Code() != code || !bytes.Equal(ack.CanonicalBytes(), signed.dispatch(t, op, 200).CanonicalBytes()) {
			t.Fatal("held receipt", ack.Result(), ack.Code())
		}
		return ack.Snapshot().ReviewItemID
	}
	driver := x.driver(t)
	_, row := x.assign(t, driver.person.employee, x.vehicle.AssetID, fleet.PrimaryAssignment, nil, nil)
	changed := x.op(t, driver, row.from.Add(-time.Nanosecond), tank("", "184190000"))
	item := deliver(driver, changed, protocol.AcceptedForReview, "PERMISSION_CHANGED")

	// The driver is neither reviewer nor able to see the queue.
	x.call(t, incidentLogin(t, driver.person, x.router), x.fuels+"/"+item+"/read", map[string]any{}, 403, "FORBIDDEN")

	// The author holds the review permission and still cannot decide.
	orphan := x.op(t, d, x.declaredNow(t), tank(onboardingID(t), "184195000"))
	own := deliver(d, orphan, protocol.AcceptedForReview, "ORPHAN_REFERENCE")
	if got := x.call(t, author, x.fuels+"/"+own+"/read", map[string]any{}, 200, ""); got["own_item"] != true || got["trip"].(map[string]any)["linkable"] != false {
		t.Fatal("author's own item", got)
	}
	for _, kind := range []string{"ACCEPT", "REFUSE"} {
		x.call(t, author, x.fuels+"/"+own+"/resolve", heldDecision(t, kind, "Synthetic"), 409, "SELF_APPROVAL")
	}
	x.call(t, x.owner, x.fuels+"/"+own+"/resolve", heldDecision(t, "ACCEPT", ""), 200, "")
	if f := x.facts(t, orphan); f != (heldFacts{Fuelings: 1, Readings: 1, Expenses: 1, Entries: 1, Effects: 1}) {
		t.Fatalf("accepted orphan facts: %+v", f)
	}

	// Two reviewers decide at once: one resolution, one fueling.
	bodies := []map[string]any{heldDecision(t, "ACCEPT", ""), heldDecision(t, "ACCEPT", "")}
	codes := make([]int, 2)
	var wait sync.WaitGroup
	for i, who := range []matrixPerson{x.owner, author} {
		wait.Go(func() { codes[i] = heldPost(t.Context(), x.router, who, x.fuels+"/"+item+"/resolve", bodies[i]) })
	}
	wait.Wait()
	if codes[0]+codes[1] != 200+409 {
		t.Fatal("concurrent decisions", codes)
	}
	if f := x.facts(t, changed); f.Fuelings != 1 || f.Expenses != 1 || f.Readings != 1 {
		t.Fatalf("concurrent acceptance facts: %+v", f)
	}

	// Costs declared at or after the sale never reach the budget unseen.
	disposal := lifecycleDBNow(t, x.legalFixtureState).Truncate(time.Microsecond)
	dispose := lifecycleInputFor(t, x.legalFixtureState, fleet.Dispose, x.vehicle.AssetID, x.vehicleAt)
	dispose.At = disposal
	if _, _, err := lifecycleWrite(t, x.legalFixtureState, x.assets, lifecycleCommand(t, dispose)); err != nil {
		t.Fatal(err)
	}
	sold := x.directOp(t, d, disposal, func(_, p map[string]any) { p["asset_id"] = x.vehicle.AssetID })
	soldItem := deliver(d, sold, protocol.AcceptedForReview, "ASSET_UNAVAILABLE")
	x.call(t, author, x.spends+"/"+soldItem+"/resolve", heldDecision(t, "REFUSE", "Synthetic"), 409, "SELF_APPROVAL")
	x.call(t, x.owner, x.spends+"/"+soldItem+"/resolve", heldDecision(t, "ACCEPT", "Pedágio da entrega ao comprador"), 200, "")
	if f := x.facts(t, sold); f != (heldFacts{Expenses: 1, Effects: 1, Held: 1}) {
		t.Fatalf("accepted toll facts: %+v", f)
	}
}

// A held identity stays reserved, and a reading whose meter was replaced can
// only be refused.
func TestHeldCostThatNoLongerFitsIsRefusableOnly(t *testing.T) {
	x := heldCostHTTP(t)
	driver := x.driver(t)
	signed := x.signed
	signed.syncFixtureState = driver
	_, row := x.assign(t, driver.person.employee, x.vehicle.AssetID, fleet.PrimaryAssignment, nil, nil)
	held := x.op(t, driver, row.from.Add(-time.Nanosecond), tank("", "184190000"))
	ack := signed.dispatch(t, held, 200)
	if ack.Code() != "PERMISSION_CHANGED" {
		t.Fatal(ack.Result(), ack.Code())
	}
	copied := x.op(t, driver, x.declaredNow(t), func(e, p map[string]any) {
		tank("", "184191000")(e, p)
		e["entity"] = map[string]any{"type": "fueling", "id": held.Snapshot().Entity.ID, "expected_revision": nil}
	})
	if a := signed.dispatch(t, copied, 200); a.Result() == protocol.Accepted {
		t.Fatal("a held identity was used by another operation")
	}
	heldCostReplaceMeter(t, x)
	item := ack.Snapshot().ReviewItemID
	if view := x.queue(t, x.fuels, "OPEN")[0].(map[string]any); view["blocked_reason"] != "READING_DOES_NOT_FIT" {
		t.Fatal("replaced meter", view["blocked_reason"])
	}
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "ACCEPT", ""), 409, "CONFLICT")
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "REFUSE", "Hodômetro trocado"), 200, "")
	if f := x.facts(t, held); f != (heldFacts{Held: 1}) {
		t.Fatalf("refused facts: %+v", f)
	}
}

// heldPost never calls t.Fatal, so it is safe inside a goroutine.
func heldPost(ctx context.Context, router chi.Router, who matrixPerson, path string, body any) int {
	raw, err := json.Marshal(body)
	if err != nil {
		return 0
	}
	r := httptest.NewRequestWithContext(ctx, "POST", deviceTestOrigin+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.AddCookie(who.cookie)
	r.Header.Set("X-CSRF", who.csrf)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w.Code
}

// heldCostReplaceMeter closes the vehicle's current odometer segment.
func heldCostReplaceMeter(t *testing.T, x heldCostState) {
	t.Helper()
	at := lifecycleDBNow(t, x.legalFixtureState).Add(-time.Millisecond)
	if _, _, err := change(t, x.syncFixtureState, x.meters, replaceInput(t, x.vehicle, 1, at, int64p(184_190_500), 0, nil)); err != nil {
		t.Fatal("meter replacement", err)
	}
}

// Work from before a suspension waits inside the grace; nobody decides while
// the organization is suspended.
func TestHeldCostsInsideTheSuspensionGraceAreDecidedAfterReactivation(t *testing.T) {
	x := heldCostHTTP(t)
	d := x.syncFixtureState
	ops := suspensionOnFixture(t, x.legalFixtureState)
	before := x.op(t, d, x.declaredNow(t), tank("", "184190000"))
	toll := x.directOp(t, d, x.declaredNow(t), nil)
	if _, err := ops.change(t, app.SuspendOrganization, ops.root(t).Revision, ""); err != nil {
		t.Fatal(err)
	}
	after := x.directOp(t, d, lifecycleDBNow(t, x.legalFixtureState), nil)
	acks, _, _ := lateHTTPBatch(t, x.signed, 200, before, toll, after)
	for i, want := range []string{syncapp.StateGraceCode, syncapp.StateGraceCode, syncapp.StateSuspendedCode} {
		if acks[i].Code() != want {
			t.Fatal("suspended receipt", i, acks[i].Result(), acks[i].Code())
		}
	}
	item := acks[0].Snapshot().ReviewItemID
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "ACCEPT", ""), 403, "ORG_SUSPENDED")
	if _, err := ops.change(t, app.ReactivateOrganization, ops.root(t).Revision, ""); err != nil {
		t.Fatal(err)
	}
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "ACCEPT", ""), 200, "")
	x.call(t, x.owner, x.spends+"/"+acks[1].Snapshot().ReviewItemID+"/resolve", heldDecision(t, "ACCEPT", ""), 200, "")
	if a, b := x.facts(t, before), x.facts(t, toll); a != (heldFacts{Fuelings: 1, Readings: 1, Expenses: 1, Entries: 1, Effects: 1, Held: 1}) || b != (heldFacts{Expenses: 1, Effects: 1, Held: 1}) {
		t.Fatalf("accepted grace facts: %+v %+v", a, b)
	}
}

// BR-MAINT-036: a fueling declared while the vehicle is in the workshop is
// kept for the company, for every hold of the order, and a fueling before or
// after the hold enters as usual.
func TestAFuelingOfAVehicleInTheWorkshopWaitsForTheCompany(t *testing.T) {
	x := heldCostHTTP(t)
	d, org := x.syncFixtureState, x.scope.OrgID().String()
	deliver := func(at time.Time, reading, result, code string) (protocol.Operation, string) {
		t.Helper()
		op := x.op(t, d, at, tank("", reading))
		ack := x.signed.dispatch(t, op, 200)
		if ack.Result() != result || ack.Code() != code {
			t.Fatal("fueling", reading, ack.Result(), ack.Code())
		}
		return op, ack.Snapshot().ReviewItemID
	}
	deliver(x.declaredNow(t), "184190000", protocol.Accepted, "")
	order, start := onboardingID(t), x.declaredNow(t)
	plantRow(t, x.f, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,hold_open,hold_started_at)
 VALUES($1,$2,$2,$3,'CORRECTIVE','Synthetic repair','IN_EXECUTION',$4,true,$5)`, org, order, x.vehicle.AssetID, d.source.MembershipID, start)
	inside := x.declaredNow(t)
	held, item := deliver(inside, "184191000", protocol.AcceptedForReview, "ASSET_UNAVAILABLE")
	if f := x.facts(t, held); f != (heldFacts{Held: 1}) {
		t.Fatalf("held fueling facts: %+v", f)
	}
	// The hold ended and another one begins later.
	end := x.declaredNow(t)
	plantRow(t, x.f, `INSERT INTO org_work_order_past_holds(org_id,work_order_id,position,asset_id,started_at,ended_at) VALUES($1,$2,1,$3,$4,$5)`, org, order, x.vehicle.AssetID, start, end)
	plantRow(t, x.f, `UPDATE org_work_orders SET hold_started_at=$3,revision=revision+1 WHERE org_id=$1 AND id=$2`, org, order, end.Add(time.Hour))
	deliver(inside, "184191000", protocol.AcceptedForReview, "ASSET_UNAVAILABLE")
	deliver(x.declaredNow(t), "184192000", protocol.Accepted, "")
	// The company accepts it: one fueling, one reading, one expense.
	x.call(t, x.owner, x.fuels+"/"+item+"/resolve", heldDecision(t, "ACCEPT", ""), 200, "")
	if f := x.facts(t, held); f.Fuelings != 1 || f.Expenses != 1 || f.Readings != 1 {
		t.Fatalf("accepted fueling facts: %+v", f)
	}
}
