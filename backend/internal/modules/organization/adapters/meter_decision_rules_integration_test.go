//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	fleetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	eventpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/adapters"
	events "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/application"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// B-BR-EMP-287. The original comes from a device, at a fueling, with a photo.
// The correction keeps the origin only: a person typed it in a web session.
func TestMeterDecisionReplacementFacts(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second).Add(-24 * time.Hour)
	fx, store, installed := correctionFixture(t, 0, base)
	// No route stores a reading with a photo today, so the original goes in
	// through the guards of its tables.
	record := func(at time.Time, value int64) string {
		t.Helper()
		id, op := onboardingID(t), onboardingID(t)
		if err := database.WithOrgTx(t.Context(), fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO org_meter_readings(org_id,id,meter_id,segment_id,value,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,author_membership_id,capture_kind,enrollment_id,operation_id,request_hash,origin,method,state)
				VALUES($1,$2,$3,$4,$5,$6,$7,'America/Cuiaba',-14400,$8,'ENROLLED_DEVICE',$9,$10,repeat('a',64),'FUELING','TYPED_WITH_PHOTO','VALID')`,
				fx.scope.OrgID().String(), id, installed.MeterID, installed.SegmentID, value, at.Truncate(time.Microsecond), at.Nanosecond()%1000, fx.source.MembershipID, fx.source.EnrollmentID, op); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `INSERT INTO org_meter_reading_states(org_id,meter_id,reading_id,revision,state,flags,cause,operation_id) VALUES($1,$2,$3,1,'VALID','{}','INTAKE',$4)`, fx.scope.OrgID().String(), installed.MeterID, id, op)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	corrected := orgtime.Declaration{OccurredAt: base.Add(5*time.Hour + 7*time.Nanosecond), EntryZone: "America/Sao_Paulo", DeviceOffsetSeconds: -10800}
	kept := orgtime.Declaration{OccurredAt: base.Add(9*time.Hour + 123*time.Nanosecond), EntryZone: "America/Cuiaba", DeviceOffsetSeconds: -14400}
	for name, c := range map[string]struct {
		at       time.Time
		declared *orgtime.Declaration
		want     orgtime.Declaration
	}{
		"another instant":      {base.Add(2 * time.Hour), &corrected, corrected},
		"the original instant": {kept.OccurredAt, nil, kept},
	} {
		t.Run(name, func(t *testing.T) {
			original := record(c.at, 100_000)
			in := withOperation(decision(installed, original, 1, app.MeterSupersede, "Synthetic correction"), onboardingID(t))
			in.Value, _ = meter.NewValue(meter.Odometer, 90_000, nil)
			in.Declared = c.declared
			result, _, err := decide(t, fx, store, in)
			if err != nil || result.Replacement == nil {
				t.Fatal("correction refused", err)
			}
			var author, capture, session, device, operation, origin, method, zone string
			var value, offset int64
			var sub int
			var at time.Time
			if err := fx.f.Admin.QueryRow(t.Context(), `SELECT author_membership_id::text,capture_kind,COALESCE(web_session_id::text,''),COALESCE(enrollment_id::text,''),operation_id::text,
				origin,method,value,occurred_at,occurred_submicro,entry_zone,device_offset_seconds FROM org_meter_readings WHERE org_id=$1 AND id=$2`, fx.scope.OrgID().String(), result.Replacement.ReadingID).
				Scan(&author, &capture, &session, &device, &operation, &origin, &method, &value, &at, &sub, &zone, &offset); err != nil {
				t.Fatal(err)
			}
			if author != fx.member || capture != "WEB_SESSION" || session != fx.actor.SessionID || device != "" || operation != in.OperationID {
				t.Fatal("the correction does not name who decided it", author, capture, session, device, operation)
			}
			if origin != "FUELING" || method != "TYPED" || value != 90_000 {
				t.Fatal("origin, method or value of the correction", origin, method, value)
			}
			if got := at.Add(time.Duration(sub)); !got.Equal(c.want.OccurredAt) || zone != c.want.EntryZone || offset != c.want.DeviceOffsetSeconds {
				t.Fatal("declaration of the correction", got, zone, offset)
			}
			// The original keeps its own facts.
			if err := fx.f.Admin.QueryRow(t.Context(), `SELECT capture_kind,method,value,occurred_at,occurred_submicro,entry_zone FROM org_meter_readings WHERE org_id=$1 AND id=$2`, fx.scope.OrgID().String(), original).
				Scan(&capture, &method, &value, &at, &sub, &zone); err != nil {
				t.Fatal(err)
			}
			if got := at.Add(time.Duration(sub)); capture != "ENROLLED_DEVICE" || method != "TYPED_WITH_PHOTO" || value != 100_000 || !got.Equal(c.at) || zone != "America/Cuiaba" {
				t.Fatal("the original changed", capture, method, value, got, zone)
			}
			if latestReadingID(t, fx, store, installed) != result.Replacement.ReadingID {
				t.Fatal("the correction is not the current value")
			}
			if _, _, err := decide(t, fx, store, withOperation(decision(installed, result.Replacement.ReadingID, 1, app.MeterVoid, "Synthetic cleanup"), onboardingID(t))); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// B-BR-EMP-288. A flag of the order of the series is never confirmed away. An
// instant in the future is.
func TestMeterDecisionConfirmsOnlyRateAndFuture(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second).Add(-24 * time.Hour)
	fx, store, installed := correctionFixture(t, 0, base)
	validationRecord(t, fx, store, installed, base.Add(3*time.Hour), 100_000, readingStateRow{state: "VALID"})
	above, _ := validationRecord(t, fx, store, installed, base.Add(2*time.Hour), 100_500, readingStateRow{state: "SUSPECT", flags: "READING_ABOVE_NEXT", retroactive: true})
	future, _ := validationRecord(t, fx, store, installed, time.Now().UTC().Add(time.Hour), 120_000, readingStateRow{state: "SUSPECT", flags: "FUTURE_INSTANT"})
	before := readingStates(t, fx, above)
	if _, _, err := decide(t, fx, store, withOperation(decision(installed, above, 1, app.MeterConfirm, "Synthetic confirmation"), onboardingID(t))); !errors.Is(err, meter.ErrInvalid) {
		t.Fatal("a reading above its successor was confirmed", err)
	}
	if after := readingStates(t, fx, above); len(after) != len(before) {
		t.Fatal("the refusal left a revision", after)
	}
	result, _, err := decide(t, fx, store, withOperation(decision(installed, future, 1, app.MeterConfirm, "Synthetic clock ahead"), onboardingID(t)))
	if err != nil || result.Target.State != meter.Valid || result.Target.Revision != 2 {
		t.Fatal("a future instant was not confirmed", err, result.Target)
	}
	if rows := readingStates(t, fx, future); len(rows) != 2 || rows[1].state != "VALID" || rows[1].cause != "CONFIRMED" || rows[1].flags != "" {
		t.Fatal("history of the confirmation", rows)
	}
	if latestReadingID(t, fx, store, installed) != future {
		t.Fatal("the confirmed reading is not the current value")
	}
}

// failingWriter writes the first intents for real and then stops.
type failingWriter struct {
	real  events.Writer
	after int
	calls *int
}

func (w failingWriter) Enqueue(ctx context.Context, scope kernel.OrgScope, tx pgx.Tx, e event.Envelope, digest string) error {
	*w.calls++
	if *w.calls > w.after {
		return errors.New("synthetic failure of the second consumer")
	}
	return w.real.Enqueue(ctx, scope, tx, e, digest)
}

// B-BR-EMP-289. The decision fails after it wrote the correction, the new
// states, the audit event and the first of two intents. Nothing of it stays,
// and the same command works when the cause is gone.
func TestMeterDecisionFailsHalfwayAndLeavesNothing(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second).Add(-24 * time.Hour)
	fx, store, installed := correctionFixture(t, 0, base)
	high, _ := validationRecord(t, fx, store, installed, base.Add(2*time.Hour), 100_000, readingStateRow{state: "VALID"})
	low, _ := validationRecord(t, fx, store, installed, base.Add(3*time.Hour), 50_000, readingStateRow{state: "SUSPECT", flags: "READING_BELOW_PREVIOUS"})
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT ON org_event_intents TO "+role+";GRANT SELECT,INSERT,UPDATE ON job_queue TO "+role); err != nil {
		t.Fatal(err)
	}
	consumers := []string{"meter.synthetic_first", "meter.synthetic_second"}
	catalog, err := event.NewCatalog(fleetpg.MeterCorrectionEventDefinitions(consumers))
	if err != nil {
		t.Fatal(err)
	}
	stored := func() (text string) {
		t.Helper()
		if err := fx.f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_object(
			'readings',(SELECT jsonb_agg(to_jsonb(r) ORDER BY r.id) FROM org_meter_readings r WHERE r.org_id=$1),
			'states',(SELECT jsonb_agg(to_jsonb(s) ORDER BY s.reading_id,s.revision) FROM org_meter_reading_states s WHERE s.org_id=$1),
			'audit',(SELECT count(*) FROM org_audit_events a WHERE a.org_id=$1),
			'intents',(SELECT count(*) FROM org_event_intents i WHERE i.org_id=$1),
			'jobs',(SELECT count(*) FROM job_queue))::text`, fx.scope.OrgID().String()).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	supersede := withOperation(decision(installed, high, 1, app.MeterSupersede, "Synthetic correction"), onboardingID(t))
	supersede.Value, _ = meter.NewValue(meter.Odometer, 40_000, nil)
	writer := eventpg.NewStore(fx.f.Runtime)
	before := stored()
	for name, in := range map[string]app.MeterDecisionInput{
		"supersede": supersede,
		"void":      withOperation(decision(installed, high, 1, app.MeterVoid, "Synthetic void"), onboardingID(t)),
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			store.Recalculation = &fleetpg.MeterRecalculation{Catalog: catalog, Writer: failingWriter{real: writer, after: 1, calls: &calls}, Consumers: consumers}
			if _, _, err := decide(t, fx, store, in); !errors.Is(err, app.ErrUnavailable) || calls != 2 {
				t.Fatal("the decision did not fail at the second consumer", err, calls)
			}
			if after := stored(); after != before {
				t.Fatalf("a decision that failed left something:\n%s\n%s", before, after)
			}
		})
	}
	store.Recalculation = &fleetpg.MeterRecalculation{Catalog: catalog, Writer: writer, Consumers: consumers}
	result, replay, err := decide(t, fx, store, supersede)
	if err != nil || replay || result.Target.State != meter.Voided || len(result.Reevaluated) != 1 || result.Reevaluated[0].ReadingID != low || result.Reevaluated[0].State != meter.Valid {
		t.Fatal("the same command after the failure", err, replay, result)
	}
	var audits, intents int
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND operation_id=$2 AND action='meter.reading.corrected'),
		(SELECT count(DISTINCT consumer) FROM org_event_intents WHERE org_id=$1 AND event_id=$2)`, fx.scope.OrgID().String(), supersede.OperationID).Scan(&audits, &intents); err != nil || audits != 1 || intents != 2 {
		t.Fatal("audit and intents of the decision", audits, intents, err)
	}
}

// decideReading sends one decision through the company route.
func (x levelsFixture) decideReading(t *testing.T, p matrixPerson, reading string, fields map[string]any, status int, code string) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1, "reason": "Synthetic decision"}
	for key, value := range fields {
		body[key] = value
	}
	return x.call(t, p, "/fleet/assets/"+x.vehicle.AssetID+"/meters/"+x.vehicle.MeterID+"/readings/"+reading+"/decide", body, status, code, "")
}

// measured records one fueling with its own reading and gives both identifiers.
func (x levelsFixture) measured(t *testing.T, value string) (fueling, reading string) {
	t.Helper()
	reading = onboardingID(t)
	*x.purchase++ // Another volume each time, so that no two look repeated.
	op := x.op(t, x.syncFixtureState, x.declaredNow(t), func(_, p map[string]any) {
		r := p["reading"].(map[string]any)
		r["reading_id"], r["value"] = reading, value
		p["quantity"], p["paid_total"], p["unit_price"] = strconv.Itoa(20000+*x.purchase*20000), strconv.Itoa(10000+*x.purchase*12000), nil
	})
	if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
		t.Fatal("fueling refused", ack.Result(), ack.Code())
	}
	return op.Snapshot().Entity.ID, reading
}

// B-BR-EMP-290. The parent is a real fueling. Before the approval its reading
// is decided directly, after it only an amendment may change the reading.
func TestMeterDecisionOfAnApprovedFueling(t *testing.T) {
	x := approvalLevelsFixture(t)
	owner, reviewer := x.as(t, "OWNER", "ORG"), x.as(t, "FINANCE", "ORG")
	_, submitted := x.measured(t, "100")
	fueling, approved := x.measured(t, "200")
	returned, back := x.measured(t, "300")
	review := func(id, kind string, sequence int) string {
		t.Helper()
		return x.call(t, reviewer, "/fuelings/"+id+"/review/decide", x.decision(t, kind, sequence), 200, "", "")["state"].(string)
	}
	review(fueling, "OPEN", 1)
	if state := review(fueling, "APPROVE", 2); state != "APPROVED" {
		t.Fatal("the fueling is not approved", state)
	}
	review(returned, "OPEN", 1)
	review(returned, "RETURN", 2)
	correction := map[string]any{"decision": "SUPERSEDE", "kind": "ODOMETER", "value": "210"}
	for _, fields := range []map[string]any{correction, {"decision": "VOID"}} {
		x.decideReading(t, owner, approved, fields, 409, "AMENDMENT_REQUIRED")
	}
	if n := currentRevision(t, x.syncFixtureState, approved); n != 1 {
		t.Fatal("the refusal changed the reading", n)
	}
	for _, reading := range []string{submitted, back} {
		if got := x.decideReading(t, owner, reading, map[string]any{"decision": "VOID"}, 200, "")["reading"].(map[string]any); got["state"] != "VOIDED" {
			t.Fatal("a parent that is not approved", got)
		}
	}
}

// B-BR-EMP-291. Pages follow the order of the series, the state is a filter
// and a driver reads the vehicle that he has, and no other.
func TestMeterHistoryPagesFilterAndDriver(t *testing.T) {
	x := approvalLevelsFixture(t)
	owner := x.as(t, "OWNER", "ORG")
	var readings []string
	for _, value := range []string{"100", "200", "300", "150", "400"} {
		_, id := x.measured(t, value)
		readings = append(readings, id)
	}
	x.decideReading(t, owner, readings[1], map[string]any{"decision": "VOID"}, 200, "")
	path := "/fleet/assets/" + x.vehicle.AssetID + "/meters/" + x.vehicle.MeterID + "/readings/list"
	list := func(p matrixPerson, body map[string]any) (ids []string, next string) {
		t.Helper()
		page := x.call(t, p, path, body, 200, "", "")
		for _, item := range page["items"].([]any) {
			ids = append(ids, item.(map[string]any)["id"].(string))
		}
		next, _ = page["next_cursor"].(string)
		return ids, next
	}
	walk := func(p matrixPerson, body map[string]any) (ids []string, pages int) {
		t.Helper()
		for {
			part, next := list(p, body)
			ids, pages = append(ids, part...), pages+1
			if next == "" {
				return ids, pages
			}
			if pages > 10 {
				t.Fatal("the pages never end")
			}
			body["cursor"] = next
		}
	}
	same := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatal("history", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatal("history", got, want)
			}
		}
	}
	all, pages := walk(owner, map[string]any{"limit": 2})
	if pages != 3 {
		t.Fatal("pages of two", pages)
	}
	same(all[1:], readings...) // The first is the opening of the meter.
	for state, want := range map[string][]string{"VOIDED": {readings[1]}, "SUSPECT": {readings[3]}, "VALID": {all[0], readings[0], readings[2], readings[4]}} {
		got, _ := walk(owner, map[string]any{"limit": 3, "state": state})
		same(got, want...)
	}
	x.call(t, owner, path, map[string]any{"limit": 2, "state": "OTHER"}, 422, "VALIDATION_FAILED", "")
	// A cursor belongs to its filter.
	_, next := list(owner, map[string]any{"limit": 2, "state": "VALID"})
	x.call(t, owner, path, map[string]any{"limit": 2, "cursor": next}, 400, "MALFORMED", "")

	driver := x.as(t, "DRIVER", "SELF")
	x.call(t, driver, path, map[string]any{"limit": 2}, 403, "FORBIDDEN", "fleet.asset.read")
	assignment, _ := x.assign(t, driver.employee, x.vehicle.AssetID, "PRIMARY", nil, nil)
	mine, _ := walk(driver, map[string]any{"limit": 2})
	same(mine, all...)
	x.call(t, driver, "/fleet/assets/"+x.vehicle.AssetID+"/meters/"+x.vehicle.MeterID+"/readings/suspect/list", map[string]any{"limit": 2}, 403, "FORBIDDEN", "meter.reading.correct")
	x.end(t, x.vehicle.AssetID, assignment)
	x.call(t, driver, path, map[string]any{"limit": 2}, 403, "FORBIDDEN", "fleet.asset.read")
}
