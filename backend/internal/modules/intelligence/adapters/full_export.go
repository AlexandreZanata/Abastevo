package adapters

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/jackc/pgx/v5"
)

// fullTables is the public allowlist for the corresponding projections in
// FullExportRows. No generic row serialization or attachment path is used.
type fullTable struct {
	category, name, fields, ordering string
}

var fullTables = []fullTable{
	{"organization_structure", "units.csv", "id name code time_zone state revision", "id"},
	{"organization_structure", "teams.csv", "id name unit_id state revision", "id"},
	{"organization_structure", "cost_centres.csv", "id name code state revision", "id"},
	{"employees", "employees.csv", "id state revision merged_into", "id"},
	{"memberships_and_roles", "memberships.csv", "id employee_id access_model state revision started_at ended_at", "id"},
	{"memberships_and_roles", "roles.csv", "id membership_id role scope_type valid_from valid_to ended_at revision", "id"},
	{"assets", "assets.csv", "id kind category_id name fleet_number usage_basis state revision", "id"},
	{"assets", "assignments.csv", "id asset_id employee_id kind valid_from valid_to end_cause", "asset_id,valid_from,id"},
	{"assets", "reservations.csv", "id asset_id employee_id starts_at ends_at state revision", "starts_at,id"},
	{"assets", "checklists.csv", "id asset_id template_id template_version context outcome occurred_at occurred_submicro", "occurred_at,occurred_submicro,id"},
	{"meters_and_readings", "meters.csv", "id asset_id kind modulus installed_at installed_submicro removed_at removed_submicro", "id"},
	{"meters_and_readings", "readings.csv", "id meter_id segment_id value occurred_at occurred_submicro received_at origin method state", "occurred_at,occurred_submicro,id"},
	{"missions", "missions.csv", "id unit_id asset_id starts_at ends_at state revision assignee_employee_id", "starts_at,id"},
	{"trips", "trips.csv", "id asset_id unit_id cost_centre_id driver_employee_id reporting_day occurred_at occurred_submicro state", "reporting_day,id"},
	{"trips", "trip_finishes.csv", "trip_id occurred_at occurred_submicro end_day reading_id", "end_day,trip_id"},
	{"track_summaries", "track_summaries.csv", "trip_id revision method expected_seconds gap_seconds coverage_permille quality distance_m distance_method processed_at", "trip_id,revision,session_id"},
	{"fuelings", "fuelings.csv", "id asset_id occurred_at occurred_submicro product unit quantity_milli paid_centavos discount_centavos review_state revision", "occurred_at,occurred_submicro,id"},
	{"fuelings", "fueling_reviews.csv", "fueling_id sequence kind state corrected_quantity_milli corrected_paid_centavos recorded_at", "fueling_id,sequence"},
	{"fuelings", "internal_fuelings.csv", "id tank_id asset_id reporting_day occurred_at product unit quantity_milli cost_centavos review_state", "reporting_day,id"},
	{"fuelings", "imported_fuelings.csv", "import_id line_number asset_id occurred_at product unit quantity_milli paid_centavos", "import_id,line_number"},
	{"documents", "documents.csv", "id kind storage_state extraction_state structure_state conference_state reconciliation_state fiscal_state created_at", "created_at,id"},
	{"expenses", "expenses.csv", "id asset_id fueling_id category reporting_day paid_centavos company_centavos review_state revision", "reporting_day,id"},
	{"expenses", "expense_reviews.csv", "expense_id sequence kind state category paid_centavos company_centavos recorded_at", "expense_id,sequence"},
	{"payables_and_payments", "payables.csv", "payable_id supplier_id due_on owed_centavos paid_centavos cancelled", "due_on,payable_id"},
	{"payables_and_payments", "payments.csv", "id payable_id sequence kind amount_centavos paid_on reversed_id recorded_at", "payable_id,sequence"},
	{"payables_and_payments", "statements.csv", "id kind supplier_id period_month total_centavos settled_centavos state revision", "period_month,id"},
	{"payables_and_payments", "advances.csv", "advance_id employee_id given_on given_centavos settled_centavos returned_centavos open_centavos", "given_on,advance_id"},
	{"budgets", "budgets.csv", "id dimension unit_id cost_centre_id asset_id employee_id period_start period_end limit_centavos", "period_start,id"},
	{"maintenance_plans", "maintenance_plans.csv", "id asset_id unit_id cost_centre_id name distance_interval_m hour_interval_s time_interval_days time_interval_months state revision", "id"},
	{"maintenance_plans", "maintenance_occurrences.csv", "id plan_id asset_id sequence state due_odometer_m due_hour_s due_day completed_day work_order_id revision", "plan_id,sequence,id"},
	{"stock_movements", "stock_movements.csv", "id tank_id kind product unit delta_quantity_milli amount_centavos pool_quantity_after_milli pool_value_after_centavos asset_id occurred_at recorded_at", "occurred_at,id"},
	{"stock_movements", "parts_stock.csv", "id unit_id code name unit quantity_milli value_centavos work_order_id revision", "id"},
	{"price_comparisons", "price_comparisons.csv", "id fueling_id fueling_revision methodology_version status insufficiency_reason product unit quantity_milli paid_centavos reference_centavos difference_centavos computed_at reference_source reference_revision source_revision_id station_id municipality_code place_rule price_condition reference_condition coverage_stations period_start period_end maximum_age_days minimum_coverage rounding_rule effective_unit_price_milli reference_unit_price_milli previous_comparison_id age_days capture_version difference_per_unit_milli", "computed_at,id"},
	{"notifications", "notifications.csv", "id kind recipient_count created_at dispatched_at", "created_at,id"},
	{"tanks", "tanks.csv", "id name product unit quantity_milli value_centavos state", "name,id"},
	{"work_orders", "work_orders.csv", "id number asset_id kind state paid_cents", "number,id"},
	{"findings", "findings.csv", "id finding_type asset_id severity state method_version", "created_at,id"},
	{"audit_events", "audit_events.csv", "operation_id action target_type target_id recorded_at", "recorded_at,operation_id"},
}

