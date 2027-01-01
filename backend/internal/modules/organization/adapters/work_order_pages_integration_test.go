//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

func TestWorkOrderHistoryStableFilteredPages(t *testing.T) {
	x, router, actor := budgetHTTP(t)
	org := x.scope.OrgID().String()
	path := "/v1/orgs/" + org + "/maintenance/work-orders/list"
	shop := onboardingID(t)
	matrixCall(t, x.deviceFixtureState, router, actor, "/v1/orgs/"+org+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": shop, "kinds": []string{"WORKSHOP"}, "name": "Synthetic workshop"}, 201, "", "", nil)
	insert := func(n int, description string) {
		if e := supplierAdminExec(t, x.f.Admin, org, `INSERT INTO org_work_orders(org_id,id,operation_id,asset_id,kind,description,state,requester_membership_id,supplier_id)
 SELECT $1,gen_random_uuid(),gen_random_uuid(),$2,'CORRECTIVE',$5,'REQUESTED',$3,$4 FROM generate_series(1,$6::int)`, org, x.vehicle.AssetID, x.legalFixtureState.member, shop, description, n); e != nil {
			t.Fatal(e)
		}
	}
	// The database stamps created_at, independent of the client's clock.
	insert(1, "First")
	insert(200, "Next")
	now := time.Now().UTC()
	past := matrixCall(t, x.deviceFixtureState, router, actor, path, map[string]any{"period_end": "2000-01-01"}, 200, "", "", nil)
	if len(past["work_orders"].([]any)) != 0 {
		t.Fatal("period filter ignored")
	}
	filters := map[string]any{"limit": 50, "state": "REQUESTED", "supplier_id": shop, "asset_id": x.vehicle.AssetID, "period_start": now.AddDate(0, 0, -2).Format(time.DateOnly), "period_end": now.AddDate(0, 0, 2).Format(time.DateOnly)}
	seen := map[string]bool{}
	oldest := ""
	for i := 0; i < 6; i++ {
		page := matrixCall(t, x.deviceFixtureState, router, actor, path, filters, 200, "", "", nil)
		rows := page["work_orders"].([]any)
		if len(rows) > 50 {
			t.Fatal("unbounded page")
		}
		for _, row := range rows {
			v := row.(map[string]any)
			id := v["id"].(string)
			if seen[id] || v["supplier_id"] != shop {
				t.Fatal("invalid or duplicated order")
			}
			seen[id] = true
			if len(seen) == 201 {
				oldest = id
				_, e := time.Parse(time.RFC3339Nano, v["created_at"].(string))
				if e != nil || v["description"] != "First" {
					t.Fatal("oldest order omitted")
				}
			}
		}
		cursor, _ := page["next_cursor"].(string)
		if cursor == "" {
			break
		}
		if i == 0 {
			insert(1, "Concurrent")
			matrixCall(t, x.deviceFixtureState, router, actor, path, map[string]any{"cursor": cursor, "state": "CLOSED"}, 400, "MALFORMED", "", nil)
			filters["cursor"], filters["work_order_id"] = cursor, onboardingID(t)
			matrixCall(t, x.deviceFixtureState, router, actor, path, filters, 400, "MALFORMED", "", nil)
			delete(filters, "work_order_id")
		}
		filters["cursor"] = cursor
	}
	if len(seen) != 201 {
		t.Fatalf("got %d distinct orders", len(seen))
	}
	exact := map[string]any{"work_order_id": oldest}
	page := matrixCall(t, x.deviceFixtureState, router, actor, path, exact, 200, "", "", nil)
	if rows := page["work_orders"].([]any); len(rows) != 1 || rows[0].(map[string]any)["id"] != oldest || page["next_cursor"] != nil {
		t.Fatal("exact confirmation did not return the original order")
	}
	for _, body := range []map[string]any{{"work_order_id": "invalid"}, {"work_order_id": oldest, "tyre_serial": ""}} {
		matrixCall(t, x.deviceFixtureState, router, actor, path, body, 400, "MALFORMED", "", nil)
	}
	for _, body := range []map[string]any{{"work_order_id": onboardingID(t)}, {"work_order_id": oldest, "state": "CLOSED"}} {
		if page := matrixCall(t, x.deviceFixtureState, router, actor, path, body, 200, "", "", nil); len(page["work_orders"].([]any)) != 0 {
			t.Fatal("exact filter bypassed the other restrictions")
		}
	}
	other := devicesFixtureOn(t, legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags))
	outsider := actor
	outsider.employee, outsider.member = teamDriver(t, other.legalFixtureState, actor.account)
	matrixAssign(t, other, outsider, "OWNER", "ORG", "ACTIVE")
	foreign := "/v1/orgs/" + other.scope.OrgID().String() + "/maintenance/work-orders/list"
	if result := matrixCall(t, x.deviceFixtureState, router, outsider, foreign, exact, 200, "", "", nil); len(result["work_orders"].([]any)) != 0 {
		t.Fatal("exact filter exposed another organization's order")
	}
}

