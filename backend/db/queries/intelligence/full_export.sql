-- name: FullExportRows :many
-- BR-RPT-010/012. The organization header and every projection share one
-- statement snapshot under READ COMMITTED. Sequence zero is the header.
-- Only the named fields may leave. Keep the output aligned with fullTables.
SELECT 0::int AS table_number, 0::bigint AS ordinal,
       ARRAY[COALESCE(display_name,''), COALESCE(time_zone,'America/Sao_Paulo'),
             to_char(statement_timestamp() AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"')]::text[] AS cells
FROM organizations WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- units.csv
SELECT 1, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(name::text,''), COALESCE(code::text,''),
             COALESCE(time_zone::text,''), COALESCE(state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_units WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- teams.csv
SELECT 2, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(name::text,''), COALESCE(unit_id::text,''),
             COALESCE(state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_teams WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- cost_centres.csv
SELECT 3, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(name::text,''), COALESCE(code::text,''), COALESCE(state::text,''),
             COALESCE(revision::text,'')]::text[]
FROM org_cost_centres WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- employees.csv
SELECT 4, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(state::text,''), COALESCE(revision::text,''),
             COALESCE(merged_into::text,'')]::text[]
FROM org_employee_identities WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- memberships.csv
SELECT 5, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(employee_id::text,''), COALESCE(access_model::text,''),
             COALESCE(state::text,''), COALESCE(revision::text,''),
             COALESCE(to_char(started_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(ended_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_memberships WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- roles.csv
SELECT 6, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(membership_id::text,''), COALESCE(role::text,''),
             COALESCE(scope_type::text,''),
             COALESCE(to_char(valid_from AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(valid_to AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(ended_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(revision::text,'')]::text[]
FROM org_role_assignments WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- assets.csv
SELECT 7, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(kind::text,''), COALESCE(category_id::text,''),
             COALESCE(name::text,''), COALESCE(fleet_number::text,''), COALESCE(usage_basis::text,''),
             COALESCE(state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_assets WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- assignments.csv
SELECT 8, row_number() OVER (ORDER BY asset_id,valid_from,id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(employee_id::text,''),
             COALESCE(kind::text,''),
             COALESCE(to_char(valid_from AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(valid_to AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(end_cause::text,'')]::text[]
FROM org_asset_assignments WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- reservations.csv
SELECT 9, row_number() OVER (ORDER BY starts_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(employee_id::text,''),
             COALESCE(to_char(starts_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(ends_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_asset_reservations WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- checklists.csv
SELECT 10, row_number() OVER (ORDER BY occurred_at,occurred_submicro,id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(template_id::text,''),
             COALESCE(template_version::text,''), COALESCE(context::text,''), COALESCE(outcome::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(occurred_submicro::text,'')]::text[]
FROM org_checklist_runs WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- meters.csv
SELECT 11, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(kind::text,''),
             COALESCE(modulus::text,''),
             COALESCE(to_char(installed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(installed_submicro::text,''),
             COALESCE(to_char(removed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(removed_submicro::text,'')]::text[]
FROM org_meters WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- readings.csv
SELECT 12, row_number() OVER (ORDER BY occurred_at,occurred_submicro,id),
       ARRAY[COALESCE(id::text,''), COALESCE(meter_id::text,''), COALESCE(segment_id::text,''),
             COALESCE(value::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(occurred_submicro::text,''),
             COALESCE(to_char(received_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(origin::text,''), COALESCE(method::text,''), COALESCE(state::text,'')]::text[]
FROM org_meter_readings WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- missions.csv
SELECT 13, row_number() OVER (ORDER BY starts_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(unit_id::text,''), COALESCE(asset_id::text,''),
             COALESCE(to_char(starts_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(ends_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(state::text,''), COALESCE(revision::text,''), COALESCE(assignee_employee_id::text,'')]::text[]
FROM org_trip_missions WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- trips.csv
SELECT 14, row_number() OVER (ORDER BY reporting_day,id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(unit_id::text,''),
             COALESCE(cost_centre_id::text,''), COALESCE(driver_employee_id::text,''),
             COALESCE(reporting_day::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(occurred_submicro::text,''), COALESCE(state::text,'')]::text[]
FROM org_trips WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- trip_finishes.csv
SELECT 15, row_number() OVER (ORDER BY end_day,trip_id),
       ARRAY[COALESCE(trip_id::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(occurred_submicro::text,''), COALESCE(end_day::text,''), COALESCE(reading_id::text,'')]::text[]
FROM org_trip_finishes WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- track_summaries.csv
SELECT 16, row_number() OVER (ORDER BY trip_id,revision,session_id),
       ARRAY[COALESCE(trip_id::text,''), COALESCE(revision::text,''), COALESCE(method::text,''),
             COALESCE(expected_seconds::text,''), COALESCE(gap_seconds::text,''),
             COALESCE(coverage_permille::text,''), COALESCE(quality::text,''), COALESCE(distance_m::text,''),
             COALESCE(distance_method::text,''),
             COALESCE(to_char(processed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_tracking_summaries WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- fuelings.csv
SELECT 17, row_number() OVER (ORDER BY occurred_at,occurred_submicro,id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(occurred_submicro::text,''), COALESCE(product::text,''), COALESCE(unit::text,''),
             COALESCE(quantity::text,''), COALESCE(paid_centavos::text,''), COALESCE(discount_centavos::text,''),
             COALESCE(review_state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_fuelings WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- fueling_reviews.csv
SELECT 18, row_number() OVER (ORDER BY fueling_id,sequence),
       ARRAY[COALESCE(fueling_id::text,''), COALESCE(sequence::text,''), COALESCE(kind::text,''),
             COALESCE(state::text,''), COALESCE(corrected_quantity::text,''),
             COALESCE(corrected_paid_centavos::text,''),
             COALESCE(to_char(recorded_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_fueling_review_entries WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- internal_fuelings.csv
SELECT 19, row_number() OVER (ORDER BY reporting_day,id),
       ARRAY[COALESCE(id::text,''), COALESCE(tank_id::text,''), COALESCE(asset_id::text,''),
             COALESCE(reporting_day::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(product::text,''), COALESCE(unit::text,''), COALESCE(quantity_milli::text,''),
             COALESCE(cost_centavos::text,''), COALESCE(review_state::text,'')]::text[]
FROM org_internal_fuelings WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- imported_fuelings.csv
SELECT 20, row_number() OVER (ORDER BY import_id,line_number),
       ARRAY[COALESCE(import_id::text,''), COALESCE(line_number::text,''), COALESCE(asset_id::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(product::text,''), COALESCE(unit::text,''), COALESCE(quantity::text,''),
             COALESCE(paid_centavos::text,'')]::text[]
FROM org_imported_fuelings WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- documents.csv
SELECT 21, row_number() OVER (ORDER BY created_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(kind::text,''), COALESCE(storage_state::text,''),
             COALESCE(extraction_state::text,''), COALESCE(structure_state::text,''),
             COALESCE(conference_state::text,''), COALESCE((SELECT b.reconciliation_state FROM org_document_balances b
              WHERE b.org_id=org_documents.org_id AND b.document_id=org_documents.id ORDER BY b.revision DESC LIMIT 1),reconciliation_state::text,''),
             COALESCE(fiscal_state::text,''),
             COALESCE(to_char(created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_documents WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- expenses.csv
SELECT 22, row_number() OVER (ORDER BY reporting_day,id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(fueling_id::text,''),
             COALESCE(category::text,''), COALESCE(reporting_day::text,''), COALESCE(paid_centavos::text,''),
             COALESCE(company_centavos::text,''), COALESCE(review_state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_expenses WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- expense_reviews.csv
SELECT 23, row_number() OVER (ORDER BY expense_id,sequence),
       ARRAY[COALESCE(expense_id::text,''), COALESCE(sequence::text,''), COALESCE(kind::text,''),
             COALESCE(state::text,''), COALESCE(category::text,''), COALESCE(paid_centavos::text,''),
             COALESCE(company_centavos::text,''),
             COALESCE(to_char(recorded_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_expense_review_entries WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- payables.csv
SELECT 24, row_number() OVER (ORDER BY due_on,payable_id),
       ARRAY[COALESCE(payable_id::text,''), COALESCE(supplier_id::text,''), COALESCE(due_on::text,''),
             COALESCE(owed_centavos::text,''), COALESCE(paid_centavos::text,''), COALESCE(cancelled::text,'')]::text[]
FROM org_payables WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- payments.csv
SELECT 25, row_number() OVER (ORDER BY payable_id,sequence),
       ARRAY[COALESCE(id::text,''), COALESCE(payable_id::text,''), COALESCE(sequence::text,''),
             COALESCE(kind::text,''), COALESCE(amount_centavos::text,''), COALESCE(paid_on::text,''),
             COALESCE(reversed_id::text,''),
             COALESCE(to_char(recorded_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_payable_entries WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- statements.csv
SELECT 26, row_number() OVER (ORDER BY period_month,id),
       ARRAY[COALESCE(id::text,''), COALESCE(kind::text,''), COALESCE(supplier_id::text,''),
             COALESCE(period_month::text,''), COALESCE(total_centavos::text,''),
             COALESCE(settled_centavos::text,''), COALESCE(state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_payable_statements WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- advances.csv
SELECT 27, row_number() OVER (ORDER BY given_on,advance_id),
       ARRAY[COALESCE(advance_id::text,''), COALESCE(employee_id::text,''), COALESCE(given_on::text,''),
             COALESCE(given_centavos::text,''), COALESCE(settled_centavos::text,''),
             COALESCE(returned_centavos::text,''), COALESCE(open_centavos::text,'')]::text[]
FROM org_advances WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- budgets.csv
SELECT 28, row_number() OVER (ORDER BY period_start,id),
       ARRAY[COALESCE(id::text,''), COALESCE(dimension::text,''), COALESCE(unit_id::text,''),
             COALESCE(cost_centre_id::text,''), COALESCE(asset_id::text,''), COALESCE(employee_id::text,''),
             COALESCE(period_start::text,''), COALESCE(period_end::text,''), COALESCE(limit_centavos::text,'')]::text[]
FROM org_budget_lines WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- maintenance_plans.csv
SELECT 29, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(asset_id::text,''), COALESCE(unit_id::text,''),
             COALESCE(cost_centre_id::text,''), COALESCE(name::text,''), COALESCE(distance_interval_m::text,''),
             COALESCE(hour_interval_s::text,''), COALESCE(time_interval_days::text,''),
             COALESCE(time_interval_months::text,''), COALESCE(state::text,''), COALESCE(revision::text,'')]::text[]
FROM org_maintenance_plans WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- maintenance_occurrences.csv
SELECT 30, row_number() OVER (ORDER BY plan_id,sequence,id),
       ARRAY[COALESCE(id::text,''), COALESCE(plan_id::text,''), COALESCE(asset_id::text,''),
             COALESCE(sequence::text,''), COALESCE(state::text,''), COALESCE(due_odometer_m::text,''),
             COALESCE(due_hour_s::text,''), COALESCE(due_day::text,''), COALESCE(completed_day::text,''),
             COALESCE(work_order_id::text,''), COALESCE(revision::text,'')]::text[]
FROM org_maintenance_occurrences WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- stock_movements.csv
SELECT 31, row_number() OVER (ORDER BY occurred_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(tank_id::text,''), COALESCE(kind::text,''),
             COALESCE(product::text,''), COALESCE(unit::text,''), COALESCE(delta_quantity_milli::text,''),
             COALESCE(amount_centavos::text,''), COALESCE(pool_quantity_after_milli::text,''),
             COALESCE(pool_value_after_centavos::text,''), COALESCE(asset_id::text,''),
             COALESCE(to_char(occurred_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(recorded_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_fuel_tank_movements WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- parts_stock.csv
SELECT 32, row_number() OVER (ORDER BY id),
       ARRAY[COALESCE(id::text,''), COALESCE(unit_id::text,''), COALESCE(code::text,''), COALESCE(name::text,''),
             COALESCE(unit::text,''), COALESCE(quantity_milli::text,''), COALESCE(value_centavos::text,''),
             COALESCE(work_order_id::text,''), COALESCE(revision::text,'')]::text[]
FROM org_parts_stock_items WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- price_comparisons.csv
SELECT 33, row_number() OVER (ORDER BY computed_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(fueling_id::text,''), COALESCE(fueling_revision::text,''),
             COALESCE(methodology_version::text,''), COALESCE(status::text,''),
             COALESCE(insufficiency_reason::text,''), COALESCE(product::text,''), COALESCE(unit::text,''),
             COALESCE(quantity_milli::text,''), COALESCE(paid_cents::text,''),
             COALESCE(reference_cents::text,''), COALESCE(difference_cents::text,''),
             COALESCE(to_char(computed_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             reference_source, reference_revision::text, COALESCE(source_revision_id::text,''), COALESCE(station_id::text,''),
             CASE WHEN municipality_code ~ '^[0-9]{7}$' THEN municipality_code ELSE '' END, place_rule,
             CASE WHEN price_condition IN ('STANDARD','CASH','DEBIT','CREDIT') THEN price_condition ELSE '' END,
             CASE WHEN reference_condition IN ('STANDARD','CASH','DEBIT','CREDIT') THEN reference_condition ELSE '' END,
             coverage_stations::text,
             COALESCE(to_char(period_start AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(period_end AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(maximum_age_days::text,''), COALESCE(minimum_coverage::text,''),
             CASE WHEN rounding_rule='HALF_UP' THEN rounding_rule ELSE '' END,
             effective_unit_price_milli::text, COALESCE(reference_unit_price_milli::text,''),
             COALESCE(previous_comparison_id::text,''), COALESCE(age_days::text,''), COALESCE(capture_version::text,''),
             COALESCE(difference_per_unit_milli::text,'')]::text[]
FROM org_price_comparisons WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- notifications.csv
SELECT 34, row_number() OVER (ORDER BY created_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(kind::text,''), COALESCE(recipient_count::text,''),
             COALESCE(to_char(created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),''),
             COALESCE(to_char(dispatched_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_notification_requests WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- tanks.csv
SELECT 35, row_number() OVER (ORDER BY name COLLATE "C",id),
       ARRAY[COALESCE(id::text,''), COALESCE(name::text,''), COALESCE(product::text,''), COALESCE(unit::text,''),
             COALESCE(quantity_milli::text,''), COALESCE(value_centavos::text,''), COALESCE(state::text,'')]::text[]
FROM org_fuel_tanks WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- work_orders.csv
SELECT 36, row_number() OVER (ORDER BY number,id),
       ARRAY[COALESCE(id::text,''), COALESCE(number::text,''), COALESCE(asset_id::text,''),
             COALESCE(kind::text,''), COALESCE(state::text,''), COALESCE(paid_cents::text,'')]::text[]
FROM org_work_orders WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- findings.csv
SELECT 37, row_number() OVER (ORDER BY created_at,id),
       ARRAY[COALESCE(id::text,''), COALESCE(finding_type::text,''), COALESCE(asset_id::text,''),
             COALESCE(severity::text,''), COALESCE(state::text,''), COALESCE(method_version::text,'')]::text[]
FROM org_findings WHERE org_id=sqlc.arg(org_id)::text::uuid
UNION ALL
-- audit_events.csv
SELECT 38, row_number() OVER (ORDER BY recorded_at,operation_id),
       ARRAY[COALESCE(operation_id::text,''), COALESCE(action::text,''), COALESCE(target_type::text,''),
             COALESCE(target_id::text,''),
             COALESCE(to_char(recorded_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'')]::text[]
FROM org_audit_events WHERE org_id=sqlc.arg(org_id)::text::uuid AND recorded_at<=sqlc.arg(as_of)::timestamptz
ORDER BY table_number, ordinal
LIMIT sqlc.arg(row_limit)::bigint;
