//go:build integration

package modulehealth

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// companyFact is one check on two companies. The healthy rows are states that the
// product reaches when everything works; the broken rows break the rule rows times
// (once when it is zero) in each company.
type companyFact struct {
	check, name     string
	healthy, broken []string
	rows            int64
}

// In the rows {org} is the company and #123 is an id of that company.
var companyRowID = regexp.MustCompile(`#(\d+)`)

func companyRows(sql string, number int, org string) string {
	sql = strings.ReplaceAll(sql, "{org}", "'"+org+"'::uuid")
	return companyRowID.ReplaceAllStringFunc(sql, func(id string) string {
		row, _ := strconv.Atoi(id[1:])
		return fmt.Sprintf("'%d0000000-0000-4000-8000-%012d'::uuid", number+1, row)
	})
}

// Everything that the rows of a fact refer to: #1 employee, #2 member, #3 account,
// #4 vehicle, #6 role, #7 operation.
var companyBase = []string{
	`INSERT INTO accounts (id, alias, status) VALUES (#3, 'owner-' || #3, 'active')`,
	`INSERT INTO org_platform_index (org_id, state) VALUES ({org}, 'ACTIVE') ON CONFLICT (org_id) DO UPDATE SET state = 'ACTIVE'`,
	`UPDATE organizations SET has_snapshot = true, display_name = 'Empresa', time_zone = 'America/Sao_Paulo', kind_tags = ARRAY['CARRIER'],
	 state = 'ACTIVE', suspension_reason = '', updated_at = now() - interval '40 days' WHERE org_id = {org}`,
	`INSERT INTO org_employee_identities (org_id, id, state) VALUES ({org}, #1, 'ACTIVE')`,
	`INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, created_at, started_at)
	 VALUES ({org}, #2, #1, #3, 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '40 days', now() - interval '39 days')`,
	`INSERT INTO org_role_assignments (org_id, id, membership_id, role, scope_type, scope_target, valid_from, assigned_by, reason)
	 VALUES ({org}, #6, #2, 'OWNER', 'ORG', {org}, now() - interval '39 days', #2, 'seed')`,
	`INSERT INTO org_asset_categories (org_id, id, label) VALUES ({org}, #5, 'Caminhao')`,
	vehicle(4, "ACTIVE"),
	`INSERT INTO org_audit_events (org_id, operation_id, actor_id, action, target_type, target_id, request_hash)
	 VALUES ({org}, #7, #2, 'test.seed', 'organization', {org}, repeat('0', 64))`,
}

func vehicle(id int, state string) string {
	return fmt.Sprintf(`INSERT INTO org_assets (org_id, id, kind, category_id, name, fleet_key, plate_key, usage_basis, state, revision, disposal_kind, disposed_at, disposal_reason)
	 SELECT {org}, #%d, 'VEHICLE', #5, 'V%d', 'F%d', 'ABC%04d', 'DISTANCE', s, 1, CASE WHEN s = 'DISPOSED' THEN 'SALE' END,
	 CASE WHEN s = 'DISPOSED' THEN now() - interval '1 day' END, CASE WHEN s = 'DISPOSED' THEN 'vendido' END FROM (VALUES ('%s')) v (s)`, id, id, id, id, state)
}

func reservation(id, asset int, state, starts, ends string) string {
	return fmt.Sprintf(`INSERT INTO org_asset_reservations (org_id, id, asset_id, purpose, starts_at, ends_at, no_show_tolerance, state, revision,
	 operation_id, requested_by, confirm_operation_id, confirmed_by, confirmed_at, end_cause, ended_at)
	 SELECT {org}, #%d, #%d, 'viagem', now() + interval '%s', now() + interval '%s', 3600, s, 1, #%d, #2,
	 CASE WHEN s = 'CONFIRMED' THEN #7 END, CASE WHEN s = 'CONFIRMED' THEN #2 END, CASE WHEN s = 'CONFIRMED' THEN now() - interval '9 days' END,
	 CASE WHEN s = 'EXPIRED' THEN 'TIME' ELSE '' END, CASE WHEN s = 'EXPIRED' THEN now() END FROM (VALUES ('%s')) v (s)`,
		id, asset, starts, ends, id+1000, state)
}

func trip(id, asset int, state string) string {
	return fmt.Sprintf(`INSERT INTO org_trips (org_id, id, operation_id, payload_digest, asset_id, driver_employee_id, author_membership_id, author_employee_id,
	 enrollment_id, occurred_at, occurred_submicro, entry_zone, device_offset_seconds, reporting_day, reporting_zone, reporting_source, state, missing_reading_reason)
	 VALUES ({org}, #%d, #%d, 'sha256:' || repeat('a', 64), #%d, #1, #2, #1, #2, now() - interval '200 days', 0, 'America/Sao_Paulo', -10800,
	 current_date - 200, 'America/Sao_Paulo', 'organization', '%s', 'sem hodometro')`, id, id+1000, asset, state)
}

