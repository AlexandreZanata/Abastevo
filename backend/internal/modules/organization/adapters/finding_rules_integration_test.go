//go:build integration

package adapters_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
)

// finding answers the one stored finding of a type and subject.
func (x *detectionState) finding(t *testing.T, kind, subject string) map[string]any {
	t.Helper()
	for _, item := range x.post(t, "/intelligence/findings/list", map[string]any{}, 200, "")["findings"].([]any) {
		if f := item.(map[string]any); f["finding_type"] == kind && f["subject_key"] == subject {
			return f
		}
	}
	t.Fatal("no finding", kind, subject, x.findings(t))
	return nil
}

func findingCommand(t *testing.T, action string, fields map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": action}
	maps.Copy(body, fields)
	return body
}

// suspectReadings makes the fixture judge readings as the running server does.
func (x *detectionState) suspectReadings() {
	policy := meter.DefaultPlausibility()
	x.meters.Plausibility = &policy
}

func (x *detectionState) readingOf(t *testing.T, fueling string) string {
	t.Helper()
	var id string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT reading_id::text FROM org_fuelings WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), fueling).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// BR-FIND-002 and BR-FIND-003: each finding names the records it compared, the
// values, the method and the limit in force, and its severity and its text come
// from the catalogue.
func TestFindingStoresWhatItComparedAndTheLimit(t *testing.T) {
	x := detectionFixture(t)
	opening := x.buy(t, "20000", "184200000")
	var closers []string
	for i := 1; i <= 3; i++ {
		closers = append(closers, x.buy(t, fmt.Sprint(20000+i), fmt.Sprint(184200000+i*100000)))
	}
	heavy := x.buy(t, "60000", "184600000")
	first, second := x.record(t, "150000", "184610000"), x.record(t, "150000", "184610000")
	over := x.record(t, "300000", "184620000")
	x.suspectReadings()
	back := x.record(t, "10000", "184300000")
	x.detect(t)

	shown := func(f map[string]any, want map[string]any) {
		t.Helper()
		evidence := f["evidence"].(map[string]any)
		for key, value := range want {
			if fmt.Sprint(evidence[key]) != fmt.Sprint(value) {
				t.Errorf("%v %s: got %v, want %v", f["finding_type"], key, evidence[key], value)
			}
		}
		if f["method_version"] != "findings-v1" || f["run_id"] == nil || evidence["occurred_at"] == nil || !strings.HasPrefix(f["non_proof_note"].(string), "Não comprova") {
			t.Errorf("%v has no method, run, instant or limit of what it proves: %v", f["finding_type"], f)
		}
	}
	shown(x.finding(t, "FT-001", "fueling:"+first+":"+second), map[string]any{"fueling_ids": []string{first, second}, "quantity_milli": float64(150000), "paid_centavos": float64(150000), "window_minutes": 30})
	shown(x.finding(t, "FT-003", "fueling:"+over), map[string]any{"fueling_ids": []string{over}, "quantity_milli": float64(300000), "capacity_milli": x.number(t, `SELECT sum(capacity) FROM org_asset_tanks WHERE org_id=$1`),
		"limit_milli": x.number(t, `SELECT max(tank_limit) FROM org_fuelings WHERE org_id=$1`)})
	shown(x.finding(t, "FT-004", "interval:"+heavy), map[string]any{"threshold_percent": 20, "baseline_spans": 3, "usage": 100000, "quantity_milli": 60000,
		"interval_fueling_ids": []string{closers[2], heavy}, "baseline_fueling_ids": closers, "fueling_ids": []string{heavy}})
	odd := x.finding(t, "FT-002", "reading:"+x.readingOf(t, back))
	shown(odd, map[string]any{"reading_id": x.readingOf(t, back), "value": float64(184300000), "previous_value": float64(184620000), "limit_per_hour": float64(meter.DefaultDistancePerHour), "fueling_ids": []string{back}, "trip_ids": []string{}, "invalidates": []string{}, "origin": "FUELING"})
	if odd["severity"] != "MEDIUM" || opening == "" {
		t.Fatal("nothing depends on this reading yet", odd)
	}

	// Each run keeps what it applied (BR-FIND-011).
	var run map[string]any
	if err := json.Unmarshal([]byte(x.text(t, `SELECT to_jsonb(r)::text FROM org_finding_runs r WHERE org_id=$1 ORDER BY started_at DESC LIMIT 1`)), &run); err != nil {
		t.Fatal(err)
	}
	if got := run["parameters_json"].(map[string]any); run["method_version"] != "findings-v1" || run["period_start"] == nil || run["period_end"] == nil || fmt.Sprint(got["types"]) != "[FT-001 FT-002 FT-003 FT-004 FT-005]" ||
		got["duplicate_window_minutes"] != float64(30) || got["max_speed_kmh"] != float64(150) || got["outlier_threshold_percent"] != float64(20) || got["min_sample_intervals"] != float64(3) || got["meter_distance_per_hour"] != float64(150000) {
		t.Fatal("run", run)
	}
}

