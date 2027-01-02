//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type detectionState struct {
	expenseState
	router      chi.Router
	owner       matrixPerson
	base        string
	job         jobs.Handler
	recordClock time.Time
	lastReading int64
}

func detectionFixture(t *testing.T) *detectionState {
	t.Helper()
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := &detectionState{expenseState: expenseFixture(t), router: chi.NewRouter()}
	fx := x.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	opts := enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{47}, 32), Pool: fx.f.Runtime, Accounts: &accounts}
	if err := enterprisesuite.Register(x.router, opts); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.FindingHandlers(opts)
	if err != nil || len(handlers) != 1 || handlers[0].Kind() != intelpg.FindingDetectionKind {
		t.Fatal("detection handler", err)
	}
	x.job = handlers[0]
	x.owner = matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, x.owner, "OWNER", "ORG", "ACTIVE")
	x.base = "/v1/orgs/" + x.scope.OrgID().String()
	// The synthetic meter starts near the readings these scenarios use and was
	// installed long before them, so the company speed detector does not count
	// an installation jump or a reading outside the meter service interval.
	org := x.scope.OrgID().String()
	plantRow(t, x.f, `UPDATE org_meters SET installed_at=clock_timestamp()-interval '30 days' WHERE org_id=$1 AND id=$2`, org, x.vehicle.MeterID)
	plantRow(t, x.f, `UPDATE org_meter_segments SET opened_at=clock_timestamp()-interval '30 days' WHERE org_id=$1 AND meter_id=$2`, org, x.vehicle.MeterID)
	plantRow(t, x.f, `UPDATE org_meter_readings SET value=184000000, occurred_at=clock_timestamp()-interval '30 days' WHERE org_id=$1 AND meter_id=$2 AND value=0`, org, x.vehicle.MeterID)
	return x
}

func (x *detectionState) post(t *testing.T, path string, body map[string]any, status int, code string) map[string]any {
	t.Helper()
	return matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+path, body, status, code, "", nil)
}

func (x *detectionState) detect(t *testing.T) {
	t.Helper()
	if err := x.job.Handle(t.Context(), jobs.Job{Kind: intelpg.FindingDetectionKind, Payload: json.RawMessage(`{"version":1}`)}); err != nil {
		t.Fatal("detection", err)
	}
}

// record sends one fueling of the vehicle, which waits for its approval.
func (x *detectionState) record(t *testing.T, quantity, reading string) string {
	t.Helper()
	value, err := strconv.ParseInt(reading, 10, 64)
	if err != nil {
		t.Fatal("synthetic reading", err)
	}
	op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		p["quantity"], p["paid_total"] = quantity, quantity // R$ 10 per litre
		p["unit_price"] = "10000"
		p["reading"].(map[string]any)["value"] = reading
	})
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	// Store realistic instants after acceptance: a synthetic odometer jump at
	// intake time would otherwise trip the company speed detector. Readings
	// are spaced for at most 60 km/h and start four days before this test.
	if x.recordClock.IsZero() {
		x.recordClock, x.lastReading = x.declaredNow(t).Add(-4*24*time.Hour), 184000000
	}
	gap := int64(1)
	if value > x.lastReading {
		gap = max(1, (value-x.lastReading)*3/50)
	}
	x.recordClock = x.recordClock.Add(time.Duration(gap) * time.Second)
	x.lastReading = value
	id := op.Snapshot().Entity.ID
	org := x.scope.OrgID().String()
	plantRow(t, x.f, `UPDATE org_meter_readings SET occurred_at=$3,occurred_submicro=0 WHERE org_id=$1 AND id=(SELECT reading_id FROM org_fuelings WHERE org_id=$1 AND id=$2)`, org, id, x.recordClock)
	return id
}
func (x *detectionState) decide(t *testing.T, id, kind, reason string, revision int, notes map[string]any) {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "decision": kind, "reason": reason}
	if kind == "REJECT" {
		body["fuel_entered_tank"] = false
	}
	if len(notes) > 0 {
		body["warning_notes"] = notes
	}
	x.post(t, "/fuelings/"+id+"/review/decide", body, 200, "")
}