// track is a finished trip and its recording; raw says that the raw points exist.
func track(id, asset, endedDaysAgo int, raw bool) []string {
	rows := []string{trip(id, asset, "COMPLETED"),
		fmt.Sprintf(`INSERT INTO org_trip_finishes (org_id, trip_id, operation_id, payload_digest, author_membership_id, enrollment_id, occurred_at,
		 occurred_submicro, entry_zone, device_offset_seconds, missing_reading_reason, end_day)
		 VALUES ({org}, #%d, #%d, 'sha256:' || repeat('b', 64), #2, #2, now() - interval '%d days', 0, 'America/Sao_Paulo', -10800, 'sem hodometro', current_date)`,
			id, id+2000, endedDaysAgo),
		fmt.Sprintf(`INSERT INTO org_tracking_sessions (org_id, id, trip_id, owner_membership_id, policy, policy_revision, operation_id, opened_at)
		 VALUES ({org}, #%d, #%d, #2, 'OPTIONAL', 1, #%d, now() - interval '200 days')`, id+3000, id, id+4000)}
	if raw {
		rows = append(rows, fmt.Sprintf(`INSERT INTO org_tracking_segments (org_id, operation_id, payload_digest, session_id, trip_id, seq, author_membership_id,
		 enrollment_id, source, base_at, collected_at, lat_e7, lon_e7, accuracy_m, speed_cm_s, bearing_deg, coarse, received_count, stored_count, duplicate_count,
		 outside_session_count, mock_count, dropped_accuracy, dropped_stale, dropped_jump, dropped_mock)
		 VALUES ({org}, #%d, 'sha256:' || repeat('c', 64), #%d, #%d, 1, #2, #2, 'PHONE', now() - interval '200 days',
		 '{}', '{}', '{}', '{}', '{}', '{}', '{}', 1, 0, 1, 0, 0, 0, 0, 0, 0)`, id+5000, id+3000, id))
	}
	return rows
}

// hold is a legal hold, or its release, on a category, a trip or a vehicle.
func hold(id int, category, target string, active bool, ago string) string {
	return fmt.Sprintf(`INSERT INTO org_retention_and_holds (org_id, id, operation_id, record_kind, category, target_id, hold_active, state, reason, created_at)
	 VALUES ({org}, #%d, #%d, 'LEGAL_HOLD', '%s', %s, %t, 'ACTIVE', 'processo', now() - interval '%s')`, id, id+1000, category, target, active, ago)
}

func expense(id int, payer string, company int) string {
	return fmt.Sprintf(`INSERT INTO org_expenses (org_id, id, origin_kind, source_id, source_revision, operation_id, payload_digest, asset_id, author_membership_id,
	 author_employee_id, enrollment_id, category, paid_centavos, company_centavos, payer, occurred_at, occurred_submicro, entry_zone, device_offset_seconds,
	 reporting_day, reporting_zone, reporting_source, review_state, revision)
	 VALUES ({org}, #%d, 'DIRECT', #%d, 1, #%d, 'sha256:' || repeat('d', 64), #4, #2, #1, #2, 'TOLL', 9000, %d, '%s', now(), 0, 'America/Sao_Paulo', -10800,
	 current_date, 'America/Sao_Paulo', 'organization', 'SUBMITTED', 1)`, id, id, id+1000, company, payer)
}

// fueledExpense is the cost of a fueling whose amount a manager corrected.
func fueledExpense(id int, payer string, recorded, corrected int) []string {
	return []string{fmt.Sprintf(`INSERT INTO org_expenses (org_id, id, origin_kind, source_id, fueling_id, source_revision, operation_id, payload_digest, asset_id,
	 author_membership_id, author_employee_id, enrollment_id, category, paid_centavos, company_centavos, payer, occurred_at, occurred_submicro, entry_zone,
	 device_offset_seconds, reporting_day, reporting_zone, reporting_source, review_state, revision)
	 VALUES ({org}, #%d, 'FUELING', #%d, #%d, 1, #%d, 'sha256:' || repeat('d', 64), #4, #2, #1, #2, 'FUEL', %d, %d, '%s', now(), 0, 'America/Sao_Paulo', -10800,
	 current_date, 'America/Sao_Paulo', 'organization', 'SUBMITTED', 1)`, id, id+6000, id+6000, id+1000, recorded, recorded, payer),
		fmt.Sprintf(`INSERT INTO org_fueling_review_entries (org_id, fueling_id, sequence, kind, revision, state, reason, actor_membership_id, operation_id,
	 corrected_quantity, corrected_paid_centavos, corrected_fill)
	 VALUES ({org}, #%d, 2, 'RESUBMIT', 2, 'SUBMITTED', '', #2, #%d, 10000, %d, 'FULL')`, id+6000, id+7000, corrected)}
}

func expenseReview(expense, sequence int, payer string, company int) string {
	return fmt.Sprintf(`INSERT INTO org_expense_review_entries (org_id, expense_id, sequence, revision, kind, state, reason, actor_membership_id, operation_id,
	 category, payer, paid_centavos, company_centavos)
	 VALUES ({org}, #%d, %d, 1, 'APPROVE', 'APPROVED', '', #2, #%d, 'TOLL', '%s', 90000, %d)`, expense, sequence, expense*10+sequence+100000, payer, company)
}