func (x *detectionState) number(t *testing.T, query string) float64 {
	t.Helper()
	var n float64
	if err := x.f.Admin.QueryRow(t.Context(), query, x.scope.OrgID().String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// receipt plants a document with these bytes on the fuelings.
func (x *detectionState) receipt(t *testing.T, content, state string, fuelings ...string) string {
	t.Helper()
	id := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_documents(org_id,id,kind,data_mode,operation_id,created_by,original_sha256,original_bytes,original_type,storage_state,storage_revision,extraction_state,extraction_revision,structure_state,structure_revision,conference_state,conference_revision,reconciliation_state,fiscal_state,fiscal_revision)
		VALUES($1,$2,'RECEIPT','SYNTHETIC',$2,$3,encode(sha256($4::bytea),'hex'),1000,'image/jpeg',$5,3,'NONE',1,'NOT_APPLICABLE',1,'UNCONFERRED',1,'UNALLOCATED','NOT_CONSULTED',1)`,
		x.scope.OrgID().String(), id, x.owner.member, []byte(content), state)
	for _, fueling := range fuelings {
		plantRow(t, x.f, `INSERT INTO org_document_links(org_id,document_id,target_kind,target_id,fueling_id,operation_id,created_by) VALUES($1,$2,'FUELING',$3,$3,$4,$5)`,
			x.scope.OrgID().String(), id, fueling, onboardingID(t), x.owner.member)
	}
	return id
}

// BR-FIND-003, FT-001: one receipt on two fuelings is a question at any
// distance and with any values, and it makes an equal pair HIGH.
func TestOneReceiptOnTwoFuelingsIsASevereQuestion(t *testing.T) {
	x := detectionFixture(t)
	first, second := x.record(t, "150000", "184190000"), x.record(t, "150000", "184190000")
	plain, equal := x.record(t, "20000", "184191000"), x.record(t, "20000", "184192000")
	one, other, last := x.record(t, "30001", "184193000"), x.record(t, "40002", "184194000"), x.record(t, "50003", "184195000")
	own, copied := x.receipt(t, "one receipt", "STORED", first), x.receipt(t, "one receipt", "STORED", second)
	shared := x.receipt(t, "another receipt", "RECEIVED", one, other)
	x.receipt(t, "pump photo", "STORED", second)
	x.receipt(t, "another receipt", "STORED", last) // Not compared: the other file was not verified.
	x.detect(t)
	pair, alike, split := "fueling:"+first+":"+second, "fueling:"+plain+":"+equal, "fueling:"+one+":"+other
	want := []string{"FT-001 " + pair + " OPEN", "FT-001 " + alike + " OPEN", "FT-001 " + split + " OPEN"}
	slices.Sort(want)
	if got := x.findings(t); got != strings.Join(want, "\n") {
		t.Fatal(got)
	}
	for subject, c := range map[string]struct {
		severity  string
		documents []string
	}{pair: {"HIGH", []string{own, copied}}, alike: {"MEDIUM", nil}, split: {"HIGH", []string{shared}}} {
		got := x.finding(t, "FT-001", subject)
		documents, _ := got["evidence"].(map[string]any)["document_ids"].([]any)
		slices.Sort(c.documents)
		if got["severity"] != c.severity || fmt.Sprint(documents) != fmt.Sprint(c.documents) {
			t.Fatal(subject, got, c)
		}
	}
	if evidence := x.finding(t, "FT-001", split)["evidence"].(map[string]any); evidence["first_quantity_milli"] != float64(30001) || evidence["quantity_milli"] != float64(40002) || evidence["first_paid_centavos"] != float64(30001) {
		t.Fatal("the values of both", evidence)
	}
	// A person who kept the pair answered it; a voided one no longer counts.
	plantRow(t, x.f, `DELETE FROM org_findings WHERE org_id=$1`, x.scope.OrgID().String())
	low, high := min(one, other), max(one, other)
	plantRow(t, x.f, `INSERT INTO org_fueling_duplicate_decisions(org_id,fueling_id,other_id,revision,other_revision,opened_id,opened_sequence,reason,actor_membership_id,operation_id)
		VALUES($1,$2,$3,1,1,$2,1,'Synthetic shared receipt',$4,$5)`, x.scope.OrgID().String(), low, high, x.owner.member, onboardingID(t))
	x.decide(t, second, "OPEN", "", 1, nil)
	x.decide(t, second, "REJECT", "Synthetic reason", 2, nil)
	x.detect(t)
	if got := x.findings(t); got != "FT-001 "+alike+" OPEN" {
		t.Fatal(got)
	}
	// A receipt that arrives later wakes the hourly run by itself: nothing else
	// was stored since the last one.
	plantRow(t, x.f, `UPDATE org_finding_runs SET started_at=clock_timestamp()+interval '1 day' WHERE org_id=$1`, x.scope.OrgID().String())
	for _, fueling := range []string{plain, last} {
		plantRow(t, x.f, `UPDATE org_document_links SET created_at=clock_timestamp()+interval '2 days' WHERE org_id=$1 AND document_id=$2`, x.scope.OrgID().String(), x.receipt(t, "late photo", "STORED", fueling))
	}
	x.detect(t)
	if got := x.finding(t, "FT-001", "fueling:"+plain+":"+last); got["severity"] != "HIGH" {
		t.Fatal(got)
	}
}

// B-BR-EMP-662: an equal pair with the same receipt is HIGH also when a third
// fueling of that receipt stands between the two.
func TestEqualPairKeepsItsReceiptAroundAnotherFueling(t *testing.T) {
	x := detectionFixture(t)
	first, between, second := x.record(t, "20000", "184190000"), x.record(t, "20001", "184190000"), x.record(t, "20000", "184190000")
	receipt := x.receipt(t, "one receipt", "STORED", first, between, second)
	x.detect(t)
	for _, subject := range []string{"fueling:" + first + ":" + between, "fueling:" + first + ":" + second, "fueling:" + between + ":" + second} {
		got := x.finding(t, "FT-001", subject)
		if got["severity"] != "HIGH" || fmt.Sprint(got["evidence"].(map[string]any)["document_ids"]) != "["+receipt+"]" {
			t.Fatal(subject, got)
		}
	}
}

// FT-001: when the times tie, the amount and receipt checks must both
// compare a fueling with its immediate predecessor in the same order.
func TestEqualFuelingsWithOneTimeAndReceiptAskOncePerLaterFueling(t *testing.T) {
	x := detectionFixture(t)
	ids := []string{x.record(t, "20000", "184190000"), x.record(t, "20000", "184190000"), x.record(t, "20000", "184190000")}
	slices.Sort(ids)
	plantRow(t, x.f, `UPDATE org_fuelings SET occurred_at=(SELECT occurred_at FROM org_fuelings WHERE org_id=$1 AND id=$2) WHERE org_id=$1 AND id IN ($3, $4)`, x.scope.OrgID().String(), ids[0], ids[1], ids[2])
	x.receipt(t, "same receipt", "STORED", ids...)
	x.detect(t)
	want := []string{"FT-001 fueling:" + ids[0] + ":" + ids[1] + " OPEN", "FT-001 fueling:" + ids[1] + ":" + ids[2] + " OPEN"}
	if got := x.findings(t); got != strings.Join(want, "\n") {
		t.Fatalf("want only the two consecutive pairs, got %s", got)
	}
}

// moved places a fueling at another moment.
func (x *detectionState) moved(t *testing.T, fueling, by string) {
	t.Helper()
	plantRow(t, x.f, `UPDATE org_fuelings SET occurred_at=occurred_at+$3::text::interval WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), fueling, by)
}

