//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	cappg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/adapters"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	connpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/adapters"
	connect "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/jackc/pgx/v5"
)

type telematicsCredentialFixture func(context.Context, kernel.OrgScope, domain.CredentialRef) ([]byte, error)

func (f telematicsCredentialFixture) SecretFor(ctx context.Context, scope kernel.OrgScope, ref domain.CredentialRef) ([]byte, error) {
	return f(ctx, scope, ref)
}

func activeTelematics(t *testing.T) (trackingState, connpg.Access, string, string, string) {
	t.Helper()
	x := trackingFixture(t)
	ctx := t.Context()
	org, asset := x.scope.OrgID().String(), x.vehicle.AssetID
	role := pgx.Identifier{x.f.RuntimeRole}.Sanitize()
	if _, err := x.f.Admin.Exec(ctx, "GRANT SELECT ON org_connector_approvals,org_tracker_signal_windows TO "+role+
		"; GRANT SELECT,INSERT,UPDATE ON org_connections TO "+role+
		"; GRANT SELECT,INSERT,UPDATE ON org_vehicle_trackers TO "+role+
		"; GRANT SELECT,INSERT ON org_telematics_evidence TO "+role); err != nil {
		t.Fatal(err)
	}
	known, err := capability.NewCatalog([]string{"organizations", "integrations"})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := audit.NewCatalog(append(connpg.AuditDefinitions(), cappg.AuditDefinitions()...))
	if err != nil {
		t.Fatal(err)
	}
	pool := x.f.RuntimePool(t, 4)
	audits := auditpg.NewStore(pool, catalog)
	flags := cappg.NewStore(pool, known, audits)
	store := connpg.Store{Pool: pool, Audit: audits,
		Authority: adapters.ConnectorAuthority{Memberships: x.legalFixtureState.store.Memberships, Roles: x.legalFixtureState.store.Roles, Capabilities: flags}}
	if _, err := flags.Set(ctx, x.scope, capability.Actor{AccountID: x.actor.AccountID}, capability.Change{
		OperationID: onboardingID(t), Capability: "integrations", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	approval, reference := onboardingID(t), onboardingID(t)
	if _, err := x.f.Admin.Exec(ctx, `INSERT INTO org_connector_approvals
(org_id,id,revision,kind,provider_code,resource_id,credential_ref,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
VALUES($1,$2,1,'TELEMATICS','synthetic-provider',$3,$4,8192,3,'APPROVED','synthetic-reviewed-purpose',clock_timestamp())`,
		org, approval, asset, reference); err != nil {
		t.Fatal(err)
	}
	config := connect.Change{Action: connect.Configure, OperationID: onboardingID(t), ApprovalID: approval, ApprovalRevision: 1, Label: "Synthetic telemetry"}
	configured, err := store.Change(ctx, x.scope, x.actor, x.member, config)
	if err != nil {
		t.Fatal(err)
	}
	id := configured.Connection.ID
	if _, err := store.Change(ctx, x.scope, x.actor, x.member, connect.Change{
		Action: connect.Activate, OperationID: onboardingID(t), TargetID: id, ExpectedRevision: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return x, connpg.Access{Pool: pool, Flags: flags}, id, approval, reference
}

func TestTelematicsKeepsScopedQualityEvidenceOutsidePhoneTracks(t *testing.T) {
	x, access, id, approval, reference := activeTelematics(t)
	ctx := t.Context()
	org, asset := x.scope.OrgID().String(), x.vehicle.AssetID
	key := []byte("synthetic approval test key for telematics only")
	source := telematicsCredentialFixture(func(_ context.Context, scope kernel.OrgScope, ref domain.CredentialRef) ([]byte, error) {
		if scope != x.scope || ref.Reference() != reference {
			return nil, domain.ErrDenied
		}
		return key, nil
	})
	service := connpg.Telematics{Access: access, Credentials: source, Tracking: x.tracking, Trips: x.tripState.store}
	value := map[string]any{"schema_version": 1, "batch_id": onboardingID(t), "trip_id": x.trip, "asset_id": asset,
		"observations": []map[string]any{{"observed_at": x.at(0).Add(time.Microsecond), "quality": "APPROXIMATE"},
			{"observed_at": x.at(0).Add(2 * time.Microsecond), "quality": "PRECISE"}}}
	body := func() ([]byte, string) {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("abastevo.telematics.v" + strconv.Itoa(value["schema_version"].(int)) + "\n" + org + "\n" + id + "\n"))
		mac.Write(raw)
		return raw, hex.EncodeToString(mac.Sum(nil))
	}
	proof, signature := body()
	if _, err := service.Accept(ctx, x.scope, id, proof, signature); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("provider could substitute for the driver's recording start: %v", err)
	}
	x.inForce(t)
	x.startTracking(t, x.syncFixtureState, onboardingID(t), 0, "PRECISE", 2)
	if _, err := service.Accept(ctx, x.scope, id, proof, hex.EncodeToString(make([]byte, 32))); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("forged source evidence was admitted", err)
	}
	value["latitude"] = 1.0
	invalid, badSignature := body()
	if _, err := service.Accept(ctx, x.scope, id, invalid, badSignature); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("unapproved coordinate field was admitted", err)
	}
	delete(value, "latitude")
	foreign := x.f.Organizations[1].Scope(t)
	if _, err := service.Accept(ctx, foreign, id, proof, signature); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("foreign company could use the connector", err)
	}
	first, err := service.Accept(ctx, x.scope, id, proof, signature)
	if err != nil || first.Replayed || first.Provider != "synthetic-provider" || first.Precise != 1 || first.Approximate != 1 {
		t.Fatalf("verified provider quality was not recorded: %+v %v", first, err)
	}
	again, err := service.Accept(ctx, x.scope, id, proof, signature)
	if err != nil || !again.Replayed || !again.ReceivedAt.Equal(first.ReceivedAt) {
		t.Fatalf("duplicate segment did not converge: %+v %v", again, err)
	}
	value["observations"].([]map[string]any)[0]["quality"] = "INSUFFICIENT"
	changed, changedSignature := body()
	if _, err := service.Accept(ctx, x.scope, id, changed, changedSignature); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("same batch identity changed its accepted evidence", err)
	}
	var vendorRows, phoneRows int
	if err := x.f.Admin.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM org_telematics_evidence WHERE org_id=$1 AND observed_at IS NULL AND tracker_id IS NULL),
 (SELECT count(*) FROM org_tracking_segments WHERE org_id=$1)`, org).Scan(&vendorRows, &phoneRows); err != nil ||
		vendorRows != 1 || phoneRows != 0 {
		t.Fatalf("provider evidence altered device tracks: vendor=%d phone=%d err=%v", vendorRows, phoneRows, err)
	}
	// Version 1 approvals and keys never admit vehicle positions.
	value["schema_version"] = 2
	value["batch_id"] = onboardingID(t)
	fix := map[string]any{"observed_at": x.at(0).Add(20 * time.Microsecond), "quality": "PRECISE", "lat_e7": -230000000, "lon_e7": -460000000, "accuracy_m": 8}
	value["observations"] = []map[string]any{fix}
	raw, sig := body()
	if _, err := service.Accept(ctx, x.scope, id, raw, sig); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("missing separate position authority", err)
	}
	service.VehicleGPS = func(_ context.Context, scope kernel.OrgScope, review domain.Approval) ([]byte, error) {
		if scope != x.scope || review.ID != approval || review.Resource != asset || review.Revision != 1 {
			return nil, domain.ErrDenied
		}
		return key, nil
	}
	if _, err := service.Accept(ctx, x.scope, id, raw, signature); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("quality signature admitted positions", err)
	}
	fix["accuracy_m"] = 51
	invalidFix, invalidSig := body()
	if _, err := service.Accept(ctx, x.scope, id, invalidFix, invalidSig); !errors.Is(err, domain.ErrInvalid) {
		t.Fatal("inaccurate vehicle fix accepted", err)
	}
	if _, err := service.Accept(ctx, foreign, id, raw, sig); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("cross-tenant position", err)
	}
	router := trackRouter(t, x)
	owner := trackLogin(t, x.person, router)
	base := "/v1/orgs/" + org + "/tracking/geofences/"
	matrixCall(t, x.deviceFixtureState, router, owner, base+"create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "name": "Test depot", "kind": "CIRCLE",
		"center_lat_e7": -230000000, "center_lon_e7": -460000000, "radius_m": 500,
		"on_enter": true, "on_exit": true, "dwell_seconds": 120, "enabled": true,
	}, 200, "", "", nil)
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, err := service.Accept(ctx, x.scope, id, raw, sig); results <- err }()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal("GPS delivery", err)
		}
	}
	var updates, segments int
	if err := x.f.Admin.QueryRow(ctx, `SELECT count(*),(SELECT count(*) FROM org_tracking_segments WHERE org_id=$1)
 FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2 AND source='VEHICLE_GPS' AND operation_id=$3 AND accuracy_m=8`, org, x.trip, value["batch_id"]).Scan(&updates, &segments); err != nil || updates != 1 || segments != 0 {
		t.Fatal("vehicle projection or phone track isolation", err)
	}
	position := matrixCall(t, x.deviceFixtureState, router, owner, "/v1/orgs/"+org+"/trips/"+x.trip+"/location/live/read", map[string]any{}, 200, "", "", nil)
	if position["source"] != "VEHICLE_GPS" || position["lat_e7"] == nil {
		t.Fatal("vehicle source absent in audited live projection")
	}
	// A delayed fix cannot move the fence state backwards or create a false exit.
	send := func(at time.Time) error {
		value["batch_id"] = onboardingID(t)
		fix["observed_at"], fix["accuracy_m"], fix["lat_e7"] = at, 8, -230200000
		wire, proof := body()
		_, err := service.Accept(ctx, x.scope, id, wire, proof)
		return err
	}
	if err := send(x.at(0).Add(10 * time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	var inside bool
	if err := x.f.Admin.QueryRow(ctx, "SELECT inside FROM org_tracking_geofence_states WHERE org_id=$1 AND trip_id=$2", org, x.trip).Scan(&inside); err != nil || !inside {
		t.Fatal("late hardware fix moved the geofence backwards", err)
	}
	if err := send(x.at(0).Add(30 * time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	listed := matrixCall(t, x.deviceFixtureState, router, owner, base+"list", map[string]any{}, 200, "", "", nil)
	if events := listed["events"].([]any); len(events) == 0 || events[0].(map[string]any)["event_kind"] != "EXIT" {
		t.Fatal("newer hardware fix failed to report an exit")
	}
	x.lifecycle(t, x.syncFixtureState, tripapp.PauseOperationType, 1, 30)
	if err := send(x.at(0).Add(31 * time.Second)); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("vehicle tracking continued while paused", err)
	}
}

func TestTelematicsVehicleGPSLocalIngestion(t *testing.T) {
	x, _, connection, approval, ref := activeTelematics(t)
	ctx := t.Context()
	org := x.scope.OrgID().String()
	x.inForce(t)
	session := onboardingID(t)
	x.startTracking(t, x.syncFixtureState, session, 0, "PRECISE", 2)
	role, password := x.f.ProvisionScriptRole(t)
	db := x.f.Runtime.Config().ConnConfig
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{
		"purpose": "vehicle-gps-v2", "organization_id": org, "asset_id": x.vehicle.AssetID, "connection_id": connection,
		"approval_id": approval, "approval_revision": 1, "provider_code": "synthetic-provider", "credential_ref": ref,
		"key_hex": hex.EncodeToString(key), "database": map[string]any{"user": role, "password": password, "name": db.Database, "port": db.Port},
	}
	path := filepath.Join(t.TempDir(), "binding.json")
	write := func() {
		t.Helper()
		b, err := json.Marshal(cfg)
		if err != nil || os.WriteFile(path, b, 0600) != nil {
			t.Fatal("failed to prepare private configuration")
		}
	}
	router := trackRouter(t, x)
	owner := trackLogin(t, x.person, router)
	base := "/v1/orgs/" + org + "/integrations/trackers/"
	created := matrixCall(t, x.deviceFixtureState, router, owner, base+"save", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "asset_id": x.vehicle.AssetID,
		"label": "Synthetic receiver", "provider": "synthetic-provider", "device_code": "V2-001", "expected_seconds": 3,
	}, 200, "", "", nil)["tracker"].(map[string]any)
	if created["connection"].(map[string]any)["id"] != connection || created["last_received_at"] != nil {
		t.Fatal("existing approved connection was not reused")
	}
	batch := onboardingID(t)
	device := "V2-001"
	bearing := 127
	signed := func(lat int) []byte {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"schema_version": 2, "batch_id": batch, "trip_id": x.trip, "asset_id": x.vehicle.AssetID, "device_code": device,
			"observations": []map[string]any{{"observed_at": x.at(0).Add(40 * time.Microsecond), "quality": "PRECISE", "lat_e7": lat, "lon_e7": 200, "accuracy_m": 6, "speed_cm_s": 1320, "bearing_deg": bearing}}})
		if err != nil {
			t.Fatal("failed to prepare synthetic message")
		}
		raw = append(raw, '\n')
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("abastevo.telematics.v2\n" + org + "\n" + connection + "\n"))
		mac.Write(raw)
		return append([]byte(hex.EncodeToString(mac.Sum(nil))+"\n"), raw...)
	}
	wire := signed(100)
	submit := func(body []byte) (bool, error) {
		return enterprisesuite.IngestVehicleGPS(ctx, path, bytes.NewReader(body))
	}
	for field, bad := range map[string]any{"organization_id": x.f.Organizations[1].ID, "asset_id": onboardingID(t), "connection_id": onboardingID(t),
		"approval_id": onboardingID(t), "approval_revision": 2, "credential_ref": onboardingID(t), "provider_code": "different-provider"} {
		saved := cfg[field]
		cfg[field] = bad
		write()
		if _, err := submit(wire); err == nil {
			t.Fatal("mismatched binding accepted", field)
		}
		cfg[field] = saved
	}
	write()
	device = "V2-002"
	if _, err := submit(signed(100)); err == nil {
		t.Fatal("signed fix from a different device accepted")
	}
	device = "V2-001"
	bearing = 360
	if _, err := submit(signed(100)); err == nil {
		t.Fatal("invalid movement accepted")
	}
	bearing = 127
	if _, err := submit(wire[:len(wire)-1]); err == nil {
		t.Fatal("unsigned payload change accepted")
	}
	type result struct {
		replay bool
		err    error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { replay, err := submit(wire); results <- result{replay, err} }()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.replay == b.replay {
		t.Fatal("concurrent ingestion did not converge", a.err, b.err)
	}
	if _, err := submit(signed(101)); err == nil {
		t.Fatal("changed retry accepted")
	}
	var live, receipts, tracks int
	if err := x.f.Admin.QueryRow(ctx, `SELECT count(*),
 (SELECT count(*) FROM org_telematics_evidence WHERE org_id=$1 AND cardinality(observed_at)=1 AND tracker_id IS NOT NULL),
 (SELECT count(*) FROM org_tracking_segments WHERE org_id=$1)
 FROM org_tracking_live_positions WHERE org_id=$1 AND trip_id=$2 AND source='VEHICLE_GPS' AND operation_id=$3`, org, x.trip, batch).Scan(&live, &receipts, &tracks); err != nil || live != 1 || receipts != 1 || tracks != 0 {
		t.Fatal("unexpected projection, duplicate receipt or modified phone history")
	}
	// Exercise the same revision cursor that drives the visible web map.
	// The next signed phone sample must replace the hardware fix exactly once.
	registry := matrixCall(t, x.deviceFixtureState, router, owner, base+"list", map[string]any{}, 200, "", "", nil)
	if registry["trackers"].([]any)[0].(map[string]any)["last_received_at"] == nil {
		t.Fatal("GPS health did not update after receipt")
	}
	list := func(since float64) map[string]any {
		t.Helper()
		return matrixCall(t, x.deviceFixtureState, router, owner, "/v1/orgs/"+org+"/tracking/live/list",
			map[string]any{"since_revision": since, "limit": 100}, 200, "", "", nil)
	}
	assertSource := func(page map[string]any, source string) float64 {
		t.Helper()
		items := page["items"].([]any)
		if len(items) != 1 {
			t.Fatal("unexpected live page size", len(items))
		}
		item := items[0].(map[string]any)
		if item["source"] != source || item["trip_id"] != x.trip || item["revision"] != page["max_revision"] {
			t.Fatal("unexpected live source or revision")
		}
		if source == "VEHICLE_GPS" && (item["speed_cm_s"] != 1320.0 || item["bearing_deg"] != 127.0) {
			t.Fatal("movement missing from hardware position")
		}
		return page["max_revision"].(float64)
	}
	revision := assertSource(list(0), "VEHICLE_GPS")
	op := x.batchOp(t, x.syncFixtureState, session, 1, []int{1, 11}, nil)
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != "ACCEPTED" {
		t.Fatal("signed phone batch failed", err)
	}
	latest := assertSource(list(revision), "PHONE")
	if latest <= revision || len(list(latest)["items"].([]any)) != 0 {
		t.Fatal("the live cursor failed to advance or repeated an unchanged position")
	}
	conn := "/v1/orgs/" + org + "/integrations/connections/" + connection + "/"
	update := func(action string, revision int) {
		t.Helper()
		matrixCall(t, x.deviceFixtureState, router, owner, conn+action, map[string]any{
			"schema_version": 1, "operation_id": onboardingID(t), "revision": revision,
		}, 200, "", "", nil)
	}
	replace := map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "tracker_id": created["id"], "revision": 1, "asset_id": x.vehicle.AssetID,
		"label": "New receiver", "provider": "synthetic-provider", "device_code": "V2-002", "expected_seconds": 3, "replace_connection_revision": 2,
	}
	matrixCall(t, x.deviceFixtureState, router, owner, base+"save", replace, 409, "CONFLICT", "", nil)
	update("disable", 2)
	if _, err := submit(wire); err == nil {
		t.Fatal("disabled connection accepted a retry")
	}
	matrixCall(t, x.deviceFixtureState, router, owner, base+"save", replace, 409, "CONFLICT", "", nil)
	replace["replace_connection_revision"] = 3
	replaced := matrixCall(t, x.deviceFixtureState, router, owner, base+"save", replace, 200, "", "", nil)["tracker"].(map[string]any)
	if replaced["id"] != replace["operation_id"] || replaced["last_received_at"] != nil || replaced["revision"] != 1.0 ||
		replaced["connection"].(map[string]any)["state"] != "DISABLED" {
		t.Fatal("replacement reused old history or authorization")
	}
	var historical int
	if err := x.f.Admin.QueryRow(ctx, `SELECT count(*) FROM org_vehicle_trackers t JOIN org_telematics_evidence e
 ON (e.org_id,e.tracker_id)=(t.org_id,t.id) WHERE t.org_id=$1 AND t.replaced_by=$2 AND t.device_code=$3`, org, replaced["id"], device).Scan(&historical); err != nil || historical != 1 {
		t.Fatal("lost historic equipment or receipt", err)
	}
	update("activate", 3)
	if _, err := submit(wire); err == nil {
		t.Fatal("retired device accepted after reactivation")
	}
	replay := matrixCall(t, x.deviceFixtureState, router, owner, base+"save", replace, 200, "", "", nil)
	if replay["replayed"] != true || replay["tracker"].(map[string]any)["connection"].(map[string]any)["state"] != "ACTIVE" {
		t.Fatal("replacement replay lost current state")
	}
	device, batch = "V2-002", onboardingID(t)
	wire = signed(100)
	if duplicate, err := submit(wire); err != nil || duplicate {
		t.Fatal("new device was not admitted", err)
	}
	current := matrixCall(t, x.deviceFixtureState, router, owner, base+"list", map[string]any{}, 200, "", "", nil)["trackers"].([]any)
	if len(current) != 1 || current[0].(map[string]any)["id"] != replaced["id"] || current[0].(map[string]any)["last_received_at"] == nil {
		t.Fatal("wrong tracker shown after replacement")
	}
	x.lifecycle(t, x.syncFixtureState, tripapp.PauseOperationType, 1, 30)
	if _, err := submit(wire); err == nil {
		t.Fatal("paused trip admitted a replay")
	}
}