func TestWorkshopComparisonBindsChosenScopeAndSurvivesRetry(t *testing.T) {
	x, router, actor := budgetHTTP(t)
	org := x.scope.OrgID().String()
	path := "/v1/orgs/" + org
	var offers []map[string]any
	for i := range 3 {
		shop := onboardingID(t)
		matrixCall(t, x.deviceFixtureState, router, actor, path+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": shop, "kinds": []string{"WORKSHOP"}, "name": "Synthetic workshop " + string(rune('A'+i))}, 201, "", "", nil)
		offers = append(offers, map[string]any{"supplier_id": shop, "parts": "Filter", "parts_cents": 2000 + i*500, "service": "Installation", "labor_cents": 3500, "valid_until": "2099-12-31", "warranty_days": 30 + i*30, "days": 3 - i})
	}
	saved := func(body map[string]any) map[string]any {
		return matrixCall(t, x.deviceFixtureState, router, actor, path+"/maintenance/work-orders/save", body, 200, "", "", nil)
	}
	result := saved(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic oil change", "kind": "CORRECTIVE"})["result"].(map[string]any)
	proposal := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "QUOTE", "work_order_id": result["work_order_id"], "revision": 1, "selected_quote_cents": 6500, "supplier_id": offers[2]["supplier_id"], "quote_valid_until": "2099-12-31", "comparison": map[string]any{"reason": "Longer warranty", "offers": offers}}
	saved(proposal)
	if saved(proposal)["replayed"] != true {
		t.Fatal("decision not replayed")
	}
	list := matrixCall(t, x.deviceFixtureState, router, actor, path+"/maintenance/work-orders/list", map[string]any{}, 200, "", "", nil)
	choice := list["work_orders"].([]any)[0].(map[string]any)["comparison"].(map[string]any)
	if choice["reason"] != "Longer warranty" || len(choice["offers"].([]any)) != 3 || choice["selected"] != offers[2]["supplier_id"] {
		t.Fatal("lost comparison")
	}
	replacement := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "QUOTE", "work_order_id": result["work_order_id"], "revision": 2, "selected_quote_cents": 5500, "supplier_id": offers[0]["supplier_id"], "quote_valid_until": "2099-12-31"}
	saved(replacement)
	for _, route := range []string{"list", "review/list"} {
		current := matrixCall(t, x.deviceFixtureState, router, actor, path+"/maintenance/work-orders/"+route, map[string]any{}, 200, "", "", nil)["work_orders"].([]any)[0].(map[string]any)
		if current["comparison"] != nil || current["supplier_id"] != offers[0]["supplier_id"] {
			t.Fatal("superseded quote comparison still displayed as current")
		}
	}
	if saved(proposal)["result"].(map[string]any)["comparison"].(map[string]any)["reason"] != "Longer warranty" {
		t.Fatal("historical decision was lost")
	}
}

