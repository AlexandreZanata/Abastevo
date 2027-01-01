//go:build integration

package adapters_test

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	maintpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	trippg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/adapters"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// BUC-EMP-373, B-BR-EMP-703..708. One driver sends three trips over the signed
// route; the company lists them, opens one with its timeline and finds its
// costs, without any place or typed text of the driver.
func TestTripRecordsThroughComposedCompanyHTTP(t *testing.T) {
	x := heldCostHTTP(t)
	d := x.syncFixtureState
	org := x.scope.OrgID().String()
	base := "/v1/orgs/" + org
	trips := tripFixtureOn(t, x.selfIntakeState)
	x.vehicle = trips.vehicle
	events := incidentFixtureOn(t, eventFixtureOn(t, trips))
	send := func(op protocol.Operation, want string) protocol.Operation {
		t.Helper()
		if ack := x.signed.dispatch(t, op, 200); ack.Result() != want {
			t.Fatal("fixture operation", op.Snapshot().Type, ack.Result(), ack.Code())
		}
		return op
	}
	command := func(kind, trip string, revision int, at time.Time, payload map[string]any) protocol.Operation {
		t.Helper()
		entity := tripapp.EntityType
		if kind == tripapp.SubmitOperationType {
			entity = tripapp.ReviewEntityType
		}
		return trips.operation(t, d, kind, trip, at, payload, func(raw, _ map[string]any) {
			raw["entity"] = map[string]any{"type": entity, "id": trip, "expected_revision": revision}
		})
	}
	const secret = "Doca 7 do Posto Sintético"
	at := trips.declaredNow(t)
	minute := func(n int) time.Time { return at.Add(time.Duration(n) * time.Minute) }
	trip := tripOf(send(trips.startOp(t, d, at, nil), protocol.Accepted))
	send(events.eventOp(t, d, trip, "STOP", secret, minute(20), nil), protocol.Accepted)
	send(events.eventOp(t, d, trip, "NOTE", secret, minute(21), nil), protocol.Accepted)
	send(events.eventOp(t, d, trip, "DEPARTURE", nil, minute(25), nil), protocol.Accepted)
	send(command("trip.pause", trip, 1, minute(30), map[string]any{"reason": secret}), protocol.Accepted)
	send(command("trip.resume", trip, 2, minute(40), map[string]any{"reason": nil}), protocol.Accepted)
	send(events.reportOp(t, d, damagePayload(x.vehicle.AssetID, trip), trips.declaredNow(t), nil), protocol.Accepted)
	fueling := send(x.op(t, d, x.declaredNow(t), tank(trip, "184330000")), protocol.Accepted).Snapshot().Entity.ID
	linked := func(e, _ map[string]any) {
		e["soft_references"] = []any{map[string]any{"type": "trip", "id": trip}}
	}
	toll := send(x.directOp(t, d, x.declaredNow(t), linked), protocol.Accepted).Snapshot().Entity.ID
	loose := send(x.directOp(t, d, x.declaredNow(t), nil), protocol.Accepted).Snapshot().Entity.ID
	send(trips.finishOp(t, d, trip, minute(60), nil), protocol.Accepted)
	send(command(tripapp.SubmitOperationType, trip, 1, minute(61), map[string]any{}), protocol.Accepted)
	send(events.eventOp(t, d, trip, "NOTE", secret, minute(90), nil), protocol.AcceptedForReview)
	cancelled := tripOf(send(trips.startOp(t, d, minute(120), absentReading), protocol.Accepted))
	send(command("trip.cancel", cancelled, 1, minute(121), map[string]any{"reason": "Saída por engano"}), protocol.Accepted)
	open := tripOf(send(trips.startOp(t, d, minute(180), absentReading), protocol.Accepted))

	person := func(role, scope string) matrixPerson {
		t.Helper()
		p := matrixNewPerson(t, x.deviceFixtureState, x.router)
		matrixAssign(t, x.deviceFixtureState, p, role, scope, "ACTIVE")
		return p
	}
	reader, driver, colleague, auditor := person("SUPERVISOR", "ORG"), person("DRIVER", "ORG"), person("FINANCE", "ORG"), person("AUDITOR", "ORG")
	call := func(who matrixPerson, path string, body any, want int, code, key string) map[string]any {
		t.Helper()
		return matrixCall(t, x.deviceFixtureState, x.router, who, base+path, body, want, code, key, nil)
	}
	const list = "/trips/list"
	ids := func(who matrixPerson, body map[string]any) []string {
		t.Helper()
		out := []string{}
		for _, item := range call(who, list, body, 200, "", "")["items"].([]any) {
			out = append(out, item.(map[string]any)["trip_id"].(string))
		}
		return out
	}

	// Every trip, latest start first, with three states that are never mixed.
	page := call(colleague, list, map[string]any{"limit": 20}, 200, "", "")
	items := page["items"].([]any)
	if len(items) != 3 || page["next_cursor"] != "" {
		t.Fatal("trip list", page)
	}
	for i, want := range []map[string]any{
		{"trip_id": open, "operational_state": "IN_PROGRESS", "review_state": "DRAFT", "held_records": 0.0, "ended_by": nil, "ended_at": nil},
		{"trip_id": cancelled, "operational_state": "CANCELLED", "review_state": "DRAFT", "held_records": 0.0, "ended_by": "CANCELLATION"},
		{"trip_id": trip, "operational_state": "COMPLETED", "review_state": "SUBMITTED", "held_records": 1.0, "ended_by": "FINISH", "asset_id": x.vehicle.AssetID, "responsible_membership_id": d.source.MembershipID},
	} {
		for k, v := range want {
			if got := items[i].(map[string]any)[k]; got != v {
				t.Error("row", i, k, got, v)
			}
		}
	}
	day := items[2].(map[string]any)["reporting_day"].(string)
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	yesterday, later := parsed.AddDate(0, 0, -1).Format(time.DateOnly), parsed.AddDate(0, 0, 3).Format(time.DateOnly)
	for _, tc := range []struct {
		name   string
		filter map[string]any
		want   []string
	}{
		{"completed", map[string]any{"operational_state": "COMPLETED"}, []string{trip}},
		{"open", map[string]any{"operational_state": "IN_PROGRESS"}, []string{open}},
		{"never submitted", map[string]any{"review_state": "DRAFT"}, []string{open, cancelled}},
		{"submitted", map[string]any{"review_state": "SUBMITTED"}, []string{trip}},
		{"approved", map[string]any{"review_state": "APPROVED"}, []string{}},
		{"two states", map[string]any{"operational_state": "CANCELLED", "review_state": "DRAFT"}, []string{cancelled}},
		{"whole period", map[string]any{"from_day": day, "to_day": later}, []string{open, cancelled, trip}},
		{"before", map[string]any{"to_day": yesterday}, []string{}},
		{"after", map[string]any{"from_day": later}, []string{}},
		{"unknown vehicle", map[string]any{"search": "inexistente"}, []string{}},
		{"not a pattern", map[string]any{"search": "%"}, []string{}},
	} {
		if got := ids(colleague, tc.filter); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// The search reaches the vehicle and the responsible person.
	namedEmployee(t, x.legalFixtureState, d.person.employee, "João Sintético")
	var vehicle string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT name FROM org_assets WHERE org_id=$1 AND id=$2`, org, x.vehicle.AssetID).Scan(&vehicle); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"JOAO", "joão sint", strings.ToUpper(vehicle)} {
		if got := ids(colleague, map[string]any{"search": text}); len(got) != 3 {
			t.Error("search", text, got)
		}
	}

	// A cursor belongs to the member and to every filter that produced it.
	var walked []string
	cursor := ""
	for range 3 {
		body := map[string]any{"limit": 1}
		if cursor != "" {
			body["cursor"] = cursor
		}
		v := call(colleague, list, body, 200, "", "")
		walked = append(walked, v["items"].([]any)[0].(map[string]any)["trip_id"].(string))
		cursor, _ = v["next_cursor"].(string)
	}
	if !slices.Equal(walked, []string{open, cancelled, trip}) || cursor != "" {
		t.Fatal("pages", walked, cursor)
	}
	first := call(colleague, list, map[string]any{"limit": 1}, 200, "", "")["next_cursor"].(string)
	for name, body := range map[string]map[string]any{
		"another state":     {"limit": 1, "cursor": first, "operational_state": "COMPLETED"},
		"another review":    {"limit": 1, "cursor": first, "review_state": "DRAFT"},
		"another period":    {"limit": 1, "cursor": first, "from_day": day},
		"another search":    {"limit": 1, "cursor": first, "search": "a"},
		"another size":      {"limit": 2, "cursor": first},
		"changed cursor":    {"limit": 1, "cursor": first[:len(first)-2] + "xx"},
		"unknown state":     {"operational_state": "PLANNED"},
		"unknown review":    {"review_state": "LATE"},
		"impossible day":    {"from_day": "2026-02-30"},
		"inverted period":   {"from_day": later, "to_day": day},
		"oversized search":  {"search": strings.Repeat("a", 81)},
		"unknown field":     {"unit_id": onboardingID(t)},
		"null":              {"search": nil},
		"oversized page":    {"limit": 101},
		"control character": {"search": "a\nb"},
	} {
		t.Run(name, func(t *testing.T) { call(colleague, list, body, 400, "MALFORMED", "") })
	}
	call(reader, list, map[string]any{"limit": 1, "cursor": first}, 400, "MALFORMED", "")

	// One trip: the readings in use, the review entries and every fact in order.
	view := call(reader, "/trips/"+trip+"/read", map[string]any{}, 200, "", "")
	facts := []string{}
	for _, f := range view["timeline"].([]any) {
		facts = append(facts, f.(map[string]any)["fact_type"].(string))
	}
	if want := []string{"START", "DAMAGE", "STOP", "NOTE", "DEPARTURE", "PAUSE", "RESUME", "FINISH"}; !slices.Equal(facts, want) || view["timeline_truncated"] != false {
		t.Error("timeline", facts)
	}
	start, final := view["start_reading"].(map[string]any), view["final_reading"].(map[string]any)
	if start["value"] != "184320000" || start["kind"] != "ODOMETER" || start["corrected"] != false || final["value"] != "184610000" || view["held_records"] != 1.0 || view["review_state"] != "SUBMITTED" ||
		view["operational_state"] != "COMPLETED" || view["usage"].(map[string]any)["distance"] != "290000" || view["effective_revision"] != 0.0 || len(view["history"].([]any)) != 1 || view["closure"] != nil || len(view["handovers"].([]any)) != 0 {
		t.Error("trip read", view)
	}
	raw, err := json.Marshal([]any{page, view})
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{secret, "Lanterna", "latitude", "longitude", "\"text\"", "run_clock", "description", "centavos", "device_offset"} {
		if strings.Contains(string(raw), private) {
			t.Error("the trip reads expose", private)
		}
	}
	ended := call(reader, "/trips/"+cancelled+"/read", map[string]any{}, 200, "", "")
	if last := ended["timeline"].([]any); ended["ended_by"] != "CANCELLATION" || last[len(last)-1].(map[string]any)["reason"] != "Saída por engano" || ended["final_reading"] != nil ||
		ended["start_reading"].(map[string]any)["value"] != nil || ended["start_reading"].(map[string]any)["missing_reason"] == nil {
		t.Error("cancelled trip", ended)
	}

	// The costs of the trip keep their own permission and projection.
	costs := func(who matrixPerson, path, id string, body map[string]any) []string {
		t.Helper()
		out := []string{}
		for _, item := range call(who, path, body, 200, "", "")["items"].([]any) {
			out = append(out, item.(map[string]any)[id].(string))
		}
		slices.Sort(out)
		return out
	}
	const spends, fuels = "/expenses/review/list", "/fuelings/review/list"
	if got := costs(colleague, spends, "expense_id", map[string]any{"history": true, "trip_id": trip}); !slices.Equal(got, []string{toll}) {
		t.Error("expenses of the trip", got)
	}
	if got := costs(colleague, fuels, "fueling_id", map[string]any{"history": true, "trip_id": trip}); !slices.Equal(got, []string{fueling}) {
		t.Error("fuelings of the trip", got)
	}
	// BR-FUEL-038. The sum of approved purchases is independent of consumption.
	purchases := func(quantity, paid string) {
		t.Helper()
		got := call(colleague, fuels, map[string]any{"limit": 1, "history": true, "trip_id": trip}, 200, "", "")["trip_purchases"]
		items, ok := got.([]any)
		if !ok || quantity == "" && len(items) != 0 {
			t.Fatalf("purchases %v", got)
		}
		if quantity == "" {
			return
		}
		if len(items) != 1 {
			t.Fatalf("purchase groups %v", got)
		}
		group := items[0].(map[string]any)
		if group["product"] != "DIESEL_S10" || group["unit"] != "L" || group["quantity"] != quantity || group["paid_centavos"] != paid || group["count"] != float64(1) {
			t.Errorf("trip total %v, expected %s and %s", group, quantity, paid)
		}
	}
	purchases("", "")
	if _, exposed := call(colleague, fuels, map[string]any{"history": true}, 200, "", "")["trip_purchases"]; exposed {
		t.Fatal("trip figures in a general review queue")
	}
	// B-BR-EMP-761: an amended fueling stays one cost of the trip, with the
	// version in effect.
	{
		approver, path := person("OWNER", "ORG"), "/fuelings/"+fueling
		for i, decision := range []string{"OPEN", "APPROVE"} {
			call(approver, path+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": i + 1, "decision": decision}, 200, "", "")
		}
		paid := func(want string) {
			t.Helper()
			items := call(colleague, fuels, map[string]any{"history": true, "trip_id": trip}, 200, "", "")["items"].([]any)
			if len(items) != 1 || items[0].(map[string]any)["paid_centavos"] != want {
				t.Error("fueling cost of the trip", items, want)
			}
		}
		paid("29520")
		purchases("48000", "29520")
		change := call(colleague, path+"/amendments/propose", proposal(t, 3, "40000", "24600"), 200, "", "")["amendment_id"]
		paid("29520")
		purchases("48000", "29520")
		call(approver, path+"/amendments/decide", verdict(t, "APPROVE", 3, change), 200, "", "")
		paid("24600")
		purchases("40000", "24600")
	}
	for _, other := range []string{open, onboardingID(t)} {
		if a, b := costs(colleague, spends, "expense_id", map[string]any{"history": true, "trip_id": other}), costs(colleague, fuels, "fueling_id", map[string]any{"history": true, "trip_id": other}); len(a)+len(b) != 0 {
			t.Error("costs of another trip", a, b)
		}
	}
	for _, path := range []string{spends, fuels} {
		key := map[string]string{spends: "exp.expense.review", fuels: "fuel.fueling.review"}[path]
		for _, p := range []matrixPerson{reader, auditor} {
			call(p, path, map[string]any{"trip_id": trip}, 403, "FORBIDDEN", key)
		}
		call(colleague, path, map[string]any{"trip_id": "x"}, 400, "MALFORMED", "")
	}

	// BUC-EMP-374, B-BR-EMP-708: decided expenses are told apart by state.
	decide := func(id, decision, reason string, revision int) {
		t.Helper()
		call(colleague, "/expenses/"+id+"/review/decide", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": revision, "decision": decision, "reason": reason}, 200, "", "")
	}
	decide(toll, "OPEN", "", 1)
	decide(toll, "APPROVE", "", 2)
	for state, want := range map[string][]string{"APPROVED": {toll}, "SUBMITTED": {loose}, "REJECTED": {}, "IN_REVIEW": {}} {
		if got := costs(colleague, spends, "expense_id", map[string]any{"state": state}); !slices.Equal(got, want) {
			t.Error("expenses", state, got, want)
		}
	}
	approved := call(colleague, spends, map[string]any{"state": "APPROVED"}, 200, "", "")["items"].([]any)[0].(map[string]any)
	if approved["company_centavos"] != "1250" || approved["state"] != "APPROVED" {
		t.Error("approved expense", approved)
	}
	stateCursor := call(colleague, spends, map[string]any{"history": true, "limit": 1}, 200, "", "")["next_cursor"].(string)
	call(colleague, spends, map[string]any{"history": true, "limit": 1, "state": "APPROVED", "cursor": stateCursor}, 400, "MALFORMED", "")
	call(colleague, spends, map[string]any{"history": true, "limit": 1, "trip_id": trip, "cursor": stateCursor}, 400, "MALFORMED", "")
	for _, body := range []map[string]any{{"state": "CANCELLED"}, {"state": "approved"}, {"state": 1}} {
		call(colleague, spends, body, 400, "MALFORMED", "")
	}
	for _, body := range []map[string]any{{"state": "RETURNED"}, {"trip_id": trip}} {
		call(colleague, "/expenses/mine/list", body, 400, "MALFORMED", "")
	}

	// Permission, reach and organization.
	for _, path := range []string{list, "/trips/" + trip + "/read"} {
		call(driver, path, map[string]any{}, 403, "FORBIDDEN", "trip.trip.read")
	}
	call(colleague, "/trips/"+onboardingID(t)+"/read", map[string]any{}, 404, "NOT_FOUND", "")
	call(colleague, "/trips/x/read", map[string]any{}, 404, "NOT_FOUND", "")
	call(colleague, "/trips/"+trip+"/read", map[string]any{"trip_id": trip}, 400, "MALFORMED", "")
	other := legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := other.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	fx := x.deviceFixtureState
	fx.legalFixtureState = other
	foreigner := matrixNewPerson(t, fx, x.router)
	matrixAssign(t, fx, foreigner, "OWNER", "ORG", "ACTIVE")
	foreign := "/v1/orgs/" + other.scope.OrgID().String()
	if v := matrixCall(t, fx, x.router, foreigner, foreign+list, map[string]any{}, 200, "", "", nil); len(v["items"].([]any)) != 0 {
		t.Error("another organization lists these trips", v)
	}
	matrixCall(t, fx, x.router, foreigner, foreign+"/trips/"+trip+"/read", map[string]any{}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, x.router, foreigner, base+list, map[string]any{}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, x.router, foreigner, base+"/trips/"+trip+"/read", map[string]any{}, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, x.router, foreigner, foreign+list, map[string]any{"limit": 1, "cursor": first}, 400, "MALFORMED", "", nil)

	// The auditor reads the trail and no trip (B-BR-EMP-865).
	for _, path := range []string{list, "/trips/" + trip + "/read"} {
		call(auditor, path, map[string]any{}, 403, "FORBIDDEN", "trip.trip.read")
	}
	// A role that ends closes both reads at once, and so does the membership.
	matrixAssign(t, x.deviceFixtureState, colleague, "FINANCE", "ORG", "NONE")
	for _, path := range []string{list, "/trips/" + trip + "/read"} {
		call(colleague, path, map[string]any{}, 403, "FORBIDDEN", "trip.trip.read")
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `UPDATE org_memberships SET state='ENDED',end_reason='OFFBOARDED',revision=revision+1 WHERE org_id=$1 AND id=$2`, org, reader.member); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{list, "/trips/" + trip + "/read"} {
		call(reader, path, map[string]any{}, 404, "NOT_FOUND", "")
	}

	tripListPlan(t, x, trip)
}

func namedEmployee(t *testing.T, fx legalFixtureState, employee, name string) {
	t.Helper()
	if err := unitSchemaExec(t, fx, `INSERT INTO org_employee_profiles(org_id,employee_id,display_name) VALUES($1,$2,$3) ON CONFLICT(org_id,employee_id) DO UPDATE SET display_name=EXCLUDED.display_name`, fx.scope.OrgID().String(), employee, name); err != nil {
		t.Fatal(err)
	}
}

// tripListPlan fills this and another company with trips and requires the
// first page to follow org_trips_start instead of reading them all (EDR-419).
func tripListPlan(t *testing.T, x heldCostState, trip string) {
	t.Helper()
	org := x.scope.OrgID().String()
	err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO org_trips SELECT (jsonb_populate_record(t,jsonb_build_object('org_id',o.id,'id',gen_random_uuid(),'operation_id',gen_random_uuid(),
  'occurred_at',t.occurred_at-n*interval '1 hour','reporting_day',t.reporting_day-n/24))).* FROM org_trips t,(VALUES($1::uuid),($3::uuid)) o(id),generate_series(1,4000) n WHERE (t.org_id,t.id)=($1,$2::uuid)`, org, trip, onboardingID(t))
		return err
	})
	if err != nil {
		t.Fatal("many trips", err)
	}
	if _, err := x.f.Admin.Exec(t.Context(), `ANALYZE org_trips`); err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile("../../../../db/queries/trip/list.sql.go")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(source), "const tripList = `")
	query, _, closed := strings.Cut(rest, "`")
	if !found || !closed {
		t.Fatal("the trip list query moved")
	}
	for name, filter := range map[string][]any{
		"first page": {"", "", "", "", "", "", "", 21},
		"old period": {"", "", "2000-01-01", time.Now().AddDate(0, 0, -90).Format(time.DateOnly), "", "", "", 21},
		"next page":  {"", "", "", "", "", "", trip, 21},
	} {
		var lines []string
		if err := database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			rows, err := tx.Query(t.Context(), "EXPLAIN (ANALYZE,COSTS OFF,TIMING OFF,SUMMARY OFF) "+query, append([]any{org, true, []string{}, []string{}, []string{}, []string{}}, filter...)...)
			if err != nil {
				return err
			}
			lines, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		}); err != nil {
			t.Fatal(name, err)
		}
		plan := strings.Join(lines, "\n")
		if !strings.Contains(plan, "org_trips_start") || strings.Contains(plan, "Seq Scan on org_trips") || strings.Contains(plan, "Sort Key: q.occurred_at") {
			t.Errorf("%s reads every trip:\n%s", name, plan)
		} else if name != "first page" && !regexp.MustCompile(`Index Cond: .*occurred_at`).MatchString(plan) {
			t.Errorf("%s starts at the newest trip:\n%s", name, plan)
		}
	}
}