func reimbursement(expense, sequence, id int, kind string, amount int, reversed string) string {
	return fmt.Sprintf(`INSERT INTO org_reimbursement_entries (org_id, expense_id, sequence, id, kind, amount_centavos, paid_on, method, note, reversed_id, actor_membership_id)
	 VALUES ({org}, #%d, %d, #%d, '%s', %d, current_date, 'PIX', 'nota', %s, #2)`, expense, sequence, id, kind, amount, reversed)
}

func advance(advance, id int, kind string, amount int, reversed string) string {
	return fmt.Sprintf(`INSERT INTO org_advance_entries (org_id, id, advance_id, kind, employee_id, payment_id, reversed_id, amount_centavos, happened_on, method, note, actor_membership_id)
	 SELECT {org}, #%d, #%d, k, CASE WHEN k = 'GIVEN' THEN #1 END, CASE WHEN k = 'SETTLEMENT' THEN #%d END, %s, %d, current_date, 'PIX', 'nota', #2
	 FROM (VALUES ('%s')) v (k)`, id, advance, id, reversed, amount, kind)
}

func payable(payable, sequence int, kind string, amount int) string {
	if kind == "RECORDED" {
		return fmt.Sprintf(`INSERT INTO org_payable_entries (org_id, payable_id, sequence, id, kind, supplier_id, document_number, due_on, line_count, note, actor_membership_id)
		 VALUES ({org}, #%d, 1, #%d, 'RECORDED', #90, 'NF', current_date, 1, '', #2)`, payable, payable)
	}
	reversed, method, day, value := "NULL::uuid", "'PIX'", "current_date", fmt.Sprint(amount)
	switch kind {
	case "REVERSAL":
		reversed, method = fmt.Sprintf("#%d", payable*10+sequence-1), "'PIX'"
	case "CANCELLATION":
		method, day, value = "NULL", "NULL::date", "NULL::bigint"
	}
	return fmt.Sprintf(`INSERT INTO org_payable_entries (org_id, payable_id, sequence, id, kind, amount_centavos, paid_on, method, note, reversed_id, actor_membership_id)
	 VALUES ({org}, #%d, %d, #%d, '%s', %s, %s, %s, 'nota', %s, #2)`, payable, sequence, payable*10+sequence, kind, value, day, method, reversed)
}

func document(id int, state, age string) string {
	return fmt.Sprintf(`INSERT INTO org_documents (org_id, id, kind, data_mode, operation_id, created_by, original_sha256, original_bytes, original_type, storage_state,
	 storage_revision, extraction_state, extraction_revision, structure_state, structure_revision, conference_state, conference_revision, reconciliation_state,
	 fiscal_state, fiscal_revision, created_at)
	 VALUES ({org}, #%d, 'RECEIPT', 'SYNTHETIC', #%d, #2, repeat('d', 64), 1024, 'image/jpeg', '%s', 1, 'NONE', 1, 'NOT_APPLICABLE', 1, 'UNCONFERRED', 1,
	 'UNALLOCATED', 'NOT_CONSULTED', 1, now() - interval '%s')`, id, id+1000, state, age)
}

func job(id int, kind, status, dedupe, age string) string {
	return fmt.Sprintf(`INSERT INTO job_queue (id, kind, status, dedupe_key, created_at) VALUES (#%d, '%s', '%s', %s, now() - interval '%s')`, id, kind, status, dedupe, age)
}

func workOrder(id int, state string, open bool) string {
	return fmt.Sprintf(`INSERT INTO org_work_orders (org_id, id, operation_id, asset_id, kind, description, state, requester_membership_id, hold_open)
	 VALUES ({org}, #%d, #%d, #4, 'CORRECTIVE', 'freio', '%s', #2, %t)`, id, id+1000, state, open)
}

func tank(id, quantity int) string {
	return fmt.Sprintf(`INSERT INTO org_fuel_tanks (org_id, id, name, product, unit, capacity_milli, quantity_milli)
	 VALUES ({org}, #%d, 'Tanque %d', 'DIESEL_S10', 'L', 1000000, %d)`, id, id, quantity)
}

func movement(id, tank int, kind string, delta int) string {
	return fmt.Sprintf(`INSERT INTO org_fuel_tank_movements (org_id, id, operation_id, tank_id, kind, product, unit, delta_quantity_milli, amount_centavos,
	 pool_quantity_after_milli, pool_value_after_centavos, reason, author_membership_id, occurred_at)
	 VALUES ({org}, #%d, #%d, #%d, '%s', 'DIESEL_S10', 'L', %d, 100, 0, 0, 'nota', #2, now())`, id, id+1000, tank, kind, delta)
}