func TestWorkshopOccurrenceRejectsStaleActiveRevisionAndRetiredIdentity(t *testing.T) {
	x, router, actor := budgetHTTP(t)
	path := "/v1/orgs/" + x.scope.OrgID().String() + "/maintenance/plans/"
	call := func(route string, request map[string]any) map[string]any {
		return matrixCall(t, x.deviceFixtureState, router, actor, path+route, request, 200, "", "", nil)
	}
	plan := call("save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "SAVE", "asset_id": x.vehicle.AssetID,
		"name": "Synthetic service", "time_interval_days": 30, "time_lead_days": 5, "baseline_day": daysAgo(40), "eval_day": daysAgo(40), "rebase_rule": "ACTUAL"})["result"].(map[string]any)
	current := func() map[string]any { return call("list", map[string]any{})["plans"].([]any)[0].(map[string]any) }
	row := current()
	// The state is the one of today, not of the day that the request sends.
	if row["occurrence_revision"] != float64(1) || row["occurrence_id"] != plan["occurrence_id"] || plan["state"] != "OVERDUE" || row["occurrence_state"] != "OVERDUE" {
		t.Fatal("missing occurrence basis")
	}
	action := func(kind string, revision int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": kind, "plan_id": plan["plan_id"], "eval_day": daysAgo(3), "occurrence_id": row["occurrence_id"], "revision": revision}
	}
	commands := []map[string]any{action("RECOMPUTE", 1), action("RECOMPUTE", 1)}
	status := func(body map[string]any) int {
		return matrixCallStatus(t, x.deviceFixtureState, router, actor, path+"save", body)
	}
	results := make(chan int, 2)
	for _, cmd := range commands {
		go func() { results <- status(cmd) }()
	}
	a, b := <-results, <-results
	if (a != 200 || b != 409) && (a != 409 || b != 200) {
		t.Fatalf("concurrent evaluation: %d %d", a, b)
	}
	done := action("COMPLETE_OCCURRENCE", 2)
	call("save", done)
	if call("save", done)["replayed"] != true {
		t.Fatal("completion receipt not replayed")
	}
	if status(action("COMPLETE_OCCURRENCE", 1)) != 409 || status(action("RECOMPUTE", 2)) != 409 {
		t.Fatal("old form touched the next occurrence")
	}
	next := current()
	if next["occurrence_revision"] != float64(1) || next["occurrence_id"] == row["occurrence_id"] {
		t.Fatal("next occurrence changed")
	}
	legacy := action("RECOMPUTE", 1)
	delete(legacy, "occurrence_id")
	delete(legacy, "revision")
	if result := call("save", legacy)["result"].(map[string]any); result["state"] != "UPCOMING" {
		t.Fatal("recomputation used the closed occurrence's calendar baseline")
	}
	fixed := call("save", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "SAVE", "asset_id": x.vehicle.AssetID,
		"name": "Synthetic fixed service", "time_interval_months": 1, "time_lead_days": 3, "baseline_day": "2028-01-31", "eval_day": "2028-02-10", "rebase_rule": "SCHEDULED"})["result"].(map[string]any)
	fixedRow := func() map[string]any {
		for _, v := range call("list", map[string]any{})["plans"].([]any) {
			if r := v.(map[string]any); r["id"] == fixed["plan_id"] {
				return r
			}
		}
		t.Fatal("missing fixed service")
		return nil
	}
	scheduled := fixedRow()
	if scheduled["due_day"] != "2028-02-29" {
		t.Fatal("month-end deadline drift")
	}
	complete := action("COMPLETE_OCCURRENCE", 1)
	complete["plan_id"], complete["occurrence_id"], complete["eval_day"] = fixed["plan_id"], scheduled["occurrence_id"], "2028-02-20"
	call("save", complete)
	scheduled = fixedRow()
	if scheduled["due_day"] != "2028-03-29" {
		t.Fatal("a fixed service schedule moved after early completion")
	}
	dismiss := action("SKIP_OCCURRENCE", 1)
	dismiss["plan_id"], dismiss["occurrence_id"], dismiss["eval_day"], dismiss["reason"] = fixed["plan_id"], scheduled["occurrence_id"], "2028-03-20", "Synthetic dismissal"
	call("save", dismiss)
	if fixedRow()["due_day"] != "2028-04-20" {
		t.Fatal("dismissal did not start a fresh interval")
	}
}

