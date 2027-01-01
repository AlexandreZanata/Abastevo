//go:build integration

package adapters_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	fa "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// historyFixture is a company that imports what happened before Abastevo.
type historyFixture struct {
	amendsFixture
	org   string
	today time.Time
}

func fuelingHistoryFixture(t *testing.T) historyFixture {
	t.Helper()
	h := historyFixture{amendsFixture: fuelingAmendsFixture(t)}
	h.org = h.scope.OrgID().String()
	var today string
	if err := h.f.Admin.QueryRow(t.Context(), `SELECT timezone(time_zone,clock_timestamp())::date::text FROM organizations WHERE org_id=$1`, h.org).Scan(&today); err != nil {
		t.Fatal(err)
	}
	var err error
	if h.today, err = time.Parse(time.DateOnly, today); err != nil {
		t.Fatal(err)
	}
	return h
}

// named gives the person a name, as the company does in its list of people.
func (h historyFixture) named(t *testing.T, who matrixPerson, name string) {
	t.Helper()
	if err := unitSchemaExec(t, h.legalFixtureState, `INSERT INTO org_employee_profiles(org_id,employee_id,display_name) SELECT m.org_id,m.employee_id,$2 FROM org_memberships m WHERE m.id=$1
		ON CONFLICT(org_id,employee_id) DO UPDATE SET display_name=excluded.display_name`, who.member, name); err != nil {
		t.Fatal(err)
	}
}

// ago is a day of the company as the panel sends it.
func (h historyFixture) ago(days int) string {
	return h.today.AddDate(0, 0, -days).Format(time.DateOnly)
}

// vehicle is an active asset with a 200 L diesel tank and an odometer installed
// today at 20,000 km, long after its history.
func (h historyFixture) vehicle(t *testing.T, number string) (string, int64) {
	t.Helper()
	installed, revision := h.metered(t, number)
	return installed.AssetID, revision
}

func (h historyFixture) metered(t *testing.T, number string, others ...fleet.Tank) (fa.MeterInstallResult, int64) {
	t.Helper()
	input := fleetCreateInput()
	input.Profile.Kind, input.Profile.UsageBasis, input.Profile.FleetNumber, input.Profile.SerialNumber, input.UnitID = fleet.Vehicle, fleet.Distance, number, "SYNTHETIC-"+number, h.unit
	tank, err := fleet.NewTank(fuel.Catalog{}, fleet.Main, "200000", []string{"DIESEL_S10"})
	if err != nil {
		t.Fatal(err)
	}
	input.Profile.Tanks = append([]fleet.Tank{tank}, others...)
	created, _, err := fleetWrite(t, h.legalFixtureState, h.assets, fleetCommand(t, input))
	if err != nil {
		t.Fatal(err)
	}
	install := meterInstallInput(t, created.AssetID, lifecycleDBNow(t, h.legalFixtureState).Add(-6*time.Hour))
	if install.Value, err = meter.NewValue(meter.Odometer, 20_000_000, nil); err != nil {
		t.Fatal(err)
	}
	installed, _, err := meterInstall(t, h.legalFixtureState, h.meters, meterInstallCommand(t, install))
	if err != nil {
		t.Fatal(err)
	}
	active, _, err := fleetWrite(t, h.legalFixtureState, h.assets, fleetCommand(t, fa.AssetWriteInput{Kind: fa.ActivateAsset, AssetID: created.AssetID, ExpectedRevision: installed.AssetRevision}))
	if err != nil {
		t.Fatal(err)
	}
	return installed, active.Revision
}

// local is an instant as a sheet of the company writes it.
func (h historyFixture) local(t *testing.T, at time.Time) (day, clock string) {
	t.Helper()
	if err := h.f.Admin.QueryRow(t.Context(), `SELECT timezone(time_zone,$2::timestamptz)::date::text,to_char(timezone(time_zone,$2::timestamptz),'HH24:MI') FROM organizations WHERE org_id=$1`, h.org, at).Scan(&day, &clock); err != nil {
		t.Fatal(err)
	}
	return day, clock
}

func historyLine(line int, vehicle, day, quantity, paid, reading string) map[string]any {
	l := map[string]any{"line": line, "vehicle": vehicle, "day": day, "product": "DIESEL_S10", "quantity_milli": quantity, "paid_centavos": paid, "fill": "FULL"}
	if reading != "" {
		l["reading"] = reading
	}
	return l
}

func with(line map[string]any, fields map[string]any) map[string]any {
	line = maps.Clone(line)
	maps.Copy(line, fields)
	return line
}

func historySheet(t *testing.T, lines ...map[string]any) map[string]any {
	t.Helper()
	return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "source": "FILE", "content_sha256": strings.Repeat("a1", 32), "lines": lines}
}

// preview answers "line:CODE" of every problem and the body that confirms it.
func (h historyFixture) preview(t *testing.T, p matrixPerson, sheet map[string]any) (map[string]any, []string, map[string]any) {
	t.Helper()
	got := h.post(t, p, "/fueling-imports/preview", sheet, 200, "")
	preview, codes := got["preview"].(map[string]any), []string{}
	for _, entry := range preview["problems"].([]any) {
		problem := entry.(map[string]any)
		code := strconv.Itoa(int(problem["line"].(float64))) + ":" + problem["code"].(string)
		if other, repeated := problem["other_line"].(float64); repeated {
			code += "=" + strconv.Itoa(int(other))
		}
		codes = append(codes, code)
	}
	return preview, codes, with(sheet, map[string]any{"operation_id": onboardingID(t), "preview_token": got["preview_token"]})
}

