//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/checklist"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/jackc/pgx/v5"
)

// reachList is one list that follows a structural grant and the way one of
// its records is opened alone.
type reachList struct {
	name, path, id, permission string
	filter                     map[string]any
	// open is the request about the one record. Where the only such route is
	// a command, a stale revision proves the permission and changes nothing.
	open func(id string) (string, map[string]any, int)
}

type reachMember struct {
	name, role, scope, target string
	who                       matrixPerson
}

// send is one company request without matrixCall's private state snapshots:
// this test makes thousands of them.
func (x heldCostState) send(t *testing.T, who matrixPerson, path string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.Header.Set("X-CSRF", who.csrf)
	r.AddCookie(who.cookie)
	w := httptest.NewRecorder()
	x.router.ServeHTTP(w, r)
	var result map[string]any
	if json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal("invalid response JSON", path, w.Code)
	}
	return w.Code, result
}

// listed follows every page of a list, one row per page, so the cursor is
// proved together with the reach.
func (x heldCostState) listed(t *testing.T, who matrixPerson, l reachList) (int, []string) {
	t.Helper()
	ids, cursor := []string{}, ""
	for page := 0; page < 40; page++ {
		body := map[string]any{"limit": 1}
		for k, v := range l.filter {
			body[k] = v
		}
		if cursor != "" {
			body["cursor"] = cursor
		}
		status, v := x.send(t, who, l.path, body)
		if status != 200 {
			if page > 0 {
				t.Fatal("a later page was refused", l.name, status, v)
			}
			return status, nil
		}
		items, ok := v["items"].([]any)
		if !ok {
			t.Fatal("list has no items field", l.name, v)
		}
		for _, item := range items {
			id, ok := item.(map[string]any)[l.id].(string)
			if !ok {
				t.Fatal("a listed row has no identifier", l.name, item)
			}
			ids = append(ids, id)
		}
		next, _ := v["next_cursor"].(string)
		if next == "" {
			slices.Sort(ids)
			return 200, ids
		}
		cursor = next
	}
	t.Fatal("list never ended", l.name)
	return 0, nil
}