func routePlan(id, owner int, engine string) string {
	source, computation := "MANUAL", "NULL::uuid"
	if engine != "" {
		source, computation = "ENGINE", engine
	}
	return fmt.Sprintf(`INSERT INTO org_route_plans (org_id, id, owner_kind, owner_id, revision, waypoints, planned_distance_m, planned_distance_source, computation_id)
	 VALUES ({org}, #%d, 'TRIP', #%d, 1, '[{"lat":-23.5,"lon":-46.6},{"lat":-23.6,"lon":-46.7}]', 1000, '%s', %s)`, id, owner, source, computation)
}

func finding(id int, state, assigned, escalated, age, updated string) string {
	return fmt.Sprintf(`INSERT INTO org_findings (org_id, id, finding_type, subject_key, severity, state, title, non_proof_note, decision_reason, assigned_membership_id,
	 escalated_at, created_at, updated_at)
	 VALUES ({org}, #%d, 'FT-001', 'assunto-%d', 'MEDIUM', '%s', 'Achado', 'Nao prova', 'motivo', %s, %s, now() - interval '%s', now() - interval '%s')`,
		id, id, state, assigned, escalated, age, updated)
}

func export(id int, state, ended string, object bool, deleted string) string {
	sha, bytes := "NULL", "NULL::bigint"
	if object {
		sha, bytes = "repeat('a', 64)", "512"
	}
	return fmt.Sprintf(`INSERT INTO org_export_jobs (org_id, id, operation_id, requester_account_id, requester_membership_id, kind, parameters, parameters_digest, request_hash,
	 media_type, row_limit, byte_limit, time_limit_ms, retention_seconds, max_attempts, state, attempts, object_sha256, object_bytes, row_count, requested_at, as_of,
	 updated_at, ready_at, expires_at, expired_at, failed_at, failure_code, object_deleted_at)
	 SELECT {org}, #%d, #%d, #3, #2, 'report.cost_summary', '{}', repeat('e', 64), repeat('f', 64), 'text/csv', 1000, 1000, 1000, 86400, 3, s, 1, %s, o, o,
	 t - interval '3 days', t - interval '3 days', CASE WHEN s = 'READY' THEN t - interval '1 day' ELSE t END,
	 CASE WHEN s IN ('READY', 'EXPIRED') THEN t - interval '1 day' END, CASE WHEN s IN ('READY', 'EXPIRED') THEN t END, CASE WHEN s = 'EXPIRED' THEN t END,
	 CASE WHEN s = 'FAILED' THEN t END, CASE WHEN s = 'FAILED' THEN 'EXPORT_TOO_LARGE' END, %s
	 FROM (VALUES ('%s', now() - interval '%s', %s)) v (s, t, o)`, id, id+1000, sha, deleted, state, ended, bytes)
}

func scheduledRun(day, export int, state string) string {
	return fmt.Sprintf(`INSERT INTO org_report_schedule_runs (org_id, schedule_id, period_start, period_end, recipient_membership_id, state, reason_code, export_job_id, created_at)
	 SELECT {org}, #80, current_date - %d, current_date, #2, s, CASE WHEN s = 'FAILED' THEN 'EXPORT_FAILED' ELSE '' END, #%d, now() - interval '5 days' FROM (VALUES ('%s')) v (s)`, day, export, state)
}

func webhook(id int, outcome string) string {
	return fmt.Sprintf(`INSERT INTO org_webhook_deliveries (org_id, id, connection_id, operation_id, job_id, connection_revision, outcome)
	 VALUES ({org}, #%d, #70, #%d, #%d, 1, '%s')`, id, id+1000, id+2000, outcome)
}

func notice(id int, age, dispatched string) string {
	return fmt.Sprintf(`INSERT INTO org_notification_requests (org_id, id, idempotency_key, source_event_id, source_event_name, source_target_type, source_target_id,
	 kind, template, params, content_hash, recipient_count, created_at, dispatched_at)
	 VALUES ({org}, #%d, 'k%d', #7, 'org.test.created', 'organization', {org}, 'org.notice', 'org.notice', '{}', repeat('a', 64), 1, now() - interval '%s', %s)`,
		id, id, age, dispatched)
}

func redemption(id int, state string, quantity, total int) []string {
	return []string{
		fmt.Sprintf(`INSERT INTO org_fuel_authorizations (org_id, id, agreement_id, station_id, employee_id, fuel_product, unit, max_quantity_milli, max_centavos,
		 valid_until, code_hash, state, issued_by_membership_id)
		 VALUES ({org}, #%d, #61, #62, #1, 'GASOLINE_REGULAR', 'L', 50000, 30000, now() + interval '1 hour', md5('%d-' || {org}) || md5('b'), '%s', #2)`, id, id, state),
		fmt.Sprintf(`INSERT INTO org_fuel_redemptions (org_id, id, authorization_id, agreement_id, station_id, employee_id, fuel_product, unit, quantity_milli,
		 price_milli_brl, total_centavos, operation_id, confirmed_by_account_id)
		 VALUES ({org}, #%d, #%d, #61, #62, #1, 'GASOLINE_REGULAR', 'L', %d, 5000, %d, #%d, #3)`, id+1000, id, quantity, total, id+2000),
	}
}