type packageFile struct {
	Category     string   `json:"category"`
	Name         string   `json:"name"`
	Rows         int64    `json:"rows"`
	Bytes        int64    `json:"bytes"`
	SHA256       string   `json:"sha256"`
	ContentBasis string   `json:"content_basis"`
	Ordering     string   `json:"ordering"`
	Columns      []string `json:"columns"`
}

type byteCount int64

func (c *byteCount) Write(p []byte) (int, error) { *c += byteCount(len(p)); return len(p), nil }

// Only signed integer amounts can begin with a minus sign without escaping.
// A numeric-looking name, plate or other text still gets the inert prefix.
func fullCell(column, raw string) string {
	if strings.HasSuffix(column, "_centavos") || strings.HasSuffix(column, "_milli") || column == "paid_cents" {
		if value, err := strconv.ParseInt(raw, 10, 64); err == nil && strconv.FormatInt(value, 10) == raw {
			return raw
		}
	}
	return domain.InertText(raw)
}

// produceFullZIP streams one ordered result. With READ COMMITTED, independent
// SELECTs could mix a new payment with its old balance. All tables, including
// the company header, therefore come from the same statement snapshot.
func produceFullZIP(ctx context.Context, tx pgx.Tx, sink *domain.Sink, org, exportID, memberID string, asOf time.Time) error {
	// Header + the full ceiling + one row to detect overflow. A smaller per-job
	// ceiling is enforced by the same sink, before the row enters the archive.
	rows, err := tx.Query(ctx, intelligence.FullExportRows, domain.MaxRows+2, org, asOf)
	if err != nil {
		return err
	}
	defer rows.Close()
	var row intelligence.FullExportRowsRow
	next := func() (bool, error) {
		if !rows.Next() {
			return false, rows.Err()
		}
		return true, rows.Scan(&row.TableNumber, &row.Ordinal, &row.Cells)
	}
	ok, err := next()
	if err != nil {
		return err
	}
	if !ok || row.TableNumber != 0 || row.Ordinal != 0 || len(row.Cells) != 3 {
		return domain.ErrInvalid
	}
	orgName, zone, generated := row.Cells[0], row.Cells[1], row.Cells[2]
	if _, err := time.Parse(time.RFC3339Nano, generated); err != nil {
		return domain.ErrInvalid
	}
	ok, err = next()
	if err != nil {
		return err
	}
	zw := zip.NewWriter(sink)
	create := func(name string) (io.Writer, error) {
		return zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: asOf.UTC()})
	}
	files := make([]packageFile, 0, len(fullTables))
	for i, spec := range fullTables {
		index := int32(i + 1)
		entry, err := create(spec.name)
		if err != nil {
			return err
		}
		digest, size := sha256.New(), byteCount(0)
		out := io.MultiWriter(entry, digest, &size)
		if _, err := io.WriteString(out, domain.ByteOrderMark); err != nil {
			return err
		}
		table := csv.NewWriter(out)
		file := packageFile{Category: spec.category, Name: spec.name, Ordering: spec.ordering, Columns: strings.Fields(spec.fields), ContentBasis: "All rows visible in the single statement snapshot at generated_at."}
		if spec.name == "audit_events.csv" {
			file.ContentBasis = "Every event recorded at or before as_of, oldest first."
		}
		if err := table.Write(file.Columns); err != nil {
			return err
		}
		for ok && row.TableNumber == index {
			if row.Ordinal != file.Rows+1 || len(row.Cells) != len(file.Columns) {
				return domain.ErrInvalid
			}
			if err := sink.CountRow(); err != nil {
				return err
			}
			for j, c := range row.Cells {
				row.Cells[j] = fullCell(file.Columns[j], c)
			}
			if err := table.Write(row.Cells); err != nil {
				return err
			}
			file.Rows++
			ok, err = next()
			if err != nil {
				return err
			}
		}
		if ok && row.TableNumber <= index {
			return domain.ErrInvalid
		}
		table.Flush()
		if err := table.Error(); err != nil {
			return err
		}
		file.Bytes = int64(size)
		file.SHA256 = hex.EncodeToString(digest.Sum(nil))
		files = append(files, file)
	}
	if ok {
		return domain.ErrInvalid
	}
	slices.SortFunc(files, func(a, b packageFile) int { return strings.Compare(a.Name, b.Name) })
	raw, err := json.MarshalIndent(map[string]any{
		"schema": "orgexport.full_zip.v2", "kind": FullOrganizationZIPKind, "export_id": exportID,
		"organization_id": org, "organization_name": orgName, "organization_time_zone": zone,
		"requester_membership_id": memberID, "filters": map[string]any{},
		"review_basis": "INCLUDES_PENDING", "review_basis_label": "inclui pendentes",
		"as_of": asOf.UTC().Format(time.RFC3339Nano), "generated_at": generated,
		"row_count": sink.Rows(), "files": files, "missing_categories": []string{},
		"omitted_fields": []string{"account_and_device_identifiers", "employee_names_and_contacts", "document_files_and_ocr", "vehicle_plates_and_serial_numbers", "gps_coordinates_and_routes", "notification_recipients_and_bodies", "free_text_notes", "free_form_commercial_terms", "credentials_and_tokens"},
	}, "", "  ")
	if err != nil {
		return err
	}
	manifest, err := create(domain.ListManifestName)
	if err != nil {
		return err
	}
	if _, err := manifest.Write(raw); err != nil {
		return err
	}
	return zw.Close()
}