func (x *detectionState) buy(t *testing.T, quantity, reading string) string {
	t.Helper()
	id, notes := x.record(t, quantity, reading), map[string]any{}
	for _, code := range x.codes(t, id) {
		notes[code] = "Synthetic checked warning"
	}
	x.decide(t, id, "OPEN", "", 1, nil)
	x.decide(t, id, "APPROVE", "", 2, notes)
	return id
}

func (x *detectionState) codes(t *testing.T, id string) []string {
	t.Helper()
	var codes []string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(array_agg(code ORDER BY code),'{}') FROM org_fueling_warnings WHERE org_id=$1 AND fueling_id=$2`, x.scope.OrgID().String(), id).Scan(&codes); err != nil {
		t.Fatal(err)
	}
	return codes
}

// findings renders "type subject state" of every stored finding, oldest first.
func (x *detectionState) findings(t *testing.T) string {
	t.Helper()
	return x.text(t, `SELECT COALESCE(string_agg(finding_type||' '||subject_key||' '||state,E'\n' ORDER BY finding_type,subject_key,created_at),'') FROM org_findings WHERE org_id=$1`)
}

func (x *detectionState) text(t *testing.T, query string) string {
	t.Helper()
	var out string
	if err := x.f.Admin.QueryRow(t.Context(), query, x.scope.OrgID().String()).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// UC-FIND-01, B-BR-EMP-661..663 on real PostGIS: the hourly job asks each
// question once, keeps the answer, and withdraws a question that its records
// no longer support.
func TestFindingDetectionAsksOnceAndFollowsTheRecords(t *testing.T) {
	x := detectionFixture(t)
	first, second := x.record(t, "150000", "184190000"), x.record(t, "150000", "184190000")
	repeated := "FT-001 fueling:" + first + ":" + second
	x.detect(t)
	if got := x.findings(t); got != repeated+" OPEN" {
		t.Fatalf("repeated fueling:\n%s", got)
	}
	// Two runs at once and an unchanged record add no question and no notice.
	var wait sync.WaitGroup
	for range 3 {
		wait.Go(func() { x.detect(t) })
	}
	wait.Wait()
	if got := x.findings(t); got != repeated+" OPEN" {
		t.Fatalf("asked again:\n%s", got)
	}
	notices := `SELECT count(*)||' '||COALESCE(max(r.params->>'count'),'')||' '||COALESCE(max(r.kind),'') FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id) WHERE n.org_id=$1`
	if got := x.text(t, notices); !strings.HasSuffix(got, " 1 find.finding.raised") || strings.HasPrefix(got, "0") {
		t.Fatalf("notices: %s", got)
	}
	inbox := x.post(t, "/memberships/"+x.owner.member+"/notifications/self/list", map[string]any{}, 200, "")
	if raw, _ := json.Marshal(inbox); !bytes.Contains(raw, []byte(`"find.finding.raised"`)) {
		t.Fatalf("the owner does not see the notice: %s", raw)
	}

	// The list shows it with its evidence, and the decision ends it.
	listed := x.post(t, "/intelligence/findings/list", map[string]any{}, 200, "")["findings"].([]any)
	item := listed[0].(map[string]any)
	if len(listed) != 1 || item["finding_type"] != "FT-001" || !strings.Contains(fmt.Sprint(item), first) {
		t.Fatalf("listed %v", listed)
	}
	id := item["id"].(string)
	x.post(t, "/intelligence/findings/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "FALSE_POSITIVE", "finding_id": id, "revision": 1, "reason": "Two trucks filled at once"}, 200, "")
	x.detect(t)
	if got := x.findings(t); !strings.HasPrefix(got, repeated+" ") || strings.Contains(got, "OPEN") || strings.Contains(got, "\n") {
		t.Fatalf("a decided question came back:\n%s", got)
	}

	// More fuel than the tanks hold, then a third fueling equal to the first
	// two. Ending the records withdraws the questions.
	over, third := x.record(t, "300000", "184690000"), x.record(t, "150000", "184190000")
	x.detect(t)
	again := "FT-001 fueling:" + second + ":" + third
	if got := x.findings(t); !strings.Contains(got, "FT-003 fueling:"+over+" OPEN") || !strings.Contains(got, again+" OPEN") {
		t.Fatalf("over capacity and third:\n%s", got)
	}
	x.decide(t, third, "OPEN", "", 1, nil)
	x.decide(t, third, "REJECT", "Synthetic wrong record", 2, nil)
	// Approval keeps the question; only voiding the approved record ends it.
	x.decide(t, over, "OPEN", "", 1, nil)
	x.decide(t, over, "APPROVE", "", 2, map[string]any{"OVER_CAPACITY": "Synthetic checked warning"})
	x.detect(t)
	if got := x.findings(t); !strings.Contains(got, "FT-003 fueling:"+over+" OPEN") {
		t.Fatalf("an approved record lost its question:\n%s", got)
	}
	x.post(t, "/fuelings/"+over+"/void", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "reason": "Synthetic wrong vehicle", "fuel_entered_tank": false}, 200, "")
	x.detect(t)
	if got := x.findings(t); !strings.Contains(got, "FT-003 fueling:"+over+" SUPERSEDED") || !strings.Contains(got, again+" SUPERSEDED") {
		t.Fatalf("an ended record kept its question:\n%s", got)
	}
}

// FT-002 and FT-004: a reading that goes back, and consumption away from the
// vehicle's own pattern.
func TestFindingDetectionReadsMetersAndConsumption(t *testing.T) {
	x := detectionFixture(t)
	x.buy(t, "20000", "184200000")
	for i := 1; i <= 4; i++ { // 5 km/L
		x.buy(t, fmt.Sprint(20000+i), fmt.Sprint(184200000+i*100000))
	}
	x.detect(t)
	if got := x.findings(t); got != "" {
		t.Fatalf("a steady vehicle raised:\n%s", got)
	}
	heavy := x.buy(t, "60000", "184700000")
	x.detect(t)
	if got := x.findings(t); got != "FT-004 interval:"+heavy+" OPEN" {
		t.Fatalf("outlier:\n%s", got)
	}
	policy := meter.DefaultPlausibility() // As the running server composes it.
	x.meters.Plausibility = &policy
	x.record(t, "10000", "184300000")
	x.detect(t)
	if got := x.findings(t); !strings.Contains(got, "FT-002 reading:") || !strings.Contains(got, "FT-004 interval:"+heavy+" OPEN") {
		t.Fatalf("reading below the previous one:\n%s", got)
	}
	evidence := x.text(t, `SELECT (evidence_json->>'value')||' '||(evidence_json->>'previous_value')||' '||(evidence_json->>'flags') FROM org_findings WHERE org_id=$1 AND finding_type='FT-002'`)
	if !strings.HasPrefix(evidence, "184300000 184700000 ") || !strings.Contains(evidence, "READING_BELOW_PREVIOUS") {
		t.Fatalf("evidence: %s", evidence)
	}
}

// B-BR-EMP-670: the panel reads the limits in use, saves over the revision it
// read, and never hides a type that has no input yet.
func TestFindingSettingsAreReadAndSavedOverTheirRevision(t *testing.T) {
	x := detectionFixture(t)
	fx := x.deviceFixtureState
	auditor := matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	matrixCall(t, fx, x.router, auditor, x.base+"/intelligence/settings/read", map[string]any{}, 403, "FORBIDDEN", "org.settings.manage", nil)
	read := func() map[string]any {
		t.Helper()
		return x.post(t, "/intelligence/settings/read", map[string]any{}, 200, "")["settings"].(map[string]any)
	}
	first := read()
	if first["revision"] != float64(0) || first["duplicate_window_minutes"] != float64(30) || first["outlier_threshold_percent"] != float64(20) || first["reference_source"] != "OFFICIAL" || first["late_entry_days"] != float64(7) || len(first["enabled_types"].([]any)) != 6 {
		t.Fatal("the limits in use before any change", first)
	}
	limits := first["limits"].(map[string]any)
	if window := limits["duplicate_window_minutes"].(map[string]any); window["min"] != float64(5) || window["max"] != float64(240) || limits["min_sample_intervals"] == nil || limits["missing_reading_days"] == nil || len(limits) != 11 {
		t.Fatal("accepted ranges", limits)
	}
	save := func(revision any, window int, types []string) map[string]any {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "duplicate_window_minutes": window, "max_speed_kmh": 150, "tank_tolerance_percent": 5, "outlier_threshold_percent": 25,
			"doc_quantity_tolerance_percent": 1, "doc_date_tolerance_days": 1, "price_threshold_percent": 5, "price_min_diff_cents": 1000, "enabled_types": types}
		if revision != nil {
			body["revision"] = revision
		}
		return body
	}
	x.post(t, "/intelligence/settings/save", save(nil, 4, []string{"FT-001"}), 422, "VALIDATION_FAILED")
	x.post(t, "/intelligence/settings/save", save(nil, 241, []string{"FT-001"}), 422, "VALIDATION_FAILED")
	x.post(t, "/intelligence/settings/save", save(nil, 60, []string{"FT-009"}), 422, "VALIDATION_FAILED")
	x.post(t, "/intelligence/settings/save", save(nil, 60, []string{"FT-001", "FT-001"}), 422, "VALIDATION_FAILED")
	x.post(t, "/intelligence/settings/save", save(nil, 60, []string{"FT-001", "FT-004"}), 200, "")
	if got := read(); got["revision"] != float64(1) || got["duplicate_window_minutes"] != float64(60) || len(got["enabled_types"].([]any)) != 2 {
		t.Fatal("saved limits", got)
	}
	// Clients from before late_entry_days do not send it: the stored value stays.
	late := save(1, 60, []string{"FT-001"})
	late["late_entry_days"] = 91
	x.post(t, "/intelligence/settings/save", late, 422, "VALIDATION_FAILED")
	late["late_entry_days"], late["operation_id"] = 0, onboardingID(t)
	x.post(t, "/intelligence/settings/save", late, 200, "")
	x.post(t, "/intelligence/settings/save", save(2, 60, []string{"FT-001"}), 200, "")
	if got := read(); got["revision"] != float64(3) || got["late_entry_days"] != float64(0) {
		t.Fatal("the late limit was not kept", got)
	}
	x.post(t, "/intelligence/settings/save", save(2, 90, []string{"FT-001"}), 409, "CONFLICT")
	x.post(t, "/intelligence/settings/save", save(3, 90, []string{"FT-001"}), 200, "")
	x.post(t, "/intelligence/settings/save", save(3, 45, []string{"FT-001"}), 409, "CONFLICT")
	// A client that names no revision keeps working as before.
	x.post(t, "/intelligence/settings/save", save(nil, 45, []string{"FT-001"}), 200, "")
	if got := read(); got["revision"] != float64(5) || got["duplicate_window_minutes"] != float64(45) {
		t.Fatal("limits after the refused changes", got)
	}
}

// Each company answers for its own records, a company that is not active is
// not read, and a disabled type raises nothing.
func TestFindingDetectionBoundaries(t *testing.T) {
	x := detectionFixture(t)
	foreign := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := foreign.onboarding.Repository.ActivateOrganization(t.Context(), foreign.scope, foreign.actor, foreign.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	unit := allocationUnit(t, foreign, "DET1")
	_, _ = lifecycleAssetIn(t, foreign, x.assets, unit, fleet.Active)
	settings := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "duplicate_window_minutes": 120, "max_speed_kmh": 200, "tank_tolerance_percent": 5, "outlier_threshold_percent": 20, "doc_quantity_tolerance_percent": 1, "doc_date_tolerance_days": 1, "price_threshold_percent": 5, "price_min_diff_cents": 1000, "enabled_types": []string{"FT-003"}}
	x.post(t, "/intelligence/settings/save", settings, 200, "")
	x.record(t, "150000", "184190000")
	x.record(t, "150000", "184190000")
	x.detect(t)
	if got := x.findings(t); got != "" {
		t.Fatalf("a disabled type raised:\n%s", got)
	}
	settings["operation_id"], settings["enabled_types"] = onboardingID(t), []string{"FT-001"}
	x.post(t, "/intelligence/settings/save", settings, 200, "")
	x.detect(t)
	if got := x.findings(t); !strings.HasPrefix(got, "FT-001 ") {
		t.Fatalf("a new setting was not read:\n%s", got)
	}
	var other int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_findings WHERE org_id<>$1`, x.scope.OrgID().String()).Scan(&other); err != nil || other != 0 {
		t.Fatal("another company received a finding", other, err)
	}

	// A person asks for a period: the same rules, and the answer counts.
	run := func(from, to string, status int, code string) map[string]any {
		return x.post(t, "/intelligence/findings/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "REPROCESS", "period_start": from, "period_end": to}, status, code)
	}
	today := time.Now().UTC().Format("2006-01-02")
	if got := run(today, today, 200, "")["result"].(map[string]any); got["raised_count"] != float64(0) || got["superseded_count"] != float64(0) {
		t.Fatalf("manual run %v", got)
	}
	run("2020-01-01", today, 422, "VALIDATION_FAILED")
	run(today, "2020-01-01", 422, "VALIDATION_FAILED")

	// Suspended companies wait.
	before := x.text(t, `SELECT count(*)::text FROM org_finding_runs WHERE org_id=$1`)
	if _, err := x.f.Admin.Exec(context.Background(), `UPDATE org_platform_index SET state='SUSPENDED' WHERE org_id=$1`, x.scope.OrgID().String()); err != nil {
		t.Fatal(err)
	}
	x.detect(t)
	if after := x.text(t, `SELECT count(*)::text FROM org_finding_runs WHERE org_id=$1`); after != before {
		t.Fatal("a suspended company was read")
	}
	for _, payload := range []string{`{"version":2}`, `{}`, `{"version":1,"org_id":"x"}`} {
		if err := x.job.Handle(t.Context(), jobs.Job{Kind: intelpg.FindingDetectionKind, Payload: json.RawMessage(payload)}); err == nil {
			t.Fatal("foreign payload accepted", payload)
		}
	}
}