func rows(lists ...any) (all []string) {
	for _, one := range lists {
		switch one := one.(type) {
		case string:
			all = append(all, one)
		case []string:
			all = append(all, one...)
		}
	}
	return all
}

const suspended = `UPDATE organizations SET state = 'SUSPENDED', suspension_reason = 'BILLING' WHERE org_id = {org}`

var companyFacts = []companyFact{
	{
		check:   "company-access/no-owner",
		healthy: rows(`UPDATE org_role_assignments SET valid_to = now() + interval '1 day' WHERE org_id = {org}`),
		broken:  rows(`UPDATE org_role_assignments SET ended_at = now(), revision = 2 WHERE org_id = {org}`),
	}, {
		check: "company-access/closure-overdue",
		healthy: rows(`INSERT INTO org_closure_requests (org_id, operation_id, job_id, archive_revision, requested_at, closes_at, state)
		 VALUES ({org}, #7, #81, 2, now() - interval '10 days', now() + interval '1 day', 'PENDING')`),
		broken: rows(`UPDATE org_closure_requests SET requested_at = now() - interval '20 days', closes_at = now() - interval '1 day' WHERE org_id = {org}`),
	}, {
		check: "company-access/erased-member-active",
		healthy: rows(`INSERT INTO accounts (id, alias, status) VALUES (#33, 'gone-' || #33, 'deleted')`,
			`INSERT INTO org_employee_identities (org_id, id, state) VALUES ({org}, #31, 'ACTIVE')`),
		broken: rows(`INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, created_at, started_at)
		 VALUES ({org}, #32, #31, #33, 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '3 days', now() - interval '2 days')`),
	}, {
		// An ended membership also gives the account up.
		check: "company-access/erased-member-active", name: "a membership that had ended",
		healthy: rows(`INSERT INTO accounts (id, alias, status) VALUES (#33, 'gone-' || #33, 'deleted')`,
			`INSERT INTO org_employee_identities (org_id, id, state) VALUES ({org}, #31, 'TERMINATED')`),
		broken: rows(`INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, end_reason, created_at, started_at, ended_at)
			 VALUES ({org}, #32, #31, #33, 'EXISTING_ACCOUNT', 'ENDED', 'LEFT', now() - interval '3 days', now() - interval '2 days', now() - interval '1 day')`),
	}, {
		check:   "company-people/terminated-still-linked",
		healthy: rows(`INSERT INTO org_employee_identities (org_id, id, state) VALUES ({org}, #31, 'TERMINATED')`),
		broken: rows(`INSERT INTO accounts (id, alias, status) VALUES (#33, 'left-' || #33, 'active')`,
			`INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, created_at, started_at)
			 VALUES ({org}, #32, #31, #33, 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '3 days', now() - interval '2 days')`),
	}, {
		check: "company-fleet/reservation-overdue",
		healthy: rows(vehicle(40, "DISPOSED"),
			reservation(101, 4, "REQUESTED", "2 days", "3 days"),
			reservation(102, 4, "CONFIRMED", "-30 minutes", "2 hours"),
			reservation(103, 40, "EXPIRED", "-9 days", "-8 days")),
		broken: rows(
			// Never confirmed and already started, and nobody came: both have days left.
			reservation(104, 4, "REQUESTED", "-2 days", "5 days"),
			reservation(105, 40, "CONFIRMED", "-1 day", "4 days"),
			reservation(106, 40, "CONFIRMED", "20 days", "21 days")),
		rows: 3,
	}, {
		check: "company-fuelings/redemption-mismatch",
		healthy: rows(`INSERT INTO directory_stations (id, display_name, municipality_code, state) VALUES (#62, 'Posto', '5103403', 'MT')`,
			`INSERT INTO org_station_agreements (org_id, id, station_id, org_label, state, valid_from, valid_until, proposed_by_membership_id, decided_by_account_id, decided_at)
			 VALUES ({org}, #61, #62, 'Empresa', 'ACTIVE', now() - interval '1 day', now() + interval '1 day', #2, #3, now() - interval '1 day')`,
			redemption(111, "REDEEMED", 10000, 5000)),
		broken: rows(redemption(112, "ISSUED", 10000, 5000), redemption(113, "REDEEMED", 62000, 31000)),
		rows:   2,
	}, {
		// Undoing a settlement is the reversal of its payment (B-BR-EMP-774): the
		// amount is open again and another cost uses it.
		check: "company-finance/advances-over-settled",
		healthy: rows(expense(121, "EMPLOYEE", 8000), expense(122, "EMPLOYEE", 8000),
			advance(131, 131, "GIVEN", 10000, "NULL::uuid"), advance(131, 132, "SETTLEMENT", 8000, "NULL::uuid"),
			reimbursement(121, 1, 132, "PAYMENT", 8000, "NULL::uuid"), reimbursement(121, 2, 133, "REVERSAL", 8000, "#132"),
			advance(131, 134, "SETTLEMENT", 7000, "NULL::uuid"), reimbursement(122, 1, 134, "PAYMENT", 7000, "NULL::uuid"),
			advance(131, 135, "RETURN", 3000, "NULL::uuid"),
			advance(141, 141, "GIVEN", 5000, "NULL::uuid"), advance(141, 142, "REVERSAL", 5000, "#141")),
		broken: rows(advance(151, 151, "GIVEN", 10000, "NULL::uuid"), advance(151, 152, "RETURN", 15000, "NULL::uuid")),
	}, {
		// A payment follows what was owed on its day; a later correction leaves it
		// above or below the amount of the first record (B-BR-EMP-668).
		check: "company-finance/reimbursements-overpaid",
		healthy: rows(
			expense(121, "EMPLOYEE", 5000), expenseReview(121, 2, "EMPLOYEE", 12000), reimbursement(121, 1, 161, "PAYMENT", 12000, "NULL::uuid"),
			expense(122, "COMPANY", 5000), expenseReview(122, 2, "EMPLOYEE", 5000), reimbursement(122, 1, 162, "PAYMENT", 5000, "NULL::uuid"),
			expense(123, "EMPLOYEE", 5000), expenseReview(123, 2, "EMPLOYEE", 5000), reimbursement(123, 1, 163, "PAYMENT", 5000, "NULL::uuid"), expenseReview(123, 3, "EMPLOYEE", 1000),
			fueledExpense(126, "EMPLOYEE", 5000, 7000), reimbursement(126, 1, 166, "PAYMENT", 7000, "NULL::uuid")),
		broken: rows(
			expense(124, "EMPLOYEE", 5000), reimbursement(124, 1, 164, "PAYMENT", 5001, "NULL::uuid"),
			expense(125, "COMPANY", 5000), reimbursement(125, 1, 165, "PAYMENT", 100, "NULL::uuid")),
		rows: 2,
	}, {
		check: "company-finance/payables-overpaid",
		healthy: rows(`INSERT INTO org_suppliers (org_id, id, kinds, name, created_by) VALUES ({org}, #90, ARRAY['OTHER'], 'Fornecedor', #2)`,
			expense(121, "COMPANY", 5000), expenseReview(121, 2, "COMPANY", 12000), expense(122, "COMPANY", 5000),
			payable(171, 1, "RECORDED", 0), `INSERT INTO org_payable_lines (org_id, payable_id, position, expense_id) VALUES ({org}, #171, 1, #121)`,
			payable(171, 2, "PAYMENT", 12000),
			payable(172, 1, "RECORDED", 0), `INSERT INTO org_payable_lines (org_id, payable_id, position, expense_id) VALUES ({org}, #172, 1, #122)`,
			payable(172, 2, "PAYMENT", 5000), payable(172, 3, "REVERSAL", 5000), payable(172, 4, "CANCELLATION", 0),
			fueledExpense(127, "COMPANY", 5000, 7000), payable(174, 1, "RECORDED", 0),
			`INSERT INTO org_payable_lines (org_id, payable_id, position, expense_id) VALUES ({org}, #174, 1, #127)`, payable(174, 2, "PAYMENT", 7000)),
		broken: rows(expense(123, "COMPANY", 5000),
			payable(173, 1, "RECORDED", 0), `INSERT INTO org_payable_lines (org_id, payable_id, position, expense_id) VALUES ({org}, #173, 1, #123)`,
			payable(173, 2, "PAYMENT", 5001)),
	}, {
		// Without a document bucket the job of an upload waits and says nothing.
		check: "company-documents/upload-stuck",
		healthy: rows(document(181, "UPLOADING", "30 hours"), document(182, "RECEIVED", "1 hour"), document(183, "STORED", "90 days"),
			job(191, "org-document-safety", "queued", "'org-document-safety:expiry:' || {org} || ':' || #181", "30 hours")),
		broken: rows(document(184, "RECEIVED", "30 hours"),
			job(192, "org-document-safety", "done", "'org-document-safety:check:' || {org} || ':' || #184", "30 hours")),
	}, {
		// Completing a work order does not give the vehicle back (BR-MAINT-034).
		check:   "company-maintenance/hold-after-close",
		healthy: rows(workOrder(201, "COMPLETED", true), workOrder(202, "IN_EXECUTION", true), workOrder(203, "CANCELLED", false)),
		broken:  rows(workOrder(204, "CANCELLED", true)),
	}, {
		check: "company-stock/tank-balance-mismatch",
		healthy: rows(tank(211, 0), tank(212, 6500), movement(221, 212, "RECEIPT", 10000), movement(222, 212, "DISPENSE", -3000),
			movement(223, 212, "ADJUSTMENT", -500)),
		broken: rows(`UPDATE org_fuel_tanks SET quantity_milli = 7000 WHERE org_id = {org} AND id = #212`),
	}, {
		check: "company-routes/plan-owner-missing",
		healthy: rows(trip(231, 4, "IN_PROGRESS"), routePlan(241, 231, "#251"),
			`INSERT INTO org_route_computations (org_id, id, owner_kind, owner_id, plan_revision, engine_id, map_data_version, profile, kind, distance_m,
			 duration_seconds, line_lat_e7, line_lon_e7, computed_at)
			 VALUES ({org}, #251, 'TRIP', #231, 1, 'valhalla', 'v1', 'CAR', 'PLANNING', 1000, 60, '{}', '{}', now())`),
		broken: rows(routePlan(242, 232, "")),
	}, {
		check: "company-reports/schedule-run-stuck",
		healthy: rows(`INSERT INTO org_report_schedules (org_id, id, operation_id, owner_membership_id, report_kind, cadence, state)
			 VALUES ({org}, #80, #7, #2, 'COST_SUMMARY', 'DAILY', 'ACTIVE')`,
			job(261, "org-report-schedule", "done", "'schedule:org-report-schedule:' || {org}", "10 minutes"),
			// The file ended a moment ago, although the run was asked for days ago.
			export(271, "FAILED", "20 minutes", false, "NULL::timestamptz"), scheduledRun(1, 271, "REQUESTED"),
			export(272, "FAILED", "4 days", false, "NULL::timestamptz"), scheduledRun(2, 272, "FAILED")),
		broken: rows(export(273, "FAILED", "2 days", false, "NULL::timestamptz"), scheduledRun(3, 273, "REQUESTED")),
	}, {
		// The job visits only the active companies (B-BR-EMP-857).
		check: "company-reports/schedule-run-stuck", name: "a suspended company",
		healthy: rows(suspended, `INSERT INTO org_report_schedules (org_id, id, operation_id, owner_membership_id, report_kind, cadence, state)
			 VALUES ({org}, #80, #7, #2, 'COST_SUMMARY', 'DAILY', 'ACTIVE')`,
			job(261, "org-report-schedule", "done", "'schedule:org-report-schedule:' || {org}", "10 minutes"),
			export(273, "FAILED", "2 days", false, "NULL::timestamptz"), scheduledRun(3, 273, "REQUESTED")),
	}, {
		check: "company-reports/findings-overdue-unescalated",
		healthy: rows(job(281, "org-finding-escalation", "done", "'schedule:org-finding-escalation:' || {org}", "3 hours"),
			finding(291, "OPEN", "#2", "NULL::timestamptz", "30 days", "30 days"),
			finding(292, "OPEN", "NULL::uuid", "now() - interval '15 days'", "30 days", "15 days"),
			finding(293, "OPEN", "NULL::uuid", "NULL::timestamptz", "14 days", "14 days"),
			// Released by the member who had it, after the run of today.
			finding(294, "OPEN", "NULL::uuid", "NULL::timestamptz", "30 days", "1 hour"),
			finding(295, "EXPLAINED", "NULL::uuid", "NULL::timestamptz", "30 days", "20 days")),
		broken: rows(finding(296, "OPEN", "NULL::uuid", "NULL::timestamptz", "20 days", "20 days")),
	}, {
		check: "company-reports/findings-overdue-unescalated", name: "a suspended company",
		healthy: rows(suspended, job(281, "org-finding-escalation", "done", "'schedule:org-finding-escalation:' || {org}", "3 hours"),
			finding(296, "OPEN", "NULL::uuid", "NULL::timestamptz", "20 days", "20 days")),
	}, {
		// Without anybody to tell, the job leaves them unmarked (B-BR-EMP-852).
		check: "company-reports/findings-overdue-unescalated", name: "nobody to tell",
		healthy: rows(`UPDATE accounts SET status = 'suspended' WHERE id = #3`,
			job(281, "org-finding-escalation", "done", "'schedule:org-finding-escalation:' || {org}", "3 hours"),
			finding(296, "OPEN", "NULL::uuid", "NULL::timestamptz", "20 days", "20 days")),
	}, {
		check: "company-integrations/expired-exports-retained",
		healthy: rows(export(301, "EXPIRED", "5 days", true, "now() - interval '5 days'"), export(302, "READY", "-1 day", true, "NULL::timestamptz"),
			export(303, "READY", "1 hour", true, "NULL::timestamptz"), export(304, "FAILED", "5 days", false, "NULL::timestamptz"),
			export(305, "FAILED", "5 days", true, "now() - interval '5 days'")),
		broken: rows(export(306, "READY", "1 day", true, "NULL::timestamptz"), export(307, "EXPIRED", "1 day", true, "NULL::timestamptz"),
			export(308, "FAILED", "1 day", true, "NULL::timestamptz")),
		rows: 3,
	}, {
		check: "company-integrations/webhooks-stuck",
		healthy: rows(webhook(311, "PENDING"), job(2311, "org_connector.fleet_webhook", "queued", "NULL", "2 hours"),
			webhook(312, "DELIVERED"), job(2312, "org_connector.fleet_webhook", "done", "NULL", "2 hours"),
			// A person has already seen that this one gave up.
			webhook(313, "RETRY"), job(2313, "org_connector.fleet_webhook", "dead", "NULL", "9 days"),
			`INSERT INTO job_dead_acknowledgements (job_id, lease_token, kind, reason, operator_id) VALUES (#2313, 0, 'org_connector.fleet_webhook', 'visto', 'operador')`),
		broken: rows(webhook(314, "PENDING"), job(2314, "org_connector.fleet_webhook", "dead", "NULL", "2 hours")),
	}, {
		check:   "company-integrations/notices-undispatched",
		healthy: rows(notice(321, "9 days", "now() - interval '9 days'"), notice(322, "10 minutes", "NULL::timestamptz")),
		broken:  rows(notice(323, "2 hours", "NULL::timestamptz")),
	}, {
		check: "company-trips/positions-past-retention",
		healthy: rows(vehicle(40, "ACTIVE"), vehicle(41, "ACTIVE"),
			track(331, 4, 60, true), track(332, 4, 120, false),
			// Held by its vehicle and by itself; released this hour.
			track(333, 40, 120, true), hold(341, "TRIPS", "#40", true, "30 days"),
			track(334, 4, 120, true), hold(342, "TRIPS", "#334", true, "30 days"),
			track(335, 41, 120, true), hold(343, "TRIPS", "#41", true, "30 days"), hold(344, "TRIPS", "#41", false, "1 hour"),
			`INSERT INTO org_tracking_live_positions (org_id, trip_id, session_id, expires_at) VALUES ({org}, #331, #3331, now() - interval '1 hour')`),
		broken: rows(
			track(336, 4, 120, true),
			// The hold was released days ago, or is about something else.
			track(337, 4, 120, true), hold(345, "TRIPS", "#337", true, "30 days"), hold(346, "TRIPS", "#337", false, "3 days"),
			hold(347, "DOCUMENTS", "NULL::uuid", true, "30 days"),
			`UPDATE org_tracking_live_positions SET expires_at = now() - interval '1 day' WHERE org_id = {org}`),
		rows: 3,
	}, {
		check: "company-trips/positions-past-retention", name: "a hold of the whole company",
		healthy: rows(track(336, 4, 120, true), hold(347, "TRACKING", "NULL::uuid", true, "30 days")),
	}, {
		// The next hourly run applies the shorter time.
		check: "company-trips/positions-past-retention", name: "a retention shortened this hour",
		healthy: rows(track(336, 4, 60, true), `INSERT INTO org_tracking_settings (org_id, raw_retention_days, updated_at) VALUES ({org}, 30, now() - interval '20 minutes')`),
		broken:  rows(`UPDATE org_tracking_settings SET updated_at = now() - interval '2 days' WHERE org_id = {org}`),
	},
}

