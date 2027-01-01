//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	intelligencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/jackc/pgx/v5"
)

// BR-RPT-001: a small bare CSV is published before the response, through
// the same audited job that the worker and an idempotent replay observe.
func TestSmallAccountingCSVIsReadyBeforeTheWorkerAndNeverRebuilt(t *testing.T) {
	x := payableHTTP(t)
	body := advanceCommand(t, 0, map[string]any{"kind": "fin.accounting_cash.csv", "parameters": map[string]any{}})
	request := func() map[string]any { return x.ask(t, x.owner, "/reports/exports/request", body, 202, "") }
	first := request()
	job := first["export"].(map[string]any)
	if first["replayed"] != false || job["state"] != "READY" || job["row_count"] != float64(0) || job["attempts"] != float64(1) || job["manifest"] == nil || job["sha256"] == nil {
		t.Fatal("small CSV was not published inline", job["state"], job["attempts"])
	}
	if found, err := x.amends.dispatcher.RunOnce(t.Context()); err != nil || !found {
		t.Fatal("durable fallback was not settled", found, err)
	}
	replay := request()
	again := replay["export"].(map[string]any)
	if replay["replayed"] != true || !bytes.Equal(mustJSON(t, job), mustJSON(t, again)) {
		t.Fatal("a replay or queued worker changed the published snapshot")
	}
	if n := x.value(t, `SELECT count(*)::text FROM org_audit_events WHERE org_id=$1 AND action='rpt.export.requested' AND target_id=$2`, job["export_id"]); n != "1" {
		t.Fatal("request was not audited exactly once", n)
	}
}