func TestTyreSingleSlotAndHistory(t *testing.T) {
	x, router, actor := budgetHTTP(t)
	path := "/v1/orgs/" + x.scope.OrgID().String() + "/maintenance/work-orders/"
	save := func(b map[string]any) map[string]any {
		return matrixCall(t, x.deviceFixtureState, router, actor, path+"save", b, 200, "", "", nil)
	}
	order := save(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic tyre", "kind": "CORRECTIVE"})["result"].(map[string]any)["work_order_id"]
	event := func(serial, kind, pos string) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "TYRE_EVENT", "tyre": map[string]any{"kind": kind, "cost_cents": 100}, "work_order_id": order, "asset_id": x.vehicle.AssetID, "position": pos, "serial_number": serial}
	}
	status := func(b map[string]any) int {
		return matrixCallStatus(t, x.deviceFixtureState, router, actor, path+"save", b)
	}
	read := func(serial string) map[string]any {
		return matrixCall(t, x.deviceFixtureState, router, actor, path+"list", map[string]any{"tyre_serial": serial}, 200, "", "", nil)["tyre"].(map[string]any)
	}
	if read("")["enabled"] != false || status(event("A", "INSTALL", "1")) != 409 {
		t.Fatal("off by default")
	}
	save(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "ENABLE_TYRES"})
	posts := []map[string]any{event("A", "INSTALL", "L1"), event("B", "INSTALL", " l1 ")}
	type result struct{ index, code int }
	ch := make(chan result, 2)
	for i, b := range posts {
		go func() { ch <- result{i, status(b)} }()
	}
	a, b := <-ch, <-ch
	if a.code != 200 {
		a, b = b, a
	}
	if a.code != 200 || b.code != 409 {
		t.Fatalf("installation race %+v %+v", a, b)
	}
	if save(posts[a.index])["replayed"] != true {
		t.Fatal("retry created a second movement")
	}
	serial := posts[a.index]["serial_number"].(string)
	h := read(serial)
	if h["distance_m"] != nil || len(h["events"].([]any)) != 1 {
		t.Fatalf("missing usage or duplicate event %+v", h)
	}
	for i, kind := range []string{"ROTATE", "REMOVE", "RETREAD", "INSTALL", "REMOVE", "SCRAP"} {
		pos := ""
		if kind == "ROTATE" || kind == "INSTALL" {
			pos = "L2"
		}
		req := event(serial, kind, pos)
		req["component_id"] = h["component_id"]
		req["revision"] = i + 1
		save(req)
		req["operation_id"] = onboardingID(t)
		if status(req) != 409 {
			t.Fatal("stale movement")
		}
	}
	h = read(serial)
	if h["state"] != "SCRAPPED" || len(h["events"].([]any)) != 7 || h["cost_cents"] != float64(700) {
		t.Fatalf("incomplete history %+v", h)
	}
}

func TestTyreLegacyReinstallationCannotBypassSlotOrRetirement(t *testing.T) {
	x, router, actor := budgetHTTP(t)
	path := "/v1/orgs/" + x.scope.OrgID().String() + "/maintenance/work-orders/save"
	save := func(body map[string]any) map[string]any {
		return matrixCall(t, x.deviceFixtureState, router, actor, path, body, 200, "", "", nil)
	}
	status := func(body map[string]any) int {
		return matrixCallStatus(t, x.deviceFixtureState, router, actor, path, body)
	}
	order := save(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "CREATE", "asset_id": x.vehicle.AssetID, "description": "Synthetic maintenance", "kind": "CORRECTIVE"})["result"].(map[string]any)["work_order_id"]
	install := func(serial, slot string) string {
		return save(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPONENT_SAVE", "component_kind": "TYRE",
			"work_order_id": order, "asset_id": x.vehicle.AssetID, "serial_number": serial, "position": slot})["result"].(map[string]any)["component_id"].(string)
	}
	change := func(id, state string, revision int) map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPONENT_SAVE", "component_id": id, "component_state": state, "revision": revision}
	}
	first := install("LEGACY-A", " d1 ")
	save(change(first, "REMOVED", 1))
	free := change(first, "INSTALLED", 2)
	save(free)
	save(change(first, "REMOVED", 3))
	second := install("LEGACY-B", "D1")
	occupied := change(first, "INSTALLED", 4)
	occupied["position"] = "D2" // Old clients cannot override the component's stored location.
	if got := status(occupied); got != 409 {
		t.Fatalf("legacy command double-booked the occupied slot: %d", got)
	}
	save(change(second, "SCRAPPED", 1))
	if status(change(second, "INSTALLED", 2)) != 409 || status(change(second, "REMOVED", 2)) != 409 {
		t.Fatal("scrapped legacy tyre was revived")
	}
	third := install("LEGACY-C", "D2")
	// Older clients stored the literal serial, including internal spaces.
	if err := supplierAdminExec(t, x.f.Admin, x.scope.OrgID().String(), `INSERT INTO org_fleet_components
	 (org_id,id,operation_id,asset_id,kind,serial_number,position,state,installed_at,work_order_id)
	 VALUES($1,gen_random_uuid(),gen_random_uuid(),$2,'TYRE',' pn  42 ','D3','INSTALLED',clock_timestamp(),$3)`,
		x.scope.OrgID().String(), x.vehicle.AssetID, order); err != nil {
		t.Fatal(err)
	}
	save(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "ENABLE_TYRES"})
	if got := status(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "TYRE_EVENT", "tyre": map[string]any{"kind": "INSTALL", "cost_cents": 100},
		"work_order_id": order, "asset_id": x.vehicle.AssetID, "position": "D4", "serial_number": "PN 42"}); got != 409 {
		t.Fatalf("same legacy serial reinstalled at a second position: %d", got)
	}
	if save(free)["replayed"] != true {
		t.Fatal("enabling tracking invalidated an existing receipt")
	}
	save(change(third, "REMOVED", 1))
	if status(change(third, "INSTALLED", 2)) != 409 {
		t.Fatal("legacy command installed a tyre after the new control was enabled")
	}
	save(map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "TYRE_EVENT", "tyre": map[string]any{"kind": "INSTALL", "cost_cents": 100},
		"work_order_id": order, "asset_id": x.vehicle.AssetID, "position": "D1", "serial_number": "MANAGED"})
	if status(change(first, "INSTALLED", 4)) != 409 {
		t.Fatal("legacy command double-booked a managed position")
	}
}