// B-BR-MODULE-09: each fact about private data is asked with the login of the
// worker, answers zero while both companies are healthy, and counts the rows of
// each company that breaks it. Everything stays in one transaction that is undone.
func TestCompanyFactsOnHealthyAndBrokenCompanies(t *testing.T) {
	f := orgtest.New(t)
	role, _ := f.ProvisionScriptRole(t)
	seen := map[string]bool{}
	for _, fact := range companyFacts {
		module, name, _ := strings.Cut(fact.check, "/")
		check := findCheck(t, module, name)
		seen[fact.check] = seen[fact.check] || len(fact.healthy) > 0 && len(fact.broken) > 0
		t.Run(strings.TrimSuffix(fact.check+"/"+fact.name, "/"), func(t *testing.T) {
			ctx := context.Background()
			tx, err := f.Admin.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			// Triggers and references are off: the broken rows are the ones that
			// the product refuses to write.
			run := func(sql string) {
				t.Helper()
				if _, err := tx.Exec(ctx, sql); err != nil {
					t.Fatalf("%v\n%s", err, sql)
				}
			}
			run(`SET LOCAL session_replication_role = 'replica'`)
			seed := func(company int, statements []string) {
				t.Helper()
				for _, sql := range statements {
					run(companyRows(sql, company, f.Organizations[company].ID))
				}
			}
			expect := func(what string, check Check, want int64) {
				t.Helper()
				var got int64
				err := pgx.BeginFunc(ctx, tx, func(asked pgx.Tx) error {
					if _, err := asked.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{role}.Sanitize()); err != nil {
						return err
					}
					if got, err = count(ctx, asked, check); err != nil {
						return err
					}
					_, err := asked.Exec(ctx, "RESET ROLE")
					return err
				})
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				if got != want {
					t.Errorf("%s: %d rows, want %d", what, got, want)
				}
			}
			each := max(fact.rows, 1)
			for company := range 2 {
				seed(company, companyBase)
				seed(company, fact.healthy)
			}
			expect("two healthy companies", check, 0)
			if len(fact.broken) == 0 {
				return
			}
			seed(1, fact.broken)
			expect("one broken company", check, each)
			seed(0, fact.broken)
			expect("two broken companies", check, 2*each)
			outside := check
			outside.EachCompany = false
			run(`SELECT set_config('anpfuel.org_id', '', true)`)
			expect("asked outside of the companies", outside, 0)
		})
	}
	for _, contract := range Contracts() {
		for _, check := range contract.Checks {
			if key := contract.Module + "/" + check.Name; check.EachCompany && !seen[key] {
				t.Errorf("%s has no healthy and broken rows here", key)
			}
		}
	}
}
