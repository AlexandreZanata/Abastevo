//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestTrackerRegistryScopesActivatesAndRebindsApprovedVehicles(t *testing.T) {
	x, access, existing, _, _ := activeTelematics(t)
	ctx, org, asset := t.Context(), x.scope.OrgID().String(), x.vehicle.AssetID
	router := trackRouter(t, x)
	actor := trackLogin(t, x.person, router)
	base := "/v1/orgs/" + org + "/integrations/"
	call := func(suffix string, body map[string]any, status int, code string) map[string]any {
		t.Helper()
		return matrixCall(t, x.deviceFixtureState, router, actor, base+suffix, body, status, code, "", nil)
	}
	const save = "trackers/save"
	const list = "trackers/list"
	fresh := func() map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "provider": "tracker-operator", "device_code": "T-001", "label": "Operação", "expected_seconds": 3, "asset_id": asset}
	}
	operations := func() int {
		t.Helper()
		var count int
		if err := database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT (org_asset_current_usage($1,$2)->>'operations')::bigint`, org, asset).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		return count
	}
	before := operations()
	pending := fresh()
	first := call(save, pending, 200, "")["tracker"].(map[string]any)
	if first["id"] != pending["operation_id"] || first["revision"] != 1.0 || first["asset_id"] != asset || first["asset_label"] == "" || first["connection"] != nil || first["last_received_at"] != nil || len(first) != 11 {
		t.Fatalf("unexpected tracker metadata: %+v", first)
	}
	if call(save, pending, 200, "")["replayed"] != true {
		t.Fatal("registration retry created a duplicate")
	}
	if operations() != before+1 {
		t.Fatal("a retained tracker must protect exactly one vehicle registration on replay")
	}
	tampered := maps.Clone(pending)
	tampered["expected_seconds"] = 5
	call(save, tampered, 409, "OPERATION_ID_REUSED")
	call(save, fresh(), 409, "CONFLICT")
	bad := fresh()
	bad["expected_seconds"] = 1
	call(save, bad, 422, "VALIDATION_FAILED")
	bad = fresh()
	bad["asset_id"] = onboardingID(t)
	call(save, bad, 404, "NOT_FOUND")
	bad = fresh()
	bad["key_hex"] = "not-allowed"
	call(save, bad, 400, "MALFORMED")
	bad = fresh()
	bad["tracker_id"] = first["id"]
	call(save, bad, 400, "MALFORMED")
	call(list, map[string]any{"cursor": "untrusted"}, 400, "MALFORMED")
	if len(call(list, map[string]any{"asset_id": onboardingID(t)}, 200, "")["trackers"].([]any)) != 0 {
		t.Fatal("asset filter ignored")
	}
	matrixCall(t, x.deviceFixtureState, router, actor, "/v1/orgs/"+x.f.Organizations[1].ID+"/integrations/"+list, map[string]any{}, 404, "NOT_FOUND", "", nil)
	// Neither a stale edit nor a second vehicle can silently steal a device.
	other := (missionState{tripState: x.tripState}).otherVehicle(t, "")
	second := fresh()
	second["asset_id"] = other.AssetID
	call(save, second, 409, "CONFLICT")
	second["device_code"] = "T-002"
	call(save, second, 200, "")
	page := call(list, map[string]any{"limit": 1}, 200, "")
	cursor := page["next_cursor"].(string)
	if len(page["trackers"].([]any)) != 1 || cursor == "" {
		t.Fatal("missing continuation for second tracker")
	}
	call(list, map[string]any{"asset_id": asset, "cursor": cursor}, 400, "MALFORMED")
	next := call(list, map[string]any{"limit": 1, "cursor": cursor}, 200, "")
	if len(next["trackers"].([]any)) != 1 || next["next_cursor"] != "" || page["trackers"].([]any)[0].(map[string]any)["id"] == next["trackers"].([]any)[0].(map[string]any)["id"] {
		t.Fatal("duplicate or missing continuation")
	}
	otherEdit := maps.Clone(second)
	otherEdit["tracker_id"], otherEdit["revision"], otherEdit["operation_id"] = second["operation_id"], 1, onboardingID(t)
	otherEdit["device_code"] = pending["device_code"]
	call(save, otherEdit, 409, "CONFLICT")
	otherEdit["device_code"] = "T-003"
	call(save, otherEdit, 200, "")
	assets := lifecycleStore(t, x.legalFixtureState)
	deactivate := lifecycleInputFor(t, x.legalFixtureState, fleet.Deactivate, other.AssetID, other.AssetRevision+1)
	if _, _, err := lifecycleWrite(t, x.legalFixtureState, assets, lifecycleCommand(t, deactivate)); err != nil {
		t.Fatal(err)
	}
	otherEdit["revision"], otherEdit["operation_id"] = 2, onboardingID(t)
	call(save, otherEdit, 404, "NOT_FOUND")
	manager := matrixNewPerson(t, x.deviceFixtureState, router)
	matrixAssign(t, x.deviceFixtureState, manager, "FLEET_MANAGER", "ORG", "ACTIVE")
	for path, body := range map[string]map[string]any{list: {}, save: fresh()} {
		matrixCall(t, x.deviceFixtureState, router, manager, base+path, body, 403, "FORBIDDEN", "integ.connection.manage", nil)
	}

	approval, credential := onboardingID(t), onboardingID(t)
	review := func(rev int, decision string) {
		t.Helper()
		if _, err := x.f.Admin.Exec(ctx, `INSERT INTO org_connector_approvals
(org_id,id,revision,kind,provider_code,resource_id,credential_ref,maximum_bytes,maximum_items,decision,decision_ref,ready_at,expires_at)
VALUES($1,$2,$3,'TELEMATICS','tracker-operator',$4,$5,8192,4,$6,'synthetic-contract',CASE WHEN $6='APPROVED' THEN clock_timestamp() END,
CASE WHEN $6='APPROVED' THEN clock_timestamp()+interval '1 day' END)`, org, approval, rev, asset, credential, decision); err != nil {
			t.Fatal(err)
		}
	}
	review(1, "APPROVED")
	edit := func(revision int) map[string]any {
		b := fresh()
		b["tracker_id"], b["revision"] = first["id"], revision
		return b
	}
	// Two ready reviews must not select a provider key by accident.
	approved := approval
	approval = onboardingID(t)
	review(1, "APPROVED")
	call(save, edit(1), 409, "CONFLICT")
	review(2, "WITHDRAWN")
	approval = approved
	// Concurrent submissions of the same operation never create two connections.
	body := edit(1)
	candidate := call(list, map[string]any{"asset_id": asset}, 200, "")["trackers"].([]any)[0].(map[string]any)
	token, ok := candidate["binding_token"].(string)
	if !ok || len(token) != 64 {
		t.Fatal("ready approval requires confirmation")
	}
	stale := edit(1)
	stale["binding_token"] = strings.Repeat("f", 64)
	call(save, stale, 409, "CONFLICT")
	body["binding_token"] = token
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	replies := make(chan *httptest.ResponseRecorder, 2)
	// Hold the same authority as an admitted delivery while a manager attempts
	// to bind another provider. Registration must wait for the delivery to end.
	if err := access.WithActive(ctx, x.scope, domain.Telematics, existing, asset, func(ctx context.Context, delivery pgx.Tx, _ domain.Approval) error {
		for range 2 {
			go func() {
				req := httptest.NewRequest(http.MethodPost, deviceTestOrigin+base+save, bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Origin", deviceTestOrigin)
				req.Header.Set("X-CSRF", actor.csrf)
				req.AddCookie(actor.cookie)
				response := httptest.NewRecorder()
				router.ServeHTTP(response, req)
				replies <- response
			}()
		}

		// The HTTP pool has one connection. The second submission queues for
		// that connection while the first waits for this delivery transaction.
		// Script-provisioned pools do not log in as the fixture's grant target.
		login := x.f.Runtime.Config().ConnConfig.User
		holder := int(delivery.Conn().PgConn().PID())
		wait, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case early := <-replies:
				t.Fatal("tracker edit returned before the active delivery ended", early.Code)
			case <-wait.Done():
				t.Fatal("no tracker edit waited on the delivery transaction")
			case <-tick.C:
				var blocked bool
				if err := x.f.Admin.QueryRow(wait, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
 WHERE datname=current_database() AND usename=$1 AND wait_event_type='Lock'
 AND $2=ANY(pg_blocking_pids(pid)))`, login, holder).Scan(&blocked); err != nil {
					return err
				}
				if blocked {
					return nil
				}
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	var replays int
	for range 2 {
		r := <-replies
		var result map[string]any
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil {
			t.Fatal("concurrent edit failed", r.Code)
		}
		if result["replayed"] == true {
			replays++
		}
	}
	if replays != 1 {
		t.Fatal("exactly one edit must be replayed")
	}
	call(save, edit(1), 409, "CONFLICT")
	get := func() map[string]any {
		t.Helper()
		read := call(list, map[string]any{"limit": 1, "asset_id": asset}, 200, "")
		data, err := json.Marshal(read)
		if err != nil || strings.Contains(string(data), approval) || strings.Contains(string(data), credential) || strings.Contains(string(data), x.trip) || len(read["trackers"].([]any)) != 1 || read["next_cursor"] != "" {
			t.Fatal("unexpected tracker read")
		}
		return read["trackers"].([]any)[0].(map[string]any)
	}
	item := get()
	conn := item["connection"].(map[string]any)
	if conn["state"] != "CONFIGURED" || conn["provider"] != "tracker-operator" || item["revision"] != 2.0 {
		t.Fatal("ready approval missing from tracker")
	}
	cmd := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}
	call("connections/"+conn["id"].(string)+"/activate", cmd, 200, "")
	if get()["connection"].(map[string]any)["state"] != "ACTIVE" {
		t.Fatal("activation not reflected")
	}
	var capped bool
	if err := x.f.Admin.QueryRow(ctx, `SELECT w.expires_at=a.expires_at
 FROM org_tracker_signal_windows w JOIN org_connector_approvals a ON w.org_id=a.org_id AND a.id=$3 AND a.revision=1
 WHERE w.org_id=$1 AND w.tracker_id=$2 AND w.active ORDER BY w.seq DESC LIMIT 1`, org, first["id"], approval).Scan(&capped); err != nil || !capped {
		t.Fatal("signal coverage did not retain service deadline", err)
	}
	changed := edit(2)
	changed["device_code"] = "OTHER"
	call(save, changed, 409, "CONFLICT")
	review(2, "WITHDRAWN")
	if get()["connection"].(map[string]any)["approval_current"] != false {
		t.Fatal("withdrawn approval still current")
	}
	// A new but expired review must neither authorize a binding nor
	// reactivate the preceding revision, even before an explicit withdrawal.
	if _, err := x.f.Admin.Exec(ctx, `INSERT INTO org_connector_approvals
(org_id,id,revision,kind,provider_code,resource_id,credential_ref,maximum_bytes,maximum_items,decision,decision_ref,ready_at,expires_at)
VALUES($1,$2,3,'TELEMATICS','tracker-operator',$3,$4,8192,4,'APPROVED','limited-contract',clock_timestamp()-interval '2 hours',clock_timestamp()-interval '1 hour')`, org, approval, asset, credential); err != nil {
		t.Fatal(err)
	}
	if _, found := get()["binding_token"]; found {
		t.Fatal("expired candidate advertised")
	}
	_, bindErr := x.f.Admin.Exec(ctx, `INSERT INTO org_connections(org_id,id,approval_id,approval_revision,label,state,revision,changed_at)
VALUES($1,$2,$3,3,'Expired test','CONFIGURED',1,clock_timestamp())`, org, onboardingID(t), approval)
	var constraint *pgconn.PgError
	if !errors.As(bindErr, &constraint) || constraint.Code != "23514" || constraint.Message != "expired telematics review" {
		t.Fatal("expired review binding not blocked", bindErr)
	}
	late := edit(2)
	late["binding_token"] = token
	call(save, late, 409, "CONFLICT")
	review(4, "APPROVED")
	expired := edit(2)
	expired["binding_token"] = token
	call(save, expired, 409, "CONFLICT")
	updated := edit(2)
	updated["binding_token"] = get()["binding_token"]
	updated["label"], updated["expected_seconds"] = "Troca de turno", 60
	newRow := call(save, updated, 200, "")["tracker"].(map[string]any)
	newConn := newRow["connection"].(map[string]any)
	if newConn["state"] != "CONFIGURED" || newConn["id"] == conn["id"] || newRow["expected_seconds"] != 60.0 || newRow["label"] != "Troca de turno" {
		t.Fatal("new approval lost metadata or granted automatic activation")
	}
	// Retiring a device and claiming a duplicate code must roll back together.
	cmd["operation_id"] = onboardingID(t)
	call("connections/"+newConn["id"].(string)+"/disable", cmd, 200, "")
	replace := edit(3)
	replace["replace_connection_revision"], replace["device_code"] = 2, "T-003"
	call(save, replace, 409, "CONFLICT")
	if row := get(); row["revision"] != 3.0 || row["device_code"] != pending["device_code"] || row["connection"].(map[string]any)["state"] != "DISABLED" {
		t.Fatal("failed substitution retired an existing device")
	}
}