// The handover and the closure are timeline facts of the company read, with
// the names of both people and the recorded reasons (B-BR-EMP-704).
func TestTripReadShowsHandoverAndClosure(t *testing.T) {
	x := tripHandoverFixture(t)
	x.attachmentGrants(t)
	from, to := x.assignedDriver(t), x.assignedDriver(t)
	if _, err := x.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON org_employee_profiles TO "+pgx.Identifier{x.f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	namedEmployee(t, x.legalFixtureState, from.person.employee, "Bruno Sintético")
	namedEmployee(t, x.legalFixtureState, to.person.employee, "João Sintético")
	start := x.startOp(t, from, x.declaredNow(t), nil)
	ack, err := x.process(t, from, start)
	x.eventState.tripState.accepted(t, start, ack, err, 1, 1)
	trip := tripOf(start)
	manager, reader := x.staff(t, "SUPERVISOR", "ORG", ""), x.staff(t, "FINANCE", "ORG", "")
	if _, _, err := x.handOver(x.scope, manager, trip, 1, to.person.member, "Troca de turno", onboardingID(t)); err != nil {
		t.Fatal(err)
	}
	closing, err := tripapp.NewCloseCommand(tripapp.CloseInput{OperationID: onboardingID(t), TripID: trip, ExpectedRevision: 2, Reason: closureReason, MissingReason: closureMissing})
	if err != nil {
		t.Fatal(err)
	}
	tripClosureGrant(t, x.f)
	if _, _, err := tripClosureStoreOf(t, x.legalFixtureState, x.f.Runtime).CloseTrip(t.Context(), x.scope, manager.actor, manager.member, closing); err != nil {
		t.Fatal(err)
	}
	records := &trippg.RecordsStore{Pool: x.f.Runtime, Reports: &maintpg.IncidentStore{}, Implements: trippg.StartImplements{Trips: x.store, Attachments: x.assets}, Authority: &orgpg.TripReviewAuthority{Memberships: x.legalFixtureState.store.Memberships, Roles: x.legalFixtureState.store.Roles, Capabilities: x.flags,
		Structure: &orgpg.ResourceStructure{Kind: orgpg.TripStructure, Pool: x.f.Runtime}}}
	view, err := records.ReadTrip(t.Context(), x.scope, reader.actor, reader.member, trip)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Handovers) != 1 || view.Handovers[0].FromName != "Bruno Sintético" || view.Handovers[0].ToName != "João Sintético" || view.Handovers[0].Reason != "Troca de turno" ||
		view.ResponsibleMembershipID != to.person.member || view.EndedBy != tripapp.EndClosure || view.Closure == nil || view.Final != nil || view.Revision != 3 {
		t.Fatalf("handover and closure: %+v %+v", view.Handovers, view.Closure)
	}
	facts := []string{}
	for _, f := range view.Timeline {
		facts = append(facts, f.Type+":"+f.Reason)
	}
	if want := []string{"START:", "HANDOVER:Troca de turno", "CLOSURE:" + closureReason}; !slices.Equal(facts, want) {
		t.Fatal("timeline", facts)
	}
	page, err := records.ListTrips(t.Context(), x.scope, reader.actor, reader.member, tripapp.TripFilter{Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].EndedBy != tripapp.EndClosure || page.Items[0].ResponsibleName != "João Sintético" {
		t.Fatal("list after the handover", page.Items, err)
	}
}