// B-BR-EMP-729: the notice reaches who received the right for the whole
// company, once, only while the delegation has effect.
func TestFindingNoticeReachesTheSubstitute(t *testing.T) {
	x := detectionFixture(t)
	fx, org := x.deviceFixtureState, x.scope.OrgID().String()
	manager := matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, manager, "FLEET_MANAGER", "ORG", "ACTIVE")
	whole, both, part, ended := matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router), matrixNewPerson(t, fx, x.router)
	give := func(from, to matrixPerson, source, scope, target string) string {
		t.Helper()
		var assignment string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2 AND role=$3`, org, from.member, source).Scan(&assignment); err != nil {
			t.Fatal(err)
		}
		return matrixCall(t, fx, x.router, from, x.base+"/delegations/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "assignment_id": assignment, "membership_id": to.member, "role": "FLEET_MANAGER",
			"scope": scope, "target_id": target, "valid_to": time.Now().UTC().Add(time.Hour).Format(time.RFC3339), "reason": "Synthetic holiday"}, 201, "", "", nil)["id"].(string)
	}
	give(manager, whole, "FLEET_MANAGER", "ORG", org)
	give(manager, both, "FLEET_MANAGER", "ORG", org)
	give(x.owner, both, "OWNER", "ORG", org)
	give(manager, part, "FLEET_MANAGER", "ASSET", x.vehicle.AssetID)
	revoked := give(manager, ended, "FLEET_MANAGER", "ORG", org)
	matrixCall(t, fx, x.router, manager, x.base+"/delegations/"+revoked+"/revoke", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "", "", nil)
	x.record(t, "150000", "184190000")
	x.record(t, "150000", "184190000")
	x.detect(t)
	for name, c := range map[string]struct {
		who  matrixPerson
		want int
	}{"the giver": {manager, 1}, "another holder": {x.owner, 1}, "the substitute": {whole, 1}, "a substitute of two": {both, 1}, "a substitute for one vehicle": {part, 0}, "a former substitute": {ended, 0}} {
		var got int
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id) WHERE n.org_id=$1 AND r.kind='find.finding.raised' AND n.membership_id=$2`, org, c.who.member).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s: %d notices, want %d", name, got, c.want)
		}
	}
	// The audit names a person who holds the right, never a substitute.
	actor := x.text(t, `SELECT string_agg(DISTINCT actor_id::text,',') FROM org_audit_events WHERE org_id=$1 AND action='find.run.scheduled'`)
	for _, person := range []matrixPerson{whole, both, part, ended} {
		if actor == "" || strings.Contains(actor, person.account) {
			t.Error("the run is attributed to a substitute", actor)
		}
	}
}