// BR-RPT-012: the complete package includes even the empty categories. It
// never copies original documents, contact details or a track into a CSV.
func TestCompanyPackageIncludesTheOrganizationWithoutPrivatePayloads(t *testing.T) {
	x := payableHTTP(t)
	other := x.f.Organizations[0].ID
	if other == x.org {
		t.Fatal("test needs two distinct organizations")
	}
	if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_units(org_id,id,name,code,time_zone,state) VALUES($1,$2,'=SUM(1,2)','EXPORT','UTC','ACTIVE')`, x.org, onboardingID(t)); err != nil {
		t.Fatal(err)
	}
	// Historical source fixtures include another tenant and a legacy row
	// whose commercial conditions were free text before typed captures.
	plantRow(t, x.f, `INSERT INTO org_units(org_id,id,name,code,time_zone,state) VALUES($1,$2,'Another synthetic organization','FOREIGN','UTC','ACTIVE')`, other, onboardingID(t))
	comparison, station, source, previous := onboardingID(t), onboardingID(t), onboardingID(t), onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_price_comparisons(org_id,id,fueling_id,reference_source,reference_revision,source_revision_id,station_id,municipality_code,place_rule,status,product,unit,price_condition,reference_condition,coverage_stations,
	period_start,period_end,maximum_age_days,minimum_coverage,rounding_rule,quantity_milli,paid_cents,effective_unit_price_milli,reference_unit_price_milli,previous_comparison_id)
	VALUES ($1,$2,$3,'NEGOTIATED',9,$4,$5,'1234567','SAME_STATION','COMPUTED','DIESEL_S10','L','CASH','CASH',5,
	'2026-12-01 00:00:00+00','2026-12-08 00:00:00+00',14,3,'HALF_UP',80000,51920,6490,5990,$6)`, x.org, comparison, onboardingID(t), source, station, previous)
	plantRow(t, x.f, `INSERT INTO org_price_comparisons(org_id,id,fueling_id,reference_source,status,product,unit,price_condition,reference_condition,quantity_milli,paid_cents,effective_unit_price_milli)
	VALUES ($1,$2,$3,'ANNOUNCED','INSUFFICIENT_DATA','DIESEL_S10','L','Synthetic private terms','Synthetic private terms',80000,51920,6490)`, x.org, onboardingID(t), onboardingID(t))
	_, raw := x.exported(t, "org.full_export.zip", map[string]any{})
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := archive.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer manifest.Close()
	var basis struct {
		Missing []string `json:"missing_categories"`
		Omitted []string `json:"omitted_fields"`
		Count   int64    `json:"row_count"`
		Files   []struct {
			Name, Category, SHA256 string
			Rows, Bytes            int64
			Columns                []string
		}
	}
	if err := json.NewDecoder(manifest).Decode(&basis); err != nil || basis.Missing == nil || len(basis.Missing) != 0 {
		t.Fatal("incomplete or undisclosed package", basis.Missing, err)
	}
	for _, field := range []string{"employee_names_and_contacts", "document_files_and_ocr", "gps_coordinates_and_routes", "credentials_and_tokens"} {
		if !slices.Contains(basis.Omitted, field) {
			t.Errorf("missing disclosure %s", field)
		}
	}
	expected := strings.Fields("units.csv teams.csv cost_centres.csv employees.csv memberships.csv roles.csv assets.csv assignments.csv reservations.csv checklists.csv meters.csv readings.csv missions.csv trips.csv trip_finishes.csv track_summaries.csv fuelings.csv fueling_reviews.csv internal_fuelings.csv imported_fuelings.csv documents.csv expenses.csv expense_reviews.csv payables.csv payments.csv statements.csv advances.csv budgets.csv maintenance_plans.csv maintenance_occurrences.csv stock_movements.csv parts_stock.csv price_comparisons.csv notifications.csv tanks.csv work_orders.csv findings.csv audit_events.csv")
	if len(archive.File) != len(basis.Files)+1 || len(basis.Files) != len(expected) {
		t.Fatal("missing table or unexpected attachment", len(archive.File), len(basis.Files))
	}
	var total int64
	var last string
	for _, file := range basis.Files {
		if !slices.Contains(expected, file.Name) || file.Name <= last {
			t.Fatalf("unexpected or repeated entry %s", file.Name)
		}
		last = file.Name
		stream, err := archive.Open(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(stream)
		stream.Close()
		sum := sha256.Sum256(b)
		if err != nil || int64(len(b)) != file.Bytes || hex.EncodeToString(sum[:]) != file.SHA256 {
			t.Fatal("file digest", file.Name, err)
		}
		table, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff")))).ReadAll()
		if err != nil || len(table) < 1 || int64(len(table)-1) != file.Rows || !slices.Equal(table[0], file.Columns) {
			t.Fatal("table shape", file.Name, err)
		}
		for _, column := range table[0] {
			if slices.Contains([]string{"account_id", "actor_id", "work_email", "work_phone", "registration_number", "plate", "serial_number", "subject_key", "evidence_json", "original_sha256", "params", "lease_token", "line_lat_e7", "line_lon_e7", "geometry", "reason", "employee_name", "display_name", "link_path", "storage_key"}, column) {
				t.Errorf("private column %s in %s", column, file.Name)
			}
		}
		if bytes.Contains(b, []byte("Another synthetic organization")) {
			t.Fatalf("other organization in %s", file.Name)
		}
		if bytes.Contains(b, []byte("Synthetic private terms")) {
			t.Fatalf("commercial terms in %s", file.Name)
		}
		if file.Name == "price_comparisons.csv" {
			found := false
			for _, row := range table[1:] {
				if row[0] != comparison {
					continue
				}
				found = true
				for field, value := range map[string]string{"reference_source": "NEGOTIATED", "reference_revision": "9", "source_revision_id": source, "station_id": station, "municipality_code": "1234567", "place_rule": "SAME_STATION", "price_condition": "CASH", "reference_condition": "CASH", "coverage_stations": "5", "period_start": "2026-12-01T00:00:00.000000Z", "period_end": "2026-12-08T00:00:00.000000Z", "maximum_age_days": "14", "minimum_coverage": "3", "rounding_rule": "HALF_UP", "effective_unit_price_milli": "6490", "reference_unit_price_milli": "5990", "previous_comparison_id": previous} {
					if index := slices.Index(table[0], field); index < 0 || row[index] != value {
						t.Errorf("missing or incorrect price provenance: %s", field)
					}
				}
			}
			if !found {
				t.Error("missing price comparison")
			}
		}
		if file.Name == "units.csv" {
			inert := false
			for _, unit := range table[1:] {
				if unit[2] == "EXPORT" {
					inert = unit[1] == "'=SUM(1,2)"
				}
			}
			if !inert {
				t.Fatal("missing or executable name in the company package")
			}
		}
		if file.Name == "budgets.csv" && file.Rows < 1 {
			t.Error("the seeded budget is missing")
		}
		total += file.Rows
	}
	if total != basis.Count {
		t.Fatalf("manifest row count %d, found %d", basis.Count, total)
	}
}

// A format with even one unreadable source must refuse the whole transfer.
func TestCompanyPackageRefusesAnIncompleteReadRole(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "fixture")
	fx := legalFixture(t)
	file, err := reportContent(t, fx, intelligencepg.FullOrganizationZIPKind, databaseInstant(t, fx), exports.DefaultLimits())
	unitSchemaCode(t, err, "42501")
	if len(file.Bytes) != 0 || file.Rows != 0 {
		t.Fatal("partial package escaped the failed read")
	}
}