func TestMissionQualificationsScopedAcrossFullWindow(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	path := "/v1/orgs/" + x.scope.OrgID().String()
	driver := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, driver, "DRIVER", "SELF", "ACTIVE")
	call := func(route string, body map[string]any) map[string]any {
		return matrixCall(t, fx, router, owner, path+route, body, 200, "", "", nil)
	}
	create := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "asset_id": x.vehicle.AssetID, "unit_id": x.unit, "title": "Synthetic delivery", "starts_at": "2030-06-01T15:00:00Z", "ends_at": "2030-06-02T15:00:00Z"}
	mission := matrixCall(t, fx, router, owner, path+"/missions/create", create, 201, "", "", nil)["mission_id"].(string)
	assess := "/missions/" + mission + "/assignees/list"
	result := func() string {
		items := call(assess, map[string]any{"check_qualifications": true})["items"].([]any)
		for _, v := range items {
			row := v.(map[string]any)
			if len(row) != 4 {
				t.Fatal("credentials leaked")
			}
			if row["employee_id"] == driver.employee {
				return row["readiness"].(string)
			}
		}
		t.Fatal("eligible candidate missing")
		return ""
	}
	if got := result(); got != "DISABLED" {
		t.Fatal(got)
	}
	driverLicenceControl(t, fx, router, owner, true)
	call("/employees/"+driver.employee+"/driver-profile/change", driverProfileCommand(t, 0, "2030-06-02", "D"))
	policy := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "QUALIFICATION_POLICY", "asset_id": x.vehicle.AssetID, "qualification": map[string]any{"revision": 0, "load_kind": "NONE", "category": "D", "courses": []string{"LIFT"}}}
	const save = "/maintenance/plans/save"
	call(save, policy)
	if call(save, policy)["replayed"] != true {
		t.Fatal("duplicate policy")
	}
	policy["operation_id"] = onboardingID(t)
	if matrixCallStatus(t, fx, router, owner, path+save, policy) != 409 {
		t.Fatal("stale policy replaced current rule")
	}
	if got := result(); got != "TRAINING_MISSING" {
		t.Fatal(got)
	}
	training := func(expiry string) {
		call(save, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "COMPLIANCE_UPSERT", "subject_kind": "EMPLOYEE", "subject_id": driver.employee, "item_kind": "TRAINING:LIFT", "expiry_day": expiry, "lead_days": 30})
	}
	training("2030-06-01")
	if got := result(); got != "TRAINING_EXPIRES" {
		t.Fatal(got)
	}
	training("2030-06-02")
	if got := result(); got != "QUALIFIED" {
		t.Fatal(got)
	}
	if matrixCallStatus(t, fx, router, driver, path+assess, map[string]any{"check_qualifications": true}) == 200 {
		t.Fatal("candidate could inspect peers")
	}
	history := func() int {
		data := call("/maintenance/plans/list", map[string]any{"asset_id": x.vehicle.AssetID})
		rows, _ := data["compliance"].([]any)
		count := 0
		for _, r := range rows {
			if r.(map[string]any)["item_kind"] == "TRAINING:LIFT" {
				count++
			}
		}
		return count
	}
	if got := history(); got != 2 {
		t.Fatal("training history before disable", got)
	}
	driverLicenceControl(t, fx, router, owner, false)
	if got := history(); got != 0 || result() != "DISABLED" {
		t.Fatal("credential metadata after disabled control", got)
	}
	if ordinary := call(assess, map[string]any{}); ordinary["requirement"] != nil {
		t.Fatal("implicit credentials")
	}
}
