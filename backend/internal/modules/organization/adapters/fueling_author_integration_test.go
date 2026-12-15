//go:build integration

package adapters_test

import (
	"bytes"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	period "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain/period"
)

func TestFuelingAuthorCommandsOverSignedTLS(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx, d := x.deviceFixtureState, x.syncFixtureState
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	server := httptest.NewTLSServer(router)
	t.Cleanup(server.Close)
	server.Client().Timeout = 12 * time.Second
	signed := meterIntakeHTTPFixture{syncFixtureState: d, server: server, path: base + "/sync/operations"}
	author := incidentLogin(t, d.person, router)
	call := func(who matrixPerson, path string, body any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, base+path, body, status, code, "", nil)
	}
	trips := tripFixtureOn(t, x.selfIntakeState)
	// FLEET-007 admits a start only on the active vehicle assigned to its driver.
	x.vehicle = trips.vehicle
	start := trips.startOp(t, d, trips.declaredNow(t), nil)
	if a := signed.dispatch(t, start, 200); a.Result() != protocol.Accepted {
		t.Fatal("trip source rejected", a.Result(), a.Code())
	}
	create := x.op(t, d, x.declaredNow(t), func(raw, p map[string]any) {
		raw["soft_references"] = []any{map[string]any{"type": "trip", "id": tripOf(start)}}
		p["reading"].(map[string]any)["value"] = "184330000"
	})
	id := create.Snapshot().Entity.ID
	path := "/fuelings/" + id + "/review/"
	mine := "/fuelings/" + id + "/mine/read"
	ack := signed.dispatch(t, create, 200)
	if ack.Result() != protocol.Accepted {
		t.Fatal("source rejected", ack.Result(), ack.Code())
	}
	action := func(kind string, seq int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "decision": kind, "revision": seq}
	}
	decide := func(body map[string]any, status int, code string) {
		t.Helper()
		call(owner, path+"decide", body, status, code)
	}
	read := func() map[string]any { t.Helper(); return call(owner, path+"read", map[string]any{}, 200, "") }
	decide(action("OPEN", 1), 200, "")
	ret := action("RETURN", 2)
	ret["reason"] = "Synthetic mismatch"
	decide(ret, 200, "")
	receipt := matrixStoredDocument(t, fx, router, author)
	change := func(kind, target string, revision int, body any) protocol.Operation {
		t.Helper()
		return syncHTTPOperation(t, fx, d.source.EnrollmentID, func(raw map[string]any) {
			raw["type"] = kind
			raw["entity"] = map[string]any{"type": "fueling", "id": target, "expected_revision": revision}
			raw["occurred_at"] = time.Now().UTC().Format(time.RFC3339Nano)
			raw["payload"] = body
		})
	}
	correction := func(rev int) protocol.Operation {
		return change("fueling.correct", id, rev, map[string]any{
			"quantity": "120000", "paid_total": "77800", "fill": "PARTIAL", "receipt_document_id": receipt,
		})
	}
	signed.dispatch(t, correction(1), 404)
	call(author, "/documents/"+receipt+"/links/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "target": map[string]any{"kind": "FUELING", "id": id}}, 201, "")
	month := read()["reporting_day"].(string)[:7]
	periods := periodStoreFor(t, fx.legalFixtureState)
	transition := func(kind period.Action, rev int64, reason string) int64 {
		t.Helper()
		a, _, err := periodWrite(t, fx.legalFixtureState, periods, periodOwner(fx.legalFixtureState), fx.member, periodCmd(t, kind, month, rev, reason))
		if err != nil {
			t.Fatal(err)
		}
		return a.Revision
	}
	locked := transition(period.ActionClose, 1, "")
	hold := correction(1)
	held := signed.dispatch(t, hold, 200)
	if held.Result() != protocol.AcceptedForReview || held.Code() != "PERIOD_LOCKED" || held.Snapshot().ReviewItemID == "" {
		t.Fatalf("missing period proof: %s %s", held.Result(), held.Code())
	}
	transition(period.ActionReopen, locked, "Synthetic reopening")
	if !bytes.Equal(held.CanonicalBytes(), signed.dispatch(t, hold, 200).CanonicalBytes()) || read()["state"] != "RETURNED" {
		t.Fatal("replaying a hold applied the change")
	}
	op := correction(1)
	var concurrent [2]protocol.Acknowledgement
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range concurrent {
		wg.Add(1)
		go func() { defer wg.Done(); <-gate; concurrent[i] = signed.dispatch(t, op, 200) }()
	}
	close(gate)
	wg.Wait()
	corrected := concurrent[0]
	if !bytes.Equal(corrected.CanonicalBytes(), concurrent[1].CanonicalBytes()) {
		t.Fatal("duplicate signed correction diverged")
	}
	if corrected.Result() != protocol.Accepted || corrected.Snapshot().EntityRevision == nil || *corrected.Snapshot().EntityRevision != 2 {
		t.Fatalf("missing new revision: %s %s", corrected.Result(), corrected.Code())
	}
	stale := signed.dispatch(t, correction(1), 200)
	if stale.Result() != protocol.AcceptedForReview || stale.Code() != "STALE_REVISION" {
		t.Fatal("stale change applied", stale.Result(), stale.Code())
	}
	view := read()
	history := view["history"].([]any)
	if view["linked_to_trip"] != true || view["revision"] != float64(2) || view["state"] != "SUBMITTED" || view["quantity"] != "120000" || view["paid_centavos"] != "77800" || view["receipt_document_id"] != receipt ||
		view["fill"] != "PARTIAL" || len(view["warnings"].([]any)) != 1 || len(history) != 4 || history[0].(map[string]any)["paid_centavos"] != "97350" || history[3].(map[string]any)["kind"] != "RESUBMIT" {
		t.Fatal("review lost updated or original values")
	}
	own := call(author, mine, map[string]any{"include_values": true}, 200, "")
	if vals := own["values"].(map[string]any); len(vals) != 5 || vals["quantity"] != "120000" || own["revision"] != float64(2) || own["reason"] != "" {
		t.Fatal("author view leaked private data or lost new values")
	}
	if len(call(author, mine, map[string]any{}, 200, "")) != 7 {
		t.Fatal("legacy status shape changed")
	}
	decide(action("OPEN", 1), 409, "CONFLICT")
	decide(action("OPEN", 4), 200, "")
	cancel := change("fueling.cancel", id, 2, map[string]any{"reason": ""})
	if a := signed.dispatch(t, cancel, 200); a.Result() != protocol.AcceptedForReview || a.Code() != "STALE_REVISION" {
		t.Fatal("intervening review allowed cancellation", a.Result(), a.Code())
	}
	decide(action("APPROVE", 5), 422, "VALIDATION_FAILED")
	line := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "period_start": month + "-01", "period_end": "2100-01-01", "dimension": "ASSET", "target_id": x.vehicle.AssetID, "limit_centavos": "77800"}
	call(owner, "/budgets/lines/create", line, 200, "")
	approve := action("APPROVE", 5)
	approve["warning_notes"] = map[string]string{"ARITHMETIC_MISMATCH": "Synthetic receipt verified"}
	decide(approve, 200, "")
	if budget := call(owner, "/budgets/lines/list", map[string]any{}, 200, "")["lines"].([]any)[0].(map[string]any); budget["consumed_centavos"] != "77800" || budget["available_centavos"] != "0" {
		t.Fatal("budget did not use corrected approved cost")
	}
	if !bytes.Equal(corrected.CanonicalBytes(), signed.dispatch(t, op, 200).CanonicalBytes()) || !bytes.Equal(ack.CanonicalBytes(), signed.dispatch(t, create, 200).CanonicalBytes()) {
		t.Fatal("review changed sealed receipts")
	}
	var exact bool
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_expenses WHERE org_id=$1 AND fueling_id=$2 AND paid_centavos=97350)=1
 AND (SELECT count(*) FROM org_fueling_review_entries WHERE org_id=$1 AND fueling_id=$2)=6
 AND (SELECT count(*) FROM org_fueling_change_holds WHERE org_id=$1 AND fueling_id=$2)=3`, org, id).Scan(&exact); err != nil || !exact {
		t.Fatal("duplicate cost, decision or hold", err)
	}
	second := x.op(t, d, x.declaredNow(t), func(_, p map[string]any) { p["reading"].(map[string]any)["value"] = "184340000" })
	if a := signed.dispatch(t, second, 200); a.Result() != protocol.Accepted {
		t.Fatal(a.Result(), a.Code())
	}
	secondID := second.Snapshot().Entity.ID
	stop := change("fueling.cancel", secondID, 1, map[string]any{"reason": "Synthetic duplicate"})
	stopped := signed.dispatch(t, stop, 200)
	if stopped.Result() != protocol.Accepted || !bytes.Equal(stopped.CanonicalBytes(), signed.dispatch(t, stop, 200).CanonicalBytes()) {
		t.Fatal("cancellation did not converge", stopped.Result(), stopped.Code())
	}
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM org_fueling_review_entries r JOIN org_fuelings f ON (f.org_id,f.id)=(r.org_id,r.fueling_id)
 JOIN org_meter_readings m ON (m.org_id,m.meter_id,m.id)=(f.org_id,f.meter_id,f.reading_id)
 WHERE (f.org_id,f.id) = ($1,$2) AND r.state='CANCELLED' AND r.reading_needs_check AND m.value=184340000)`, org, secondID).Scan(&exact); err != nil || !exact {
		t.Fatal("cancelled reading not retained for a check", err)
	}
}