// BR-RPT-001. Exercise the real SQL estimator on either side of the boundary
// and compare the fallback file with its original queue entry.
func TestAccountingCSVInlineLimitAndDurableFallback(t *testing.T) {
	x := payableHTTP(t)
	add := func(n int) {
		t.Helper()
		if err := unitSchemaExec(t, x.legalFixtureState, `INSERT INTO org_payable_statements(
 org_id,id,operation_id,kind,reference_code,period_month,payable_ids_json,total_centavos,settled_centavos,state)
 SELECT $1,gen_random_uuid(),gen_random_uuid(),'CARD_STATEMENT','Synthetic statement','2026-03','[]'::jsonb,100,100,'SETTLED'
 FROM generate_series(1,$2::int)`, x.org, n); err != nil {
			t.Fatal(err)
		}
	}
	request := func() map[string]any {
		body := advanceCommand(t, 0, map[string]any{"kind": "fin.accounting_cash.csv", "parameters": map[string]any{}})
		return x.ask(t, x.owner, "/reports/exports/request", body, 202, "")["export"].(map[string]any)
	}
	drain := func() {
		t.Helper()
		if found, err := x.amends.dispatcher.RunOnce(t.Context()); err != nil || !found {
			t.Fatal("dispatch", found, err)
		}
	}
	add(2000)
	inline := request()
	if inline["state"] != "READY" || inline["row_count"] != float64(2000) {
		t.Fatal("at the ceiling", inline["state"], inline["row_count"])
	}
	drain()
	add(1)
	queued := request()
	if queued["state"] != "QUEUED" || queued["attempts"] != float64(0) || queued["row_count"] != nil || queued["manifest"] != nil {
		t.Fatal("above the ceiling", queued["state"], queued["attempts"])
	}
	drain()
	job := x.ask(t, x.owner, "/reports/exports/"+queued["export_id"].(string)+"/read", map[string]any{}, 200, "")
	if job["state"] != "READY" || job["row_count"] != float64(2001) || job["attempts"] != float64(1) {
		t.Fatal("incomplete fallback", job["state"], job["row_count"], job["attempts"])
	}
}

type snapshotRights struct {
	at         time.Time
	denySecond bool
	checks     int
}

func (r *snapshotRights) CheckRequesterTx(ctx context.Context, tx pgx.Tx, _ kernel.OrgScope, _ exportapp.Requester, _ string, permission permissions.Permission) error {
	r.checks++
	if r.denySecond && permission == "org.settings.manage" {
		return exportapp.ErrRightsLost
	}
	return tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&r.at)
}

func TestAccountingBasisAndDataFollowTheAuthorizationSnapshot(t *testing.T) {
	x := payableHTTP(t)
	rights := &snapshotRights{}
	registry, err := exportapp.NewRegistry(intelligencepg.ExportFormats(x.f.Runtime, rights)...)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{intelligencepg.AccountingCompetenceCSVKind, intelligencepg.AccountingCashCSVKind, intelligencepg.FullOrganizationZIPKind} {
		t.Run(kind, func(t *testing.T) {
			format, ok := registry.Lookup(kind)
			if !ok {
				t.Fatal(kind)
			}
			sink, err := exports.NewSink(exports.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			rights.checks = 0
			rights.denySecond = kind == intelligencepg.FullOrganizationZIPKind
			in := exportapp.ProduceInput{Scope: x.scope, ExportID: onboardingID(t), Requester: exportapp.Requester{AccountID: x.actor.AccountID, MembershipID: x.legalFixtureState.member}, Parameters: []byte("{}"), AsOf: databaseInstant(t, x.legalFixtureState)}
			err = format.Produce(t.Context(), in, sink)
			if rights.denySecond {
				if !errors.Is(err, exportapp.ErrRightsLost) || rights.checks != 2 || sink.Describe("forbidden").Bytes != 0 {
					t.Fatal("second right lost in the reading transaction", err, rights.checks)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			file, err := sink.Result()
			if err != nil {
				t.Fatal(err)
			}
			var basis struct {
				Generated time.Time `json:"generated_at"`
			}
			if err := json.Unmarshal(file.Manifest, &basis); err != nil || rights.at.IsZero() || basis.Generated.Before(rights.at) {
				t.Fatalf("accounting snapshot %v predates rights at %v: %v", basis.Generated, rights.at, err)
			}
		})
	}
}