func (h historyFixture) imported(t *testing.T, p matrixPerson, lines ...map[string]any) map[string]any {
	t.Helper()
	_, codes, body := h.preview(t, p, historySheet(t, lines...))
	if len(codes) != 0 {
		t.Fatal("the sheet has problems", codes)
	}
	return h.post(t, p, "/fueling-imports/confirm", body, 200, "")["import"].(map[string]any)
}

func (h historyFixture) undo(t *testing.T, p matrixPerson, batch string, status int, code string) map[string]any {
	t.Helper()
	return h.post(t, p, "/fueling-imports/"+batch+"/reverse", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "reason": "Synthetic wrong sheet"}, status, code)
}

// others is everything that history must never touch.
func (h historyFixture) others(t *testing.T) string {
	t.Helper()
	var v string
	if err := h.f.Admin.QueryRow(t.Context(), `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM org_fuelings f),(SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM org_expenses e),
 (SELECT jsonb_agg(to_jsonb(r) ORDER BY fueling_id,sequence) FROM org_fueling_review_entries r),(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM org_meter_readings r),
 (SELECT jsonb_agg(to_jsonb(w) ORDER BY fueling_id,code) FROM org_fueling_warnings w),(SELECT count(*) FROM org_findings),(SELECT count(*) FROM org_reimbursement_entries),
 (SELECT count(*) FROM job_queue),(SELECT count(*) FROM org_notification_notices),(SELECT count(*) FROM org_notification_requests))::text`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (h historyFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := h.f.Admin.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(query, err)
	}
	return n
}

// B-BR-EMP-830..837: preview, confirmation, replay, conflict and undoing
// through the real routes, for a person whose right covers the company.
func TestFuelingHistoryImportThroughCompanyHTTP(t *testing.T) {
	h := fuelingHistoryFixture(t)
	truck, _ := h.vehicle(t, "ab-7")
	h.vehicle(t, "cd-8")
	h.named(t, h.finance, "Synthetic importer")
	first := []map[string]any{
		historyLine(2, "AB 7", h.ago(40), "100000", "64900", "18000"),
		with(historyLine(3, "ab-7", h.ago(30), "90000", "58410", "18600.5"), map[string]any{"time": "07:15", "supplier_name": "Posto Sintético", "note": "Nota de papel"}),
		with(historyLine(4, "cd-8", h.ago(30), "80000", "51921", ""), map[string]any{"fill": "UNKNOWN"}),
		historyLine(6, "ab-7", h.ago(20), "95000", "61656", "1890.7"),
		historyLine(7, "ab-7", h.ago(10), "97000", "62953", "19800"),
	}
	before := h.others(t)
	sheet := historySheet(t, append(slices.Clone(first),
		historyLine(8, "ab-7", h.ago(40), "100000", "64900", ""),
		historyLine(9, "zz-1", h.ago(5), "1000", "650", ""),
		historyLine(10, "ab-7", h.ago(-1), "1000", "651", ""),
		historyLine(11, "ab-7", h.ago(5), "0", "0", ""),
		with(historyLine(12, "ab-7", h.ago(5), "1000", "652", ""), map[string]any{"product": "ETHANOL"}),
		with(historyLine(13, "ab-7", h.ago(5), "1000", "653", ""), map[string]any{"product": "Querosene"}),
		historyLine(14, "ab-7", h.ago(5), "900000", "584100", ""),
		historyLine(15, "ab-7", h.ago(5), "1000", "654", "muito"),
		with(historyLine(16, "ab-7", h.ago(5), "1000", "655", ""), map[string]any{"note": "motorista 000.000.001-91"}),
	)...)
	preview, codes, confirm := h.preview(t, h.finance, sheet)
	want := []string{"6:READING_IN_DOUBT", "8:REPEATED_LINE=2", "9:VEHICLE_UNKNOWN", "10:IN_THE_FUTURE", "11:QUANTITY_INVALID", "11:PAID_INVALID", "12:PRODUCT_NOT_ACCEPTED", "13:PRODUCT_UNKNOWN", "14:OVER_CAPACITY", "15:READING_INVALID", "16:PERSONAL_NUMBER"}
	if !slices.Equal(codes, want) || preview["accepted"] != 5.0 || preview["refused"] != 9.0 || preview["doubts"] != 1.0 || preview["quantity_milli"] != "462000" || preview["paid_centavos"] != "299840" {
		t.Fatal("preview", codes, preview)
	}
	if h.count(t, `SELECT count(*) FROM org_fueling_imports`) != 0 {
		t.Fatal("the preview stored something")
	}

	// Nothing is stored without the proof of this exact preview.
	h.post(t, h.finance, "/fueling-imports/confirm", with(confirm, map[string]any{"preview_token": "synthetic"}), 409, "CONFLICT")
	h.post(t, h.owner, "/fueling-imports/confirm", confirm, 409, "CONFLICT")
	changed := with(confirm, map[string]any{"lines": append(slices.Clone(first), historyLine(8, "ab-7", h.ago(9), "50000", "32450", ""))})
	h.post(t, h.finance, "/fueling-imports/confirm", changed, 409, "CONFLICT")
	bare := maps.Clone(confirm)
	delete(bare, "preview_token")
	h.post(t, h.finance, "/fueling-imports/confirm", bare, 400, "MALFORMED")

	got := h.post(t, h.finance, "/fueling-imports/confirm", confirm, 200, "")
	batch := got["import"].(map[string]any)
	id := batch["import_id"].(string)
	if got["replayed"] != false || id != confirm["operation_id"] || batch["lines"] != 5.0 || batch["vehicles"] != 2.0 || batch["doubts"] != 1.0 || batch["first_day"] != h.ago(40) || batch["last_day"] != h.ago(10) ||
		batch["quantity_milli"] != "462000" || batch["paid_centavos"] != "299840" || batch["imported_by"] != "Synthetic importer" || batch["undone"] != nil {
		t.Fatal("stored batch", got)
	}
	// A retry answers the stored batch, also after the preview expired.
	for _, token := range []any{confirm["preview_token"], "expired"} {
		if again := h.post(t, h.finance, "/fueling-imports/confirm", with(confirm, map[string]any{"preview_token": token}), 200, ""); again["replayed"] != true || again["import"].(map[string]any)["import_id"] != id {
			t.Fatal("replay", again)
		}
	}
	h.post(t, h.finance, "/fueling-imports/confirm", changed, 409, "OPERATION_ID_REUSED")
	// The same lines in another operation are already there, one by one.
	if _, codes, body := h.preview(t, h.owner, historySheet(t, first...)); !slices.Equal(codes, []string{"2:ALREADY_IMPORTED", "3:ALREADY_IMPORTED", "4:ALREADY_IMPORTED", "6:ALREADY_IMPORTED", "7:ALREADY_IMPORTED"}) {
		t.Fatal("stored lines entered twice", codes)
	} else {
		h.post(t, h.owner, "/fueling-imports/confirm", body, 422, "VALIDATION_FAILED")
	}
	if h.others(t) != before {
		t.Fatal("history touched a fueling, a reading, a cost, a finding or a notice")
	}
	if n := h.count(t, `SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND target_type='fueling.import'`, h.org); n != 1 {
		t.Fatal("audit events", n)
	}

	view := h.post(t, h.owner, "/fueling-imports/"+id+"/read", map[string]any{"limit": 2}, 200, "")
	lines := view["lines"].([]any)
	second := lines[1].(map[string]any)
	if len(lines) != 2 || view["next_cursor"] == "" || second["asset_id"] != truck || second["reading"] != 18600500.0 || second["meter_kind"] != "ODOMETER" || second["time"] != "07:15" ||
		second["supplier_name"] != "Posto Sintético" || second["note"] != "Nota de papel" || second["quantity_milli"] != 90000.0 || second["paid_centavos"] != 58410.0 || second["day"] != h.ago(30) {
		t.Fatal("stored lines", view)
	}
	rest := h.post(t, h.owner, "/fueling-imports/"+id+"/read", map[string]any{"limit": 3}, 200, "")
	if len(rest["lines"].([]any)) != 3 {
		t.Fatal("first page", rest)
	}
	next := h.post(t, h.owner, "/fueling-imports/"+id+"/read", map[string]any{"limit": 2, "cursor": view["next_cursor"]}, 200, "")
	if l := next["lines"].([]any); len(l) != 2 || l[0].(map[string]any)["line"] != 4.0 || l[1].(map[string]any)["reading_in_doubt"] != true {
		t.Fatal("second page", next)
	}

	// Undoing keeps the batch, takes the lines out of use and happens once.
	undo := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "reason": "Planilha de outra empresa"}
	h.post(t, h.owner, "/fueling-imports/"+id+"/reverse", with(undo, map[string]any{"reason": " "}), 422, "VALIDATION_FAILED")
	h.post(t, h.owner, "/fueling-imports/"+onboardingID(t)+"/reverse", undo, 404, "NOT_FOUND")
	undone := h.post(t, h.owner, "/fueling-imports/"+id+"/reverse", undo, 200, "")
	if u := undone["import"].(map[string]any)["undone"].(map[string]any); u["reason"] != undo["reason"] || u["undone_by"] != "" || undone["import"].(map[string]any)["imported_by"] != "Synthetic importer" || undone["import"].(map[string]any)["lines"] != 5.0 {
		t.Fatal("undone batch", undone)
	}
	if again := h.post(t, h.owner, "/fueling-imports/"+id+"/reverse", undo, 200, ""); again["replayed"] != true {
		t.Fatal("undo replay", again)
	}
	h.undo(t, h.owner, id, 409, "CONFLICT")
	if n := h.count(t, `SELECT count(*) FROM org_fueling_import_lines`); n != 5 {
		t.Fatal("undoing erased history", n)
	}
	// The same operation still answers the batch; the lines can enter again.
	if again := h.post(t, h.finance, "/fueling-imports/confirm", confirm, 200, ""); again["replayed"] != true || again["import"].(map[string]any)["undone"] == nil {
		t.Fatal("replay after undoing", again)
	}
	fresh := h.imported(t, h.owner, slices.Delete(slices.Clone(first), 3, 4)...)
	list := h.post(t, h.finance, "/fueling-imports/list", map[string]any{"limit": 1}, 200, "")
	if items := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["import_id"] != fresh["import_id"] || list["next_cursor"] == "" {
		t.Fatal("newest batch first", list)
	}
	list = h.post(t, h.finance, "/fueling-imports/list", map[string]any{"limit": 1, "cursor": list["next_cursor"]}, 200, "")
	if items := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["import_id"] != id || list["next_cursor"] != "" {
		t.Fatal("older batch", list)
	}
	if h.others(t) != before {
		t.Fatal("undoing touched other records")
	}

	// The private facts are not in the audit trail. A random id can hold "ab-7"
	// by chance, so the ids are taken out first.
	var trail string
	if err := h.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(string_agg(regexp_replace(to_jsonb(a)::text,'[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}','<id>','g'),' '),'') FROM org_audit_events a WHERE a.org_id=$1 AND target_type='fueling.import'`, h.org).Scan(&trail); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"64900", "Sint", "Nota de papel", "outra empresa", "ab-7", "AB7"} {
		if strings.Contains(trail, private) {
			t.Fatal("the audit trail carries", private)
		}
	}
}

// B-BR-EMP-831: the right covers the whole company or nothing.
func TestFuelingHistoryNeedsTheWholeCompany(t *testing.T) {
	h := fuelingHistoryFixture(t)
	fx := h.deviceFixtureState
	h.vehicle(t, "ab-7")
	sheet := historySheet(t, historyLine(1, "ab-7", h.ago(3), "10000", "6490", ""))
	person := func(role, scope string) matrixPerson {
		p := matrixNewPerson(t, fx, h.router)
		matrixAssign(t, fx, p, role, scope, "ACTIVE")
		return p
	}
	id := h.imported(t, h.finance, historyLine(1, "ab-7", h.ago(4), "11000", "7139", ""))["import_id"].(string)
	for name, p := range map[string]matrixPerson{"auditor": person("AUDITOR", "ORG"), "approver": person("APPROVER", "ORG"), "a unit only": person("FINANCE", "UNIT")} {
		for path, body := range map[string]map[string]any{"/preview": sheet, "/confirm": with(sheet, map[string]any{"preview_token": "x"}), "/list": {}, "/" + id + "/read": {}, "/" + id + "/reverse": {"schema_version": 1, "operation_id": onboardingID(t), "reason": "Synthetic"}} {
			if status := matrixCallStatus(t, fx, h.router, p, h.base+"/fueling-imports"+path, body); status != 403 {
				t.Fatal(name, path, status)
			}
		}
	}
	stranger := matrixNewPerson(t, fx, h.router)
	other := foreignAsset(t, h.fuelingState)
	var foreign string
	if err := h.f.Admin.QueryRow(t.Context(), `SELECT org_id::text FROM org_assets WHERE id=$1`, other).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	matrixCall(t, fx, h.router, h.owner, "/v1/orgs/"+foreign+"/fueling-imports/preview", sheet, 404, "NOT_FOUND", "", nil)
	matrixCall(t, fx, h.router, stranger, h.base+"/fueling-imports/list", map[string]any{}, 403, "FORBIDDEN", "import.batch.run", nil)

	// 500 lines fit, 501 do not, and no line can be blank or out of order.
	lines := make([]map[string]any, 501)
	for i := range lines {
		lines[i] = with(historyLine(i+2, "ab-7", h.ago(1000-i), strconv.Itoa(100000+i), strconv.Itoa(64900+i), ""), map[string]any{"time": "12:30", "supplier_name": strings.Repeat("ç", 120), "note": strings.Repeat("ã", 280)})
	}
	h.post(t, h.owner, "/fueling-imports/preview", historySheet(t, lines...), 422, "VALIDATION_FAILED")
	preview, codes, body := h.preview(t, h.owner, historySheet(t, lines[:500]...))
	if len(codes) != 0 || preview["accepted"] != 500.0 {
		t.Fatal("a full batch", codes, preview)
	}
	if got := h.post(t, h.owner, "/fueling-imports/confirm", body, 200, "")["import"].(map[string]any); got["lines"] != 500.0 {
		t.Fatal("a full batch", got)
	}
	big, _ := json.Marshal(body)
	t.Log("largest sheet", len(big))
	h.post(t, h.owner, "/fueling-imports/list", map[string]any{"limit": 1, "cursor": strings.Repeat("x", 70<<10)}, 400, "MALFORMED")
	if status := matrixCallStatus(t, fx, h.router, h.owner, h.base+"/fueling-imports/preview", with(historySheet(t, lines[0]), map[string]any{"driver_cpf": "x"})); status != 400 {
		t.Fatal("an unknown column", status)
	}
	for name, lines := range map[string][]map[string]any{"none": {}, "order": {historyLine(3, "ab-7", h.ago(1), "1", "1", ""), historyLine(2, "ab-7", h.ago(1), "1", "1", "")},
		"decimal": {historyLine(1, "ab-7", h.ago(1), "1.5", "1", "")}, "day": {historyLine(1, "ab-7", "31/12/2025", "1", "1", "")}} {
		if status := matrixCallStatus(t, fx, h.router, h.owner, h.base+"/fueling-imports/preview", historySheet(t, lines...)); status != 422 {
			t.Fatal(name, status)
		}
	}
}

// B-BR-EMP-833..835: what the company already knows judges a line.
func TestFuelingHistoryAgainstStoredFacts(t *testing.T) {
	h := fuelingHistoryFixture(t)
	fx := h.legalFixtureState
	sold, revision := h.vehicle(t, "sold-1")
	for _, command := range []fleet.LifecycleCommand{fleet.RecordAcquisition, fleet.Deactivate, fleet.Dispose, fleet.Archive} {
		input := lifecycleInputFor(t, fx, command, sold, revision)
		if command == fleet.RecordAcquisition {
			input.At = input.At.AddDate(0, 0, -20)
		}
		if command == fleet.Dispose {
			input.At = input.At.AddDate(0, 0, -10)
		}
		result, _, err := lifecycleWrite(t, fx, h.assets, lifecycleCommand(t, input))
		if err != nil {
			t.Fatal(command, err)
		}
		revision = result.Revision
	}
	draft := fleetCreateInput()
	draft.Profile.Kind, draft.Profile.FleetNumber = fleet.Vehicle, "draft-1"
	if _, _, err := fleetWrite(t, fx, h.assets, fleetCommand(t, draft)); err != nil {
		t.Fatal(err)
	}
	h.vehicle(t, "ab-7")
	if _, codes, _ := h.preview(t, h.owner, historySheet(t,
		historyLine(1, "sold-1", h.ago(60), "10000", "6490", ""), historyLine(2, "sold-1", h.ago(15), "10000", "6490", ""), historyLine(3, "sold-1", h.ago(2), "10000", "6490", ""),
		historyLine(4, "draft-1", h.ago(2), "10000", "6490", ""), historyLine(5, "ab-7", "1999-12-31", "10000", "6490", ""),
	)); !slices.Equal(codes, []string{"1:VEHICLE_NOT_IN_COMPANY", "3:VEHICLE_NOT_IN_COMPANY", "4:VEHICLE_DRAFT", "5:TOO_OLD"}) {
		t.Fatal("life of the asset", codes)
	}

	// A fueling a driver already recorded is not stored a second time.
	if _, err := h.f.Admin.Exec(t.Context(), `ALTER TABLE org_assets DISABLE TRIGGER USER;UPDATE org_assets SET fleet_number='main-1',fleet_key='MAIN1' WHERE id='`+h.expenseState.vehicle.AssetID+`';ALTER TABLE org_assets ENABLE TRIGGER USER`); err != nil {
		t.Fatal(err)
	}
	_, at := h.buy(t, "80000", "51920", "184190000", nil)
	day, clock := h.local(t, at)
	if _, codes, _ := h.preview(t, h.owner, historySheet(t, historyLine(1, "main-1", day, "80000", "50000", ""), with(historyLine(2, "main-1", day, "79000", "51920", ""), map[string]any{"time": clock}))); !slices.Equal(codes, []string{"1:ALREADY_RECORDED", "2:ALREADY_RECORDED"}) {
		t.Fatal("a recorded fueling entered as history", codes)
	}

	// A closed month accepts neither a batch nor its undoing.
	month := h.today.AddDate(0, -2, 0).Format("2006-01")
	old := h.imported(t, h.owner, historyLine(1, "ab-7", month+"-10", "10000", "6490", ""))["import_id"].(string)
	_, _, pending := h.preview(t, h.owner, historySheet(t, historyLine(1, "ab-7", month+"-11", "12000", "7788", "")))
	h.post(t, h.owner, "/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}, 200, "")
	h.post(t, h.owner, "/fueling-imports/confirm", pending, 409, "CONFLICT")
	if _, codes, _ := h.preview(t, h.owner, historySheet(t, historyLine(1, "ab-7", month+"-11", "12000", "7788", ""))); !slices.Equal(codes, []string{"1:PERIOD_LOCKED"}) {
		t.Fatal("closed month", codes)
	}
	h.undo(t, h.owner, old, 409, "PERIOD_LOCKED")
	if h.count(t, `SELECT count(*) FROM org_fueling_import_reversals`) != 0 {
		t.Fatal("a closed month changed")
	}
}

// B-BR-EMP-839: consumption and the cost by month show history marked and apart;
// the indicators and the exports do not change.
func TestImportedHistoryInConsumptionAndMonths(t *testing.T) {
	h := fuelingHistoryFixture(t)
	document, err := openapi3.NewLoader().LoadFromFile("../../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	valid := func(schema string, body map[string]any) map[string]any {
		t.Helper()
		if err := document.Components.Schemas[schema].Value.VisitJSON(body); err != nil {
			t.Fatal(schema, "violates its contract", err)
		}
		return body
	}
	consumption := func(fields map[string]any) map[string]any {
		t.Helper()
		return valid("EnterpriseConsumptionResponse", h.post(t, h.owner, "/intelligence/consumption/read", fields, 200, ""))["consumption"].(map[string]any)
	}
	truck, _ := h.metered(t, "ab-7")
	h.vehicle(t, "cd-8")
	of := map[string]any{"asset_id": truck.AssetID}
	for i, reading := range []string{"20100000", "20600000"} {
		h.buy(t, []string{"80000", "60000"}[i], []string{"51920", "38940"}[i], reading, func(p map[string]any) {
			p["asset_id"] = truck.AssetID
			p["reading"].(map[string]any)["meter_id"], p["reading"].(map[string]any)["segment_id"] = truck.MeterID, truck.SegmentID
		})
	}
	recorded, indicators, exported := consumption(of), h.kpis(t, map[string]any{"dimension": "ORG"}), string(h.download(t, "fin.accounting_competence.csv"))
	if months := recorded["months"].([]any); len(months) != 1 || months[0].(map[string]any)["approved_centavos"] != 90860.0 || months[0].(map[string]any)["approved_fuelings"] != 2.0 || months[0].(map[string]any)["imported_fuelings"] != 0.0 {
		t.Fatal("recorded months", months)
	}
	partial := func(line map[string]any) map[string]any { return with(line, map[string]any{"fill": "PARTIAL"}) }
	batch := h.imported(t, h.owner,
		historyLine(1, "ab-7", h.ago(100), "100000", "64900", "18000"),
		historyLine(2, "ab-7", h.ago(90), "90000", "58410", "18500"),
		// One day, without time and out of order: the readings tell the order.
		historyLine(3, "ab-7", h.ago(80), "50000", "32450", "19100"),
		partial(historyLine(4, "ab-7", h.ago(80), "40000", "25960", "18900")),
		// One day in which one reading is missing: nothing tells the order.
		historyLine(5, "ab-7", h.ago(70), "30000", "19470", "19400"),
		partial(historyLine(6, "ab-7", h.ago(70), "20000", "12980", "")),
		with(historyLine(7, "ab-7", h.ago(60), "35000", "22715", "19700"), map[string]any{"time": "06:40"}),
		historyLine(8, "cd-8", h.ago(50), "70000", "45430", "9000"),
	)["import_id"].(string)
	view := consumption(of)
	spans := []string{}
	for _, entry := range view["spans"].([]any) {
		s := entry.(map[string]any)
		text := strings.Join([]string{strconv.Itoa(int(s["usage"].(float64))), strconv.Itoa(int(s["quantity_milli"].(float64))), strconv.Itoa(int(s["cost_centavos"].(float64))), strconv.Itoa(int(s["fuelings"].(float64)))}, " ")
		if s["imported"] == true {
			text += " imported"
		}
		if reason, ok := s["reason"].(string); ok {
			text += " " + reason
		}
		if line, ok := s["closed_by_line"].(float64); ok != (s["closed_by_fueling_id"] == nil) || ok && s["closed_by_import_id"] != batch {
			t.Fatal("what closed the span", s)
		} else if ok {
			text += " line " + strconv.Itoa(int(line))
		}
		if day, ok := s["closed_day"].(string); ok {
			text += " " + day
		}
		spans = append(spans, text)
	}
	want := []string{"500000 60000 38940 1", "0 0 0 1 imported IMPORTED_MIX", "0 0 0 3 imported IMPORTED_ORDER line 7", "600000 90000 58410 2 imported line 3 " + h.ago(80), "500000 90000 58410 1 imported line 2 " + h.ago(90)}
	if !slices.Equal(spans, want) {
		t.Fatal("spans", strings.Join(spans, "\n"))
	}
	totals := view["vehicles"].([]any)[0].(map[string]any)["totals"].([]any)
	if len(totals) != 2 {
		t.Fatal("recorded and imported totals", totals)
	}
	for _, entry := range totals {
		total := entry.(map[string]any)
		if total["imported"] == true && (total["usage"] != 1100000.0 || total["quantity_milli"] != 180000.0 || total["cost_centavos"] != 116820.0 || total["spans"] != 2.0 || total["insufficient"] != 2.0) ||
			total["imported"] == nil && (total["usage"] != 500000.0 || total["spans"] != 1.0 || total["insufficient"] != 0.0) {
			t.Fatal("total", total)
		}
	}
	var importedCents, importedCount, approved float64
	for _, entry := range view["months"].([]any) {
		m := entry.(map[string]any)
		importedCents, importedCount, approved = importedCents+m["imported_centavos"].(float64), importedCount+m["imported_fuelings"].(float64), approved+m["approved_centavos"].(float64)
	}
	if importedCents != 236885 || importedCount != 7 || approved != 90860 {
		t.Fatal("months of one vehicle", view["months"])
	}
	// The company sees both vehicles, also the one that only has history.
	all := consumption(map[string]any{})
	if vehicles := all["vehicles"].([]any); len(vehicles) != 2 {
		t.Fatal("vehicles", vehicles)
	} else {
		for _, entry := range vehicles {
			if v := entry.(map[string]any); v["identifier"] == "cd-8" && (v["waiting"].(map[string]any)["since_day"] != h.ago(50) || len(v["totals"].([]any)) != 0) {
				t.Fatal("a vehicle with history only", v)
			}
		}
	}
	// The period selects the days of the sheet.
	one := consumption(map[string]any{"asset_id": truck.AssetID, "period_start": h.ago(95), "period_end": h.ago(85)})
	if months := one["months"].([]any); len(one["spans"].([]any)) != 1 || len(months) != 1 || months[0].(map[string]any)["imported_centavos"] != 58410.0 {
		t.Fatal("period", one)
	}
	if after := h.kpis(t, map[string]any{"dimension": "ORG"}); !reflect.DeepEqual(after, indicators) {
		t.Fatal("history changed an indicator", after, indicators)
	}
	if string(h.download(t, "fin.accounting_competence.csv")) != exported {
		t.Fatal("history entered the accounting file")
	}
	valid("EnterpriseFuelingHistoryView", h.post(t, h.owner, "/fueling-imports/"+batch+"/read", map[string]any{}, 200, ""))
	valid("EnterpriseFuelingHistoryStored", h.undo(t, h.owner, batch, 200, ""))
	valid("EnterpriseFuelingHistoryList", h.post(t, h.owner, "/fueling-imports/list", map[string]any{}, 200, ""))
	valid("EnterpriseFuelingHistoryPreview", h.post(t, h.owner, "/fueling-imports/preview", historySheet(t, historyLine(1, "zz", h.ago(1), "0", "1", "x")), 200, ""))
	if undone := consumption(of); !reflect.DeepEqual(undone, recorded) {
		t.Fatal("an undone batch is still read", undone, recorded)
	}
}

// Undoing is not use of the vehicle, and neither is history: an asset with
// imported lines still leaves the fleet and keeps them.
func TestImportedHistoryIsNotUseOfTheVehicle(t *testing.T) {
	h := fuelingHistoryFixture(t)
	fx := h.legalFixtureState
	truck, revision := h.vehicle(t, "ab-7")
	id := h.imported(t, h.owner, historyLine(1, "ab-7", h.ago(9), "10000", "6490", "1000"))["import_id"].(string)
	for _, command := range []fleet.LifecycleCommand{fleet.Dispose, fleet.Archive} {
		result, _, err := lifecycleWrite(t, fx, h.assets, lifecycleCommand(t, lifecycleInputFor(t, fx, command, truck, revision)))
		if err != nil {
			t.Fatal("imported history blocks", command, err)
		}
		revision = result.Revision
	}
	if rows := h.post(t, h.owner, "/fueling-imports/"+id+"/read", map[string]any{}, 200, "")["lines"].([]any); len(rows) != 1 {
		t.Fatal("archived asset lost its history", rows)
	}
	h.undo(t, h.owner, id, 200, "")
}

// Two people confirm the same sheet, or confirm while the month closes.
func TestFuelingHistoryConcurrency(t *testing.T) {
	h := fuelingHistoryFixture(t)
	fx := h.deviceFixtureState
	h.vehicle(t, "ab-7")
	race := func(calls ...func() int) []int {
		statuses := make([]int, len(calls))
		var wait sync.WaitGroup
		for i, call := range calls {
			wait.Add(1)
			go func() { defer wait.Done(); statuses[i] = call() }()
		}
		wait.Wait()
		return statuses
	}
	send := func(p matrixPerson, path string, body map[string]any) func() int {
		return func() int { return matrixCallStatus(t, fx, h.router, p, h.base+path, body) }
	}
	lines := []map[string]any{historyLine(1, "ab-7", h.ago(9), "10000", "6490", "1000"), historyLine(2, "ab-7", h.ago(8), "11000", "7139", "1100")}
	_, _, mine := h.preview(t, h.owner, historySheet(t, lines...))
	_, _, theirs := h.preview(t, h.finance, historySheet(t, lines...))
	got := race(send(h.owner, "/fueling-imports/confirm", mine), send(h.finance, "/fueling-imports/confirm", theirs))
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) || h.count(t, `SELECT count(*) FROM org_imported_fuelings`) != 2 {
		t.Fatal("the same sheet twice", got)
	}
	// One operation sent twice at once is one batch.
	_, _, body := h.preview(t, h.owner, historySheet(t, historyLine(1, "ab-7", h.ago(7), "12000", "7788", "1200")))
	if got := race(send(h.owner, "/fueling-imports/confirm", body), send(h.owner, "/fueling-imports/confirm", body)); got[0] != 200 || got[1] != 200 || h.count(t, `SELECT count(*) FROM org_fueling_imports`) != 2 {
		t.Fatal("one operation twice", got)
	}
	id := body["operation_id"].(string)
	undo := func() map[string]any {
		return map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "reason": "Synthetic wrong sheet"}
	}
	got = race(send(h.owner, "/fueling-imports/"+id+"/reverse", undo()), send(h.finance, "/fueling-imports/"+id+"/reverse", undo()))
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) {
		t.Fatal("undone twice", got)
	}
	month := h.today.AddDate(0, -2, 0).Format("2006-01")
	_, _, body = h.preview(t, h.owner, historySheet(t, historyLine(1, "ab-7", month+"-10", "13000", "8437", "")))
	got = race(send(h.owner, "/fueling-imports/confirm", body), send(h.finance, "/finance/periods/"+month+"/close", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1}))
	stored := h.count(t, `SELECT count(*) FROM org_fueling_import_lines WHERE to_char(happened_on,'YYYY-MM')=$1`, month)
	if got[1] != 200 || got[0] == 200 && stored != 1 || got[0] == 409 && stored != 0 || got[0] != 200 && got[0] != 409 {
		t.Fatal("confirmation against the closing of its month", got, stored)
	}
}

// The database keeps the rules when the application is bypassed.
func TestFuelingHistoryGuards(t *testing.T) {
	h := fuelingHistoryFixture(t)
	truck, _ := h.vehicle(t, "ab-7")
	id := h.imported(t, h.owner, historyLine(1, "ab-7", h.ago(9), "10000", "6490", "1000"))["import_id"].(string)
	other := foreignAsset(t, h.fuelingState)
	line := func(batch, asset, day string, number int) string {
		return `INSERT INTO org_fueling_import_lines(org_id,import_id,line_number,asset_id,happened_on,product,quantity,paid_centavos,fill,reading_in_doubt,supplier_name,note)
 VALUES('` + h.org + `','` + batch + `',` + strconv.Itoa(number) + `,'` + asset + `','` + day + `','DIESEL_S10',1000,649,'FULL',false,'','')`
	}
	header := func(member string) string {
		return `INSERT INTO org_fueling_imports(org_id,id,source,content_digest,actor_membership_id) VALUES('` + h.org + `','` + onboardingID(t) + `','FILE','` + strings.Repeat("a", 64) + `','` + member + `')`
	}
	for name, statement := range map[string]string{
		"a line after the batch":    line(id, truck, h.ago(5), 9),
		"an asset of another":       line(id, other, h.ago(5), 9),
		"a batch without audit":     header(h.legalFixtureState.member),
		"an undoing without audit":  `INSERT INTO org_fueling_import_reversals(org_id,import_id,operation_id,reason,actor_membership_id) VALUES('` + h.org + `','` + id + `','` + onboardingID(t) + `','Synthetic','` + h.legalFixtureState.member + `')`,
		"a changed line":            `UPDATE org_fueling_import_lines SET paid_centavos=1`,
		"an erased line":            `DELETE FROM org_fueling_import_lines`,
		"an erased batch":           `DELETE FROM org_fueling_imports`,
		"a truncated batch":         `TRUNCATE org_fueling_imports CASCADE`,
		"a truncated undoing":       `TRUNCATE org_fueling_import_reversals`,
		"a changed batch":           `UPDATE org_fueling_imports SET source='PASTED'`,
		"a line without an own key": strings.Replace(line(id, truck, h.ago(5), 9), h.org, onboardingID(t), 1),
	} {
		if err := unitSchemaExec(t, h.legalFixtureState, statement); err == nil {
			t.Fatal("the database accepts", name)
		}
	}
	// Another organization sees nothing.
	tx, err := h.f.Runtime.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	var seen int
	if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',(SELECT gen_random_uuid()::text),true)`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM org_fueling_imports)+(SELECT count(*) FROM org_fueling_import_lines)+(SELECT count(*) FROM org_imported_fuelings)`).Scan(&seen); err != nil || seen != 0 {
		t.Fatal("another scope reads history", seen, err)
	}
}

// A failed upgrade changes nothing, a populated company starts with no history
// and the previous image accepts the new head.
func TestFuelingHistoryUpgradeKeepsFuelings(t *testing.T) {
	const migration = "000357_organization_fueling_imports.sql"
	previous := migrationsBefore(t, migration)
	f := orgtest.NewWithMigrations(t, previous)
	ctx := t.Context()
	_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
	x := expenseFixtureFrom(t, fuelingFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legalFixtureFor(t, f, onboarding, actor, flags)))), nil))
	fuelingRightsSince(t, f, x.scope.OrgID().String(), time.Hour)
	op := x.op(t, x.syncFixtureState, x.declaredNow(t).Add(-time.Minute), missing("Synthetic paper note"))
	if ack, err := x.process(t, x.syncFixtureState, op); err != nil || ack.Result() != protocol.Accepted {
		t.Fatal("fueling not accepted", err, ack.Code())
	}
	image := func() string {
		t.Helper()
		var v string
		if err := f.Admin.QueryRow(ctx, `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM org_fuelings f),(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM org_assets a),
 (SELECT jsonb_agg(md5(pg_get_functiondef(p.oid)) ORDER BY p.oid) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.prokind='f' AND p.proname LIKE 'org\_%' AND p.proname NOT LIKE 'org\_fueling\_import\_%'),
 (SELECT jsonb_agg(md5(pg_get_viewdef(c.oid)) ORDER BY c.oid) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='v' AND c.relname<>'org_imported_fuelings'))::text`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := image()
	dsn := migratorRole(t, f, "_history", `GRANT USAGE,CREATE ON SCHEMA public TO $role;GRANT SELECT,INSERT ON schema_migrations TO $role
 ;GRANT REFERENCES ON organizations,org_audit_events,org_memberships,org_fuel_products_v1 TO $role;GRANT EXECUTE ON FUNCTION org_asset_keep_history(),org_asset_text_valid(TEXT,INTEGER,BOOLEAN) TO $role`)
	raw, err := fs.ReadFile(migrations.Files, migration)
	if err != nil {
		t.Fatal(err)
	}
	broken := fstest.MapFS{migration: &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}}
	if _, err := migratetest.Apply(ctx, dsn, broken); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
		t.Fatalf("forced failure did not occur after the migration: %v", err)
	}
	var clean bool
	if err := f.Admin.QueryRow(ctx, `SELECT to_regclass('org_fueling_imports') IS NULL AND to_regclass('org_imported_fuelings') IS NULL AND NOT EXISTS(SELECT 1 FROM pg_proc WHERE proname LIKE 'org\_fueling\_import\_%')`).Scan(&clean); err != nil || !clean {
		t.Fatal("failed migration changed the prior image", err)
	}
	current := fstest.MapFS{migration: &fstest.MapFile{Data: raw}}
	for name, file := range previous {
		current[name] = file
	}
	if applied, err := migratetest.Apply(ctx, dsn, current); err != nil || len(applied) != 1 || applied[0] != "000357" {
		t.Fatalf("populated recovery failed: %v %v", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("the previous image does not accept the new head", err)
	}
	if err := f.Admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM org_fueling_imports)`).Scan(&clean); err != nil || !clean || image() != before {
		t.Fatal("the upgrade changed a stored fueling, a function or a view", err)
	}
}