// B-BR-EMP-700, BUC-EMP-372. One record of every kind is written by the real
// owners. Its stored unit, cost centre, asset and author team are then moved
// through the combinations below, and for every member each list must return
// exactly the records whose own route the same member may open.
func TestReachListsExactlyWhatEachRecordOpens(t *testing.T) {
	x := heldCostHTTP(t)
	legal, d := x.legalFixtureState, x.syncFixtureState
	org := x.scope.OrgID().String()
	base := "/v1/orgs/" + org
	fuelVehicle := x.vehicle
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

	// A finished and submitted trip, a late event held on it and an open trip.
	at := trips.declaredNow(t)
	first := trips.startOp(t, d, at, absentReading)
	accepted(first, protocol.Accepted)
	accepted(trips.finishOp(t, d, tripOf(first), at.Add(time.Hour), absentReading), protocol.Accepted)
	accepted(run.eventOp(t, d, tripOf(first), "NOTE", "Observação tardia", at.Add(2*time.Hour), nil), protocol.AcceptedForReview)
	accepted(trips.operation(t, d, tripapp.SubmitOperationType, tripOf(first), at.Add(90*time.Minute), map[string]any{}, func(raw, _ map[string]any) {
		raw["entity"] = map[string]any{"type": tripapp.ReviewEntityType, "id": tripOf(first), "expected_revision": 1}
	}), protocol.Accepted)
	accepted(trips.startOp(t, d, at.Add(2*time.Hour), absentReading), protocol.Accepted)
	accepted(run.reportOp(t, d, damagePayload(trips.vehicle.AssetID, nil), trips.declaredNow(t), nil), protocol.Accepted)
	template := run.template(t, checklist.Departure, organizationTarget())
	run.blockingRun(t, template)
	accepted(x.op(t, d, x.declaredNow(t), nil), protocol.Accepted)
	accepted(x.directOp(t, d, x.declaredNow(t), nil), protocol.Accepted)
	if _, _, _, err := storeMeterHeldReview(t, d, meterReviewStore(t, d), meterObservedCommand(t, fuelVehicle, lifecycleDBNow(t, legal).Add(-time.Second).Truncate(time.Microsecond), 7)); err != nil {
		t.Fatal("held reading", err)
	}
	from, to := lifecycleDBNow(t, legal).Add(time.Hour), lifecycleDBNow(t, legal).Add(3*time.Hour)
	if status, v := x.send(t, x.owner, base+"/missions/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "unit_id": x.unit, "asset_id": trips.vehicle.AssetID, "title": "Entrega sintética",
		"starts_at": from.Format(time.RFC3339), "ends_at": to.Format(time.RFC3339)}); status != 201 {
		t.Fatal("mission fixture", status, v)
	}

	// Two units, two cost centres and two teams of the company.
	norte, sul := x.unit, allocationUnit(t, legal, "SUL")
	centreA, centreB := allocationCentre(t, legal, "CC-A"), allocationCentre(t, legal, "CC-B")
	teams := teamStore(t, legal)
	teamA, teamB := structuralTeam(t, legal, teams, "Synthetic team A"), structuralTeam(t, legal, teams, "Synthetic team B")
	structuralLink(t, legal, teams, app.AddTeamEmployee, teamA, d.person.employee)

	// The author leaves, so a fueling and an expense reach the held queues.
	x.f.GrantLateIntake(t)
	if err := lateEndMembership(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	var ended time.Time
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT ended_at FROM org_memberships WHERE org_id=$1 AND id=$2`, org, d.source.MembershipID).Scan(&ended); err != nil {
		t.Fatal(err)
	}
	before := ended.UTC().Add(-time.Millisecond)
	acks, _, _ := lateHTTPBatch(t, x.signed, 200, x.op(t, d, before, tank("", "184330000")), x.directOp(t, d, before, nil))
	for _, ack := range acks {
		if ack.Result() != protocol.AcceptedForReview {
			t.Fatal("held cost fixture", ack.Result(), ack.Code())
		}
	}

	read := func(prefix, suffix string) func(string) (string, map[string]any, int) {
		return func(id string) (string, map[string]any, int) {
			return base + prefix + id + suffix, map[string]any{}, 200
		}
	}
	lists := []reachList{
		{name: "assets", path: base + "/fleet/assets/list", id: "id", permission: "fleet.asset.read", open: read("/fleet/assets/", "/read")},
		{name: "held readings", path: base + "/sync/reviews/meter-readings/list", id: "review_item_id", permission: "meter.reading.correct", open: read("/sync/reviews/meter-readings/", "/read")},
		{name: "held trips", path: base + "/sync/reviews/trips/list", id: "review_item_id", permission: "trip.trip.review", open: read("/sync/reviews/trips/", "/read")},
		{name: "held fuelings", path: base + "/sync/reviews/fuelings/list", id: "review_item_id", permission: "fuel.fueling.review", open: read("/sync/reviews/fuelings/", "/read")},
		{name: "held expenses", path: base + "/sync/reviews/expenses/list", id: "review_item_id", permission: "exp.expense.review", open: read("/sync/reviews/expenses/", "/read")},
		{name: "trips", path: base + "/trips/list", id: "trip_id", permission: "trip.trip.read", open: read("/trips/", "/read")},
		{name: "trip reviews", path: base + "/trips/review/list", id: "trip_id", permission: "trip.trip.review", open: read("/trips/", "/review/read")},
		{name: "fueling reviews", path: base + "/fuelings/review/list", id: "fueling_id", permission: "fuel.fueling.review", open: read("/fuelings/", "/review/read")},
		{name: "expense reviews", path: base + "/expenses/review/list", id: "expense_id", permission: "exp.expense.review", open: read("/expenses/", "/review/read")},
		{name: "missions", path: base + "/missions/list", id: "mission_id", permission: "trip.mission.manage", open: read("/missions/", "/read")},
		{name: "reports", path: base + "/incidents/reports/list", id: "report_id", permission: "check.incident.manage", open: read("/incidents/reports/", "/read")},
		{name: "open trips", path: base + "/trips/open/list", id: "trip_id", permission: "trip.trip.close_for_other", open: func(id string) (string, map[string]any, int) {
			return base + "/trips/" + id + "/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 99, "reason": "Synthetic stale closure", "missing_reading_reason": "Synthetic"}, 409
		}},
		{name: "checklist runs", path: base + "/checklists/runs/list", id: "run_id", permission: "check.incident.manage", open: func(id string) (string, map[string]any, int) {
			return base + "/checklists/runs/" + id + "/release", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 2, "reason": "Synthetic stale release"}, 409
		}},
	}

	member := func(name, role, scope, target string) reachMember {
		t.Helper()
		m := reachMember{name: name, role: role, scope: scope, target: target, who: matrixNewPerson(t, x.deviceFixtureState, x.router)}
		matrixAssign(t, x.deviceFixtureState, m.who, "", "", "NONE")
		if scope == "SELF" {
			m.target = m.who.member
		}
		if role != "" {
			if err := unitSchemaExec(t, legal, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,$4,$5,$6,clock_timestamp(),$7,'Synthetic reach')`,
				org, onboardingID(t), m.who.member, role, scope, m.target, legal.member); err != nil {
				t.Fatal(name, err)
			}
		}
		return m
	}
	whole := member("whole company", "ADMIN", "ORG", org)
	partial := []reachMember{
		member("unit Norte", "ADMIN", "UNIT", norte), member("unit Sul", "ADMIN", "UNIT", sul),
		member("centre A", "ADMIN", "COST_CENTRE", centreA), member("centre B", "ADMIN", "COST_CENTRE", centreB),
		member("trip vehicle", "ADMIN", "ASSET", trips.vehicle.AssetID), member("fuel vehicle", "ADMIN", "ASSET", fuelVehicle.AssetID),
		member("team A", "ADMIN", "TEAM", teamA), member("team B", "ADMIN", "TEAM", teamB),
	}
	// Two grants of one member add up.
	both := member("unit Sul and centre A", "ADMIN", "UNIT", sul)
	if err := unitSchemaExec(t, legal, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'ADMIN','COST_CENTRE',$4,clock_timestamp(),$5,'Synthetic second reach')`,
		org, onboardingID(t), both.who.member, centreA, legal.member); err != nil {
		t.Fatal(err)
	}
	partial = append(partial, both)

	all := map[string][]string{}
	for _, l := range lists {
		status, ids := x.listed(t, whole.who, l)
		if status != 200 || len(ids) == 0 {
			t.Fatal("the fixture has no record for a list", l.name, status, ids)
		}
		all[l.name] = ids
	}

	// place rewrites the stored facts of every record. The owners write them
	// once and their guards refuse a change, so only this test may, with the
	// triggers of its own transaction off.
	place := func(unit, centre any, team string, linked bool) {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
				return err
			}
			for _, table := range []string{"org_trips", "org_fuelings", "org_expenses", "org_incident_reports", "org_checklist_runs"} {
				if _, err := tx.Exec(t.Context(), `UPDATE `+table+` SET unit_id=$2,cost_centre_id=$3 WHERE org_id=$1`, org, unit, centre); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			if _, err := tx.Exec(t.Context(), `UPDATE org_meter_held_readings SET unit_id=$2 WHERE org_id=$1`, org, unit); err != nil {
				return err
			}
			if unit != nil {
				if _, err := tx.Exec(t.Context(), `UPDATE org_trip_missions SET unit_id=$2 WHERE org_id=$1`, org, unit); err != nil {
					return err
				}
				if _, err := tx.Exec(t.Context(), `UPDATE org_asset_unit_periods SET unit_id=$2 WHERE org_id=$1`, org, unit); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(t.Context(), `DELETE FROM org_asset_cost_centre_periods WHERE org_id=$1`, org); err != nil {
				return err
			}
			if centre != nil {
				if _, err := tx.Exec(t.Context(), `INSERT INTO org_asset_cost_centre_periods(org_id,asset_id,cost_centre_id,valid_from) SELECT org_id,asset_id,$2,min(valid_from) FROM org_asset_unit_periods WHERE org_id=$1 GROUP BY org_id,asset_id`, org, centre); err != nil {
					return err
				}
			}
			// The author is in the team over the whole day, or only until the
			// first receipt: a half-open period never covers its own end.
			until := any(nil)
			if !linked {
				if err := tx.QueryRow(t.Context(), `SELECT min(received_at) FROM org_sync_acknowledgements WHERE org_id=$1`, org).Scan(&until); err != nil {
					return err
				}
			}
			_, err := tx.Exec(t.Context(), `UPDATE org_team_links SET team_id=$2,source_membership_id=NULL,source_membership_revision=NULL,source_employee_revision=NULL,started_at=clock_timestamp()-interval '1 day',ended_at=$3::timestamptz,
 end_reason=CASE WHEN $3::timestamptz IS NULL THEN '' ELSE 'REMOVED' END,closed_operation_id=CASE WHEN $3::timestamptz IS NULL THEN NULL ELSE created_operation_id END WHERE org_id=$1 AND employee_id=$4`, org, team, until, d.person.employee)
			return err
		})
		if err != nil {
			t.Fatal("placing the records", err)
		}
	}

	seen, hidden := map[string]int{}, map[string]int{}
	for _, c := range []struct {
		name         string
		unit, centre any
		team         string
		linked       bool
	}{
		{"Norte, centre A, team A", norte, centreA, teamA, true},
		{"Sul, centre B, team B", sul, centreB, teamB, true},
		{"Norte, no centre, no team", norte, nil, teamA, false},
		{"Sul, centre A, team A", sul, centreA, teamA, true},
		{"no unit, no centre, team B", nil, nil, teamB, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			place(c.unit, c.centre, c.team, c.linked)
			for _, l := range lists {
				if status, ids := x.listed(t, whole.who, l); status != 200 || !slices.Equal(ids, all[l.name]) {
					t.Fatal("the organization list depends on a place", l.name, status, ids)
				}
				for _, m := range partial {
					status, ids := x.listed(t, m.who, l)
					if status != 200 {
						t.Fatal("a structural grant does not open the list", l.name, m.name, status)
					}
					opened := []string{}
					for _, id := range all[l.name] {
						path, body, want := l.open(id)
						status, v := x.send(t, m.who, path, body)
						switch status {
						case want:
							opened = append(opened, id)
						case 403:
						default:
							t.Fatal("unexpected answer about one record", l.name, m.name, status, v)
						}
					}
					if !slices.Equal(ids, opened) {
						t.Errorf("%s of %s: listed %v, may open %v", l.name, m.name, ids, opened)
					}
					seen[l.name] += len(ids)
					hidden[l.name] += len(all[l.name]) - len(ids)
				}
			}
		})
	}
	for _, l := range lists {
		if seen[l.name] == 0 || hidden[l.name] == 0 {
			t.Error("the combinations never separated the rows", l.name, seen[l.name], hidden[l.name])
		}
	}

	// Own records, another role, no role and another company open no list.
	refused := []reachMember{member("own records", "ADMIN", "SELF", ""), member("driver of Norte", "DRIVER", "UNIT", norte), member("no role", "", "", "")}
	for _, m := range refused {
		for _, l := range lists {
			if m.role == "DRIVER" && l.permission == "fleet.asset.read" {
				continue
			}
			status, v := x.send(t, m.who, l.path, map[string]any{"limit": 1})
			if status != 403 || !strings.Contains(fmt.Sprint(v), l.permission) {
				t.Error("a list opened without reach", l.name, m.name, status, v)
			}
		}
	}
	for _, l := range lists {
		if status, _ := x.send(t, partial[0].who, strings.Replace(l.path, org, onboardingID(t), 1), map[string]any{"limit": 1}); status != 404 {
			t.Error("another company answered", l.name, status)
		}
	}

	// B-BR-EMP-702: a search answers inside the reach only, and its text is
	// never a pattern.
	place(norte, centreA, teamA, true)
	rename := func(asset, name, number string) {
		t.Helper()
		err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role=replica`); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), `UPDATE org_assets SET name=$3,fleet_number=$4::text,fleet_key=upper(regexp_replace($4::text,'[ -]','','g')) WHERE org_id=$1 AND id=$2`, org, asset, name, number)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	rename(trips.vehicle.AssetID, "Caminhão da Produção", "CAM-01 A")
	rename(fuelVehicle.AssetID, "Caminhonete 100%", "PICK-02")
	search := func(m reachMember, text string) []string {
		t.Helper()
		l := lists[0]
		l.filter = map[string]any{"search": text}
		status, ids := x.listed(t, m.who, l)
		if status != 200 {
			t.Fatal("search", m.name, text, status)
		}
		return ids
	}
	tripID, fuelID := trips.vehicle.AssetID, fuelVehicle.AssetID
	for _, tc := range []struct {
		member reachMember
		text   string
		want   []string
	}{
		{whole, "caminh", []string{tripID, fuelID}}, {whole, "PRODUCAO", []string{tripID}}, {whole, "produção", []string{tripID}}, {whole, "cam01a", []string{tripID}}, {whole, "k-0", []string{fuelID}},
		{whole, "100%", []string{fuelID}}, {whole, "%", []string{fuelID}}, {whole, "_", nil}, {whole, "inexistente", nil}, {whole, " ", all["assets"]},
		{partial[4], "caminh", []string{tripID}}, {partial[4], "pick-02", nil}, {partial[1], "caminh", nil},
	} {
		want := slices.Sorted(slices.Values(tc.want))
		if got := search(tc.member, tc.text); !slices.Equal(got, want) {
			t.Errorf("search %q of %s: %v, want %v", tc.text, tc.member.name, got, want)
		}
	}
	// A cursor belongs to the search that produced it.
	if status, v := x.send(t, whole.who, lists[0].path, map[string]any{"limit": 1, "search": "caminh"}); status != 200 || v["next_cursor"] == "" {
		t.Error("first search page", status, v)
	} else if status, _ = x.send(t, whole.who, lists[0].path, map[string]any{"limit": 1, "search": "pick", "cursor": v["next_cursor"]}); status != 400 {
		t.Error("a cursor crossed two searches", status)
	}
	if status, _ := x.send(t, whole.who, lists[0].path, map[string]any{"limit": 1, "search": strings.Repeat("a", 81)}); status != 400 {
		t.Error("an oversized search was accepted", status)
	}

	// The panel's hints: whole and partial permissions never mix, and a
	// partial member cannot create or read organization-wide figures.
	context := func(m reachMember) (whole, part []any) {
		t.Helper()
		status, v := x.send(t, m.who, "/v1/org-access/contexts/read", map[string]any{"organization_id": org, "membership_id": m.who.member})
		if status != 200 {
			t.Fatal("context", m.name, status, v)
		}
		return v["permissions"].([]any), v["scoped_permissions"].([]any)
	}
	if w, p := context(whole); !slices.Contains(w, any("fleet.asset.manage")) || len(p) != 0 {
		t.Error("the whole-company context", w, p)
	}
	if w, p := context(partial[0]); len(w) != 0 || !slices.Contains(p, any("fleet.asset.read")) || !slices.Contains(p, any("trip.trip.read")) || !slices.Contains(p, any("trip.trip.review")) || !slices.Contains(p, any("auth.delegation.manage")) || len(p) != 13 {
		t.Error("the partial context", w, p)
	}
	if w, p := context(refused[0]); slices.Contains(w, any("exp.expense.review")) || slices.Contains(w, any("trip.trip.review")) || len(p) != 0 {
		t.Error("an own-records context", w, p)
	}

	// A grant that ends closes the lists at once.
	if err := unitSchemaExec(t, legal, `UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=$1 AND membership_id=$2 AND ended_at IS NULL`, org, partial[0].who.member); err != nil {
		t.Fatal(err)
	}
	for _, l := range lists {
		if status, _ := x.send(t, partial[0].who, l.path, map[string]any{"limit": 1}); status != 403 {
			t.Error("an ended grant still opens a list", l.name, status)
		}
	}
}