// B-BR-EMP-662: each later fueling is one question, so one invoice on many
// fuelings neither hides another pair nor stops the questions from leaving.
func TestOneInvoiceOfManyFuelingsAsksOnceForEach(t *testing.T) {
	x := detectionFixture(t)
	var bought []string
	for i := range 36 {
		id := x.record(t, fmt.Sprint(20000+i), fmt.Sprint(184190000+i*1000))
		x.moved(t, id, fmt.Sprintf("-%d hours", 400-i))
		bought = append(bought, id)
	}
	x.receipt(t, "copied receipt", "STORED", bought[0])
	x.receipt(t, "copied receipt", "STORED", bought[1])
	x.receipt(t, "one invoice", "STORED", bought[2:]...)
	question := func(first, second int) string { return "FT-001 fueling:" + bought[first] + ":" + bought[second] }
	want := []string{question(0, 1) + " OPEN"}
	for i := 3; i < len(bought); i++ {
		want = append(want, question(i-1, i)+" OPEN")
	}
	slices.Sort(want)
	x.detect(t)
	if got := strings.Split(x.findings(t), "\n"); !slices.Equal(got, want) {
		t.Fatalf("%d questions, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	x.decide(t, bought[20], "OPEN", "", 1, nil)
	x.decide(t, bought[20], "REJECT", "Synthetic reason", 2, nil)
	// A person kept the nearest pair of one more: the question goes one back.
	plantRow(t, x.f, `INSERT INTO org_fueling_duplicate_decisions(org_id,fueling_id,other_id,revision,other_revision,opened_id,opened_sequence,reason,actor_membership_id,operation_id)
		VALUES($1,$2,$3,1,1,$2,1,'Synthetic shared receipt',$4,$5)`, x.scope.OrgID().String(), min(bought[30], bought[31]), max(bought[30], bought[31]), x.owner.member, onboardingID(t))
	x.detect(t)
	got := x.findings(t)
	for line, state := range map[string]string{question(19, 20): " SUPERSEDED", question(20, 21): " SUPERSEDED", question(19, 21): " OPEN", question(0, 1): " OPEN",
		question(30, 31): " SUPERSEDED", question(29, 31): " OPEN", question(31, 32): " OPEN"} {
		if !strings.Contains(got, line+state) {
			t.Errorf("want %s%s in\n%s", line, state, got)
		}
	}
}

// BR-FUEL-001 and FT-001: two products bought at one stop of one vehicle may
// share the receipt. The same receipt is still a question for the same product,
// for another moment and for another vehicle.
func TestTwoProductsOfOneStopShareAReceiptWithoutAQuestion(t *testing.T) {
	x := detectionFixture(t)
	org := x.scope.OrgID().String()
	additive := func(id string) {
		plantRow(t, x.f, `UPDATE org_fuelings SET product='ARLA_32' WHERE org_id=$1 AND id=$2`, org, id)
	}
	diesel, arla := x.record(t, "20000", "184190000"), x.record(t, "20001", "184190000")
	x.moved(t, diesel, "-20 hours")
	x.moved(t, arla, "-19 hours -31 minutes")
	additive(arla)
	x.receipt(t, "one stop", "STORED", diesel, arla)
	late, later := x.record(t, "20002", "184190000"), x.record(t, "20003", "184190000")
	x.moved(t, late, "-50 hours")
	x.moved(t, later, "-49 hours")
	additive(later)
	x.receipt(t, "another moment", "STORED", late, later)
	one, again := x.record(t, "20004", "184190000"), x.record(t, "20005", "184190000")
	x.moved(t, one, "-90 hours")
	x.moved(t, again, "-90 hours")
	x.receipt(t, "the same product", "STORED", one, again)
	mine, other := x.record(t, "20006", "184190000"), x.record(t, "20007", "184190000")
	x.moved(t, mine, "-120 hours")
	x.moved(t, other, "-119 hours -55 minutes")
	additive(other)
	plantRow(t, x.f, `UPDATE org_fuelings SET asset_id=$3 WHERE org_id=$1 AND id=$2`, org, other,
		payableState{advanceState: advanceState{expenseState: x.expenseState, org: org}}.anotherVehicle(t))
	x.receipt(t, "another vehicle", "STORED", mine, other)
	x.detect(t)
	var got []string
	for line := range strings.SplitSeq(x.findings(t), "\n") {
		if strings.HasPrefix(line, "FT-001 ") {
			got = append(got, line)
		}
	}
	want := []string{"FT-001 fueling:" + late + ":" + later + " OPEN", "FT-001 fueling:" + one + ":" + again + " OPEN", "FT-001 fueling:" + mine + ":" + other + " OPEN"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// BR-FIND-003, FT-002: a reading that leaves a closed consumption interval or an
// approved trip without its figure is HIGH.
func TestIncoherentReadingIsHighWhenAFigureDependsOnIt(t *testing.T) {
	x := detectionFixture(t)
	org := x.scope.OrgID().String()
	x.buy(t, "20000", "184200000")
	x.suspectReadings()
	inside := x.buy(t, "20001", "184100000")
	x.meters.Plausibility = nil // The next full tank is far away and right.
	x.buy(t, "20002", "184300000")
	x.suspectReadings()
	trip, planned := x.record(t, "20003", "184150000"), onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_trips(org_id,id,operation_id,payload_digest,asset_id,driver_employee_id,author_membership_id,author_employee_id,enrollment_id,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,meter_id,segment_id,reading_id,reporting_day,reporting_zone,reporting_source,state)
		SELECT f.org_id,$3::uuid,gen_random_uuid(),f.payload_digest,f.asset_id,f.author_employee_id,f.author_membership_id,f.author_employee_id,f.enrollment_id,f.occurred_at,0,f.entry_zone,f.device_offset_seconds,f.meter_id,f.segment_id,f.reading_id,current_date,f.entry_zone,'organization','COMPLETED'
		FROM org_fuelings f WHERE f.org_id=$1 AND f.id=$2`, org, trip, planned)
	review := func(sequence int, kind, state string) {
		plantRow(t, x.f, `INSERT INTO org_trip_review_entries(org_id,trip_id,sequence,kind,revision,state,reason,actor_membership_id,actor_employee_id,operation_id)
			SELECT t.org_id,t.id,$3,$4,1,$5,'',t.author_membership_id,t.author_employee_id,gen_random_uuid() FROM org_trips t WHERE t.org_id=$1 AND t.id=$2`, org, planned, sequence, kind, state)
	}
	review(1, "SUBMIT", "SUBMITTED")
	x.detect(t)
	got := x.finding(t, "FT-002", "reading:"+x.readingOf(t, inside))
	if got["severity"] != "HIGH" || fmt.Sprint(got["evidence"].(map[string]any)["invalidates"]) != "[CONSUMPTION_INTERVAL]" {
		t.Fatal("a closed interval lost its figure", got)
	}
	got = x.finding(t, "FT-002", "reading:"+x.readingOf(t, trip))
	if evidence := got["evidence"].(map[string]any); got["severity"] != "MEDIUM" || fmt.Sprint(evidence["trip_ids"]) != "["+planned+"]" || fmt.Sprint(evidence["invalidates"]) != "[]" {
		t.Fatal("a trip that still waits", got)
	}
	plantRow(t, x.f, `DELETE FROM org_findings WHERE org_id=$1`, org)
	review(2, "OPEN", "IN_REVIEW")
	review(3, "APPROVE", "APPROVED")
	x.post(t, "/intelligence/findings/decide", findingCommand(t, "REPROCESS", nil), 200, "")
	got = x.finding(t, "FT-002", "reading:"+x.readingOf(t, trip))
	if got["severity"] != "HIGH" || fmt.Sprint(got["evidence"].(map[string]any)["invalidates"]) != "[TRIP_DISTANCE]" {
		t.Fatal("an approved trip uses it", got)
	}
}

// BR-FIND-002 and BR-FIND-003: a question that a person asks about named
// records passes the same rule. The command chooses neither the severity nor
// the author, and raises nothing that the rule does not find.
func TestNamedFindingPassesTheSameRule(t *testing.T) {
	x := detectionFixture(t)
	first, second := x.record(t, "150000", "184190000"), x.record(t, "150000", "184190000")
	lone := x.record(t, "20000", "184195000")
	subject := "fueling:" + first + ":" + second
	ask := func(kind, subject string, fields map[string]any, status int, code string) map[string]any {
		t.Helper()
		body := findingCommand(t, "RAISE_OR_DETECT", map[string]any{"synthetic_signal_kind": kind, "subject_key": subject})
		maps.Copy(body, fields)
		got := x.post(t, "/intelligence/findings/decide", body, status, code)
		result, _ := got["result"].(map[string]any)
		return result
	}
	for name, c := range map[string][2]string{"free text": {"FT-001", "fuel:test"}, "no record": {"FT-003", ""}, "another company's record": {"FT-003", "fueling:" + onboardingID(t)}, "no difference": {"FT-003", "fueling:" + lone},
		"one record of a pair": {"FT-001", "fueling:" + lone}, "a type without records": {"FT-006", subject}} {
		ask(c[0], c[1], map[string]any{"severity": "HIGH"}, 422, "VALIDATION_FAILED")
		if got := x.findings(t); got != "" {
			t.Fatal(name, got)
		}
	}
	got := ask("FT-001", subject, map[string]any{"severity": "HIGH", "author_membership_id": x.owner.member}, 200, "")
	stored := x.finding(t, "FT-001", subject)
	if got["deduplicated"] != false || got["finding_id"] != stored["id"] || got["severity"] != "MEDIUM" || stored["severity"] != "MEDIUM" || stored["author_membership_id"] == x.owner.member || stored["run_id"] == nil {
		t.Fatal("raised by a person", got, stored)
	}
	if again := ask("FT-001", subject, nil, 200, ""); again["deduplicated"] != true || again["finding_id"] != stored["id"] {
		t.Fatal("asked twice", again)
	}
	// The hourly run finds the same difference and asks nothing new.
	x.detect(t)
	if got := x.findings(t); got != "FT-001 "+subject+" OPEN" {
		t.Fatal(got)
	}
	plantRow(t, x.f, `DELETE FROM org_findings WHERE org_id=$1`, x.scope.OrgID().String())
	plantRow(t, x.f, `INSERT INTO org_finding_settings(org_id,enabled_types_json) VALUES($1,'["FT-003"]')`, x.scope.OrgID().String())
	ask("FT-001", subject, nil, 422, "VALIDATION_FAILED")
}

// BR-FIND-006: every decision has a written reason, and a confirmation also says
// what happens to which record. DISMISSED closes without an analysis.
func TestFindingDecisionNamesItsReasonAndFollowup(t *testing.T) {
	x := detectionFixture(t)
	first, second := x.record(t, "150000", "184190000"), x.record(t, "150000", "184190000")
	over, other := x.record(t, "300000", "184690000"), x.record(t, "300001", "184695000")
	wrong := x.record(t, "300002", "184697000")
	x.detect(t)
	decide := func(kind, subject, action string, fields map[string]any, status int, code string) {
		t.Helper()
		body := findingCommand(t, action, map[string]any{"finding_id": x.finding(t, kind, subject)["id"], "revision": 1, "reason": "Synthetic explanation"})
		maps.Copy(body, fields)
		x.post(t, "/intelligence/findings/decide", body, status, code)
	}
	pair := "fueling:" + first + ":" + second
	for _, action := range []string{"CONFIRM", "EXPLAIN", "FALSE_POSITIVE", "DISMISS"} {
		decide("FT-001", pair, action, map[string]any{"reason": "  ", "followup_action": "NONE"}, 422, "VALIDATION_FAILED")
	}
	for name, fields := range map[string]map[string]any{"no choice": {}, "an unknown choice": {"followup_action": "DELETE"}, "no record of two": {"followup_action": "VOID"},
		"another record": {"followup_action": "VOID", "followup_subject": "fueling:" + over}, "a record for nothing": {"followup_action": "NONE", "followup_subject": "fueling:" + first}} {
		decide("FT-001", pair, "CONFIRM", fields, 422, "VALIDATION_FAILED")
		if got := x.finding(t, "FT-001", pair); got["state"] != "OPEN" || got["revision"] != float64(1) {
			t.Fatal(name, got)
		}
	}
	decide("FT-001", pair, "CONFIRM", map[string]any{"followup_action": "VOID", "followup_subject": "fueling:" + second}, 200, "")
	if got := x.finding(t, "FT-001", pair); got["state"] != "CONFIRMED" || got["followup_action"] != "VOID" || got["followup_subject"] != "fueling:"+second || got["decision_reason"] != "Synthetic explanation" {
		t.Fatal("confirmed", got)
	}
	// One record needs no name, and no change is an answer too.
	decide("FT-003", "fueling:"+over, "CONFIRM", map[string]any{"followup_action": "AMEND"}, 200, "")
	if got := x.finding(t, "FT-003", "fueling:"+over); got["followup_subject"] != "fueling:"+over {
		t.Fatal("amend", got)
	}
	decide("FT-003", "fueling:"+other, "CONFIRM", map[string]any{"followup_action": "NONE"}, 200, "")
	if got := x.finding(t, "FT-003", "fueling:"+other); got["followup_action"] != "NONE" || got["followup_subject"] != nil {
		t.Fatal("none", got)
	}
	decide("FT-003", "fueling:"+wrong, "DISMISS", nil, 200, "")
	if got := x.finding(t, "FT-003", "fueling:"+wrong); got["state"] != "DISMISSED" || got["decision_reason"] != "Synthetic explanation" || got["decided_by_membership_id"] != x.owner.member {
		t.Fatal("dismissed", got)
	}
	decide("FT-003", "fueling:"+wrong, "EXPLAIN", map[string]any{"revision": 2}, 409, "FINDING_CLOSED")
	x.detect(t)
	if got := x.findings(t); strings.Contains(got, "OPEN") {
		t.Fatal("a decided question came back", got)
	}
}

// records is one line per table of everything a company stores, except what a
// finding itself writes: the findings, their runs, and the trail, the notices
// and the command receipts that tell about them.
func (x *detectionState) records(t *testing.T) map[string]string {
	t.Helper()
	own := []string{"org_findings", "org_finding_runs", "org_audit_events", "org_f6_commands"}
	rows, err := x.f.Admin.Query(t.Context(), `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname LIKE 'org%' AND c.relname NOT LIKE 'org_notification%' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(own, name) {
			names = append(names, name)
		}
	}
	rows.Close()
	out := map[string]string{}
	for _, name := range names {
		var line string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)||' '||COALESCE(md5(string_agg(r::text,'|' ORDER BY r::text)),'') FROM `+name+` r`).Scan(&line); err != nil {
			t.Fatal(name, err)
		}
		out[name] = line
	}
	return out
}

// BR-FIND-008: neither raising nor any decision changes a record, a payment, an
// asset or a person.
func TestFindingsChangeNoRecord(t *testing.T) {
	x := detectionFixture(t)
	x.record(t, "150000", "184190000")
	x.record(t, "150000", "184190000")
	x.buy(t, "300000", "184690000")
	x.suspectReadings()
	x.receipt(t, "one receipt", "STORED", x.record(t, "300001", "184100000"))
	before := x.records(t)
	if len(before) < 100 || !strings.HasPrefix(before["org_fuelings"], "4 ") {
		t.Fatal("the comparison covers too little", len(before), before["org_fuelings"])
	}
	same := func(when string) {
		t.Helper()
		for name, line := range x.records(t) {
			if line != before[name] {
				t.Errorf("%s changed %s: %s, was %s", when, name, line, before[name])
			}
		}
	}
	x.detect(t)
	same("the detection")
	actions := []map[string]any{{"action": "TAKE"}, {"action": "RELEASE"}, {"action": "CONFIRM", "followup_action": "VOID"}, {"action": "EXPLAIN"}, {"action": "FALSE_POSITIVE"}, {"action": "DISMISS"}}
	listed := x.post(t, "/intelligence/findings/list", map[string]any{}, 200, "")["findings"].([]any)
	if len(listed) < 4 {
		t.Fatal(x.findings(t))
	}
	revision, next := 1, 0
	for _, fields := range actions {
		f := listed[next].(map[string]any)
		body := findingCommand(t, "", map[string]any{"finding_id": f["id"], "revision": revision, "reason": "Synthetic decision"})
		maps.Copy(body, fields)
		if fields["action"] == "CONFIRM" {
			ids := f["evidence"].(map[string]any)["fueling_ids"].([]any)
			body["followup_subject"] = "fueling:" + ids[0].(string)
		}
		x.post(t, "/intelligence/findings/decide", body, 200, "")
		same(fields["action"].(string))
		if revision++; fields["action"] != "TAKE" && fields["action"] != "RELEASE" {
			revision, next = 1, next+1
		}
	}
	x.post(t, "/intelligence/findings/decide", findingCommand(t, "REPROCESS", nil), 200, "")
	same("a new run")
}

// BR-FIND-011: a later run withdraws an undecided finding and only notes beside
// a decided one that its records no longer support it.
func TestDecidedFindingIsNotedWhenItsRecordsChange(t *testing.T) {
	x := detectionFixture(t)
	decided, kept, open := x.buy(t, "300000", "184690000"), x.buy(t, "300001", "184691000"), x.buy(t, "300002", "184692000")
	x.detect(t)
	for _, id := range []string{decided, kept} {
		x.post(t, "/intelligence/findings/decide", findingCommand(t, "CONFIRM", map[string]any{"finding_id": x.finding(t, "FT-003", "fueling:"+id)["id"], "revision": 1, "reason": "Synthetic wrong vehicle", "followup_action": "VOID"}), 200, "")
	}
	x.detect(t)
	if got := x.finding(t, "FT-003", "fueling:"+decided); got["unsupported_by_run_id"] != nil {
		t.Fatal("noted while the record supports it", got)
	}
	for _, id := range []string{decided, open} {
		x.post(t, "/fuelings/"+id+"/void", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 3, "reason": "Synthetic wrong vehicle", "fuel_entered_tank": false}, 200, "")
	}
	x.detect(t)
	last := x.text(t, `SELECT id::text FROM org_finding_runs WHERE org_id=$1 ORDER BY started_at DESC LIMIT 1`)
	got := x.finding(t, "FT-003", "fueling:"+decided)
	if got["state"] != "CONFIRMED" || got["revision"] != float64(2) || got["followup_action"] != "VOID" || got["unsupported_by_run_id"] != last {
		t.Fatal("decided", got, last)
	}
	if got := x.finding(t, "FT-003", "fueling:"+kept); got["state"] != "CONFIRMED" || got["unsupported_by_run_id"] != nil {
		t.Fatal("a decided one that its record still supports", got)
	}
	if got := x.finding(t, "FT-003", "fueling:"+open); got["state"] != "SUPERSEDED" || got["superseded_by_run_id"] != last || got["unsupported_by_run_id"] != nil {
		t.Fatal("undecided", got)
	}
	// A later run keeps the first note.
	x.buy(t, "20000", "184693000")
	x.detect(t)
	if got := x.finding(t, "FT-003", "fueling:"+decided); got["unsupported_by_run_id"] != last {
		t.Fatal("noted again", got)
	}
}

// BR-KPI-016: the company chooses how many closed intervals make a full sample;
// the overview labels a smaller one and the detection compares with none.
func TestMinimumSampleIsChosenByTheCompany(t *testing.T) {
	x := detectionFixture(t)
	x.buy(t, "20000", "184200000")
	for i := 1; i <= 3; i++ {
		x.buy(t, fmt.Sprint(20000+i), fmt.Sprint(184200000+i*100000))
	}
	small := func() bool {
		t.Helper()
		for _, v := range x.post(t, "/intelligence/kpis/overview", map[string]any{"dimension": "ORG"}, 200, "")["overview"].(map[string]any)["values"].([]any) {
			if k := v.(map[string]any); k["indicator_id"] == "IND-003" {
				if k["status"] != "COMPUTED" || k["approved_count"] != float64(3) {
					t.Fatal(k)
				}
				return k["sample_small"].(bool)
			}
		}
		t.Fatal("IND-003")
		return false
	}
	settings := x.post(t, "/intelligence/settings/read", map[string]any{}, 200, "")["settings"].(map[string]any)
	if limit := settings["limits"].(map[string]any)["min_sample_intervals"].(map[string]any); settings["min_sample_intervals"] != float64(3) || limit["min"] != float64(2) || limit["max"] != float64(10) || small() {
		t.Fatal("three intervals at the initial minimum", settings)
	}
	save := func(minimum any, status int, code string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "duplicate_window_minutes": 30, "max_speed_kmh": 150, "tank_tolerance_percent": 5, "outlier_threshold_percent": 20,
			"doc_quantity_tolerance_percent": 1, "doc_date_tolerance_days": 1, "price_threshold_percent": 5, "price_min_diff_cents": 1000, "enabled_types": []string{"FT-004"}}
		if minimum != nil {
			body["min_sample_intervals"] = minimum
		}
		x.post(t, "/intelligence/settings/save", body, status, code)
	}
	save(1, 422, "VALIDATION_FAILED")
	save(11, 422, "VALIDATION_FAILED")
	save(4, 200, "")
	// An older client does not send it: the chosen number stays.
	save(nil, 200, "")
	if !small() {
		t.Fatal("three intervals are fewer than four")
	}
	heavy := x.buy(t, "60000", "184600000")
	x.detect(t)
	if got := x.findings(t); got != "" {
		t.Fatal("compared with a small sample", got)
	}
	save(3, 200, "")
	x.detect(t)
	if got := x.findings(t); got != "FT-004 interval:"+heavy+" OPEN" {
		t.Fatal("compared with three", got)
	}
}

// BR-FIND-011: the note says only that the analysis no longer finds the
// difference, which a changed limit does too, and it leaves when a later run
// finds the same difference again.
func TestNoteOfADecidedFindingFollowsTheAnalysis(t *testing.T) {
	x := detectionFixture(t)
	x.buy(t, "20000", "184200000")
	for i := 1; i <= 3; i++ {
		x.buy(t, fmt.Sprint(20000+i), fmt.Sprint(184200000+i*100000))
	}
	subject := "interval:" + x.buy(t, "28000", "184600000")
	x.detect(t)
	x.post(t, "/intelligence/findings/decide", findingCommand(t, "EXPLAIN", map[string]any{"finding_id": x.finding(t, "FT-004", subject)["id"], "revision": 1, "reason": "Synthetic heavy load"}), 200, "")
	limit := func(percent int) {
		t.Helper()
		x.post(t, "/intelligence/settings/save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "duplicate_window_minutes": 30, "max_speed_kmh": 150, "tank_tolerance_percent": 5, "outlier_threshold_percent": percent,
			"doc_quantity_tolerance_percent": 1, "doc_date_tolerance_days": 1, "price_threshold_percent": 5, "price_min_diff_cents": 1000, "enabled_types": []string{"FT-001", "FT-004"}}, 200, "")
		x.detect(t)
	}
	limit(50)
	if got := x.finding(t, "FT-004", subject); got["state"] != "EXPLAINED" || got["unsupported_by_run_id"] == nil {
		t.Fatal("the new limit no longer finds it", got)
	}
	limit(20)
	if got := x.finding(t, "FT-004", subject); got["state"] != "EXPLAINED" || got["revision"] != float64(2) || got["unsupported_by_run_id"] != nil {
		t.Fatal("found again", got)
	}
}
