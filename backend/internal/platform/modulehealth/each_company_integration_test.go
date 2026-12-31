//go:build integration

package modulehealth

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func mustExec(t *testing.T, f *orgtest.Fixture, sql string, args ...any) {
	t.Helper()
	if _, err := f.Admin.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("exec failed:\n%s\nerr: %v", sql, err)
	}
}

func findCheck(t *testing.T, module, name string) Check {
	t.Helper()
	for _, c := range Contracts() {
		if c.Module != module {
			continue
		}
		for _, ch := range c.Checks {
			if ch.Name == name {
				return ch
			}
		}
	}
	t.Fatalf("check %s/%s not found", module, name)
	return Check{}
}

// B-BR-MODULE-09: every EachCompany check runs as the script-provisioned worker
// role across two organizations, returns rows=0 when healthy, is blind (rows=0)
// without EachCompany due to RLS, and detects the broken row inside orgB with
// EachCompany enabled.
func TestEachCompanyChecksIsolateAndDetect(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 4), Contracts: Contracts(), Now: time.Now}

	orgA := f.Organizations[0].ID
	orgB := f.Organizations[1].ID

	// Register both organizations in org_platform_index and populate base
	// snapshot/membership/employee/asset/unit/audit rows needed by FKs.
	mustExec(t, f, `INSERT INTO org_platform_index (org_id, state) VALUES ($1, 'ACTIVE'), ($2, 'ACTIVE')
		ON CONFLICT (org_id) DO UPDATE SET state = 'ACTIVE'`, orgA, orgB)

	empA := "10000000-0000-4000-8000-000000000001"
	empB := "20000000-0000-4000-8000-000000000001"
	memA := "10000000-0000-4000-8000-000000000002"
	memB := "20000000-0000-4000-8000-000000000002"
	accA := "10000000-0000-4000-8000-000000000003"
	accB := "20000000-0000-4000-8000-000000000003"
	accDeleted := "20000000-0000-4000-8000-000000000099"
	assetB := "20000000-0000-4000-8000-000000000010"
	roleAssignA := "10000000-0000-4000-8000-000000000020"
	roleAssignB := "20000000-0000-4000-8000-000000000020"
	opBase := "20000000-0000-4000-8000-000000000030"

	mustExec(t, f, `INSERT INTO accounts (id, alias, status) VALUES
		($1, 'org-a-owner', 'active'),
		($2, 'org-b-owner', 'active'),
		($3, 'org-b-deleted', 'deleted')`, accA, accB, accDeleted)

	// Helper to run SQL inside a specific org scope with triggers bypassed only
	// to construct pre-existing corrupted states while testing real runtime SQL + RLS.
	execSeed := func(t *testing.T, sql string, args ...any) {
		t.Helper()
		ctx := context.Background()
		tx, err := f.Admin.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = 'replica'`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed exec failed:\n%s\nerr: %v", sql, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// Base healthy organizations (both ACTIVE with active OWNER).
	execSeed(t, `UPDATE organizations SET has_snapshot = true, display_name = 'Org A', time_zone = 'America/Sao_Paulo',
		kind_tags = ARRAY['CARRIER']::text[], state = 'ACTIVE', suspension_reason = '',
		updated_at = now() - interval '2 hours' WHERE org_id = $1`, orgA)
	execSeed(t, `UPDATE organizations SET has_snapshot = true, display_name = 'Org B', time_zone = 'America/Sao_Paulo',
		kind_tags = ARRAY['CARRIER']::text[], state = 'ACTIVE', suspension_reason = '',
		updated_at = now() - interval '2 hours' WHERE org_id = $1`, orgB)
	execSeed(t, `INSERT INTO org_employee_identities (org_id, id, state) VALUES ($1, $2, 'ACTIVE'), ($3, $4, 'ACTIVE')`, orgA, empA, orgB, empB)
	execSeed(t, `INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, created_at, started_at) VALUES
		($1, $2, $3, $4, 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '3 days', now() - interval '2 days'),
		($5, $6, $7, $8, 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '3 days', now() - interval '2 days')`,
		orgA, memA, empA, accA, orgB, memB, empB, accB)
	execSeed(t, `INSERT INTO org_role_assignments (org_id, id, membership_id, role, scope_type, scope_target, valid_from, assigned_by, reason) VALUES
		($1, $2, $3, 'OWNER', 'ORG', $1, now() - interval '2 days', $3, 'seed'),
		($4, $5, $6, 'OWNER', 'ORG', $4, now() - interval '2 days', $6, 'seed')`,
		orgA, roleAssignA, memA, orgB, roleAssignB, memB)
	execSeed(t, `INSERT INTO org_asset_categories (org_id, id, label) VALUES ($1, '20000000-0000-4000-8000-000000000009', 'Caminhão')`, orgB)
	execSeed(t, `INSERT INTO org_assets (org_id, id, kind, category_id, name, fleet_key, plate_key, usage_basis, state, revision) VALUES ($1, $2, 'VEHICLE', '20000000-0000-4000-8000-000000000009', 'Truck B1', 'TB1', 'ABC1D23', 'DISTANCE', 'ACTIVE', 1)`, orgB, assetB)
	execSeed(t, `INSERT INTO org_audit_events (org_id, operation_id, actor_id, action, target_type, target_id, request_hash) VALUES
		($1, $2, $3, 'test.seed', 'organization', $1, repeat('0', 64))`, orgB, opBase, memB)

	// Collect all declared EachCompany checks to make sure every single one is tested.
	allEach := map[string]Check{}
	for _, c := range Contracts() {
		for _, ch := range c.Checks {
			if ch.EachCompany {
				allEach[c.Module+"/"+ch.Name] = ch
			}
		}
	}
	if len(allEach) < 18 {
		t.Fatalf("expected at least 18 EachCompany checks, found %d", len(allEach))
	}
	tested := map[string]bool{}

	runCase := func(module, name string, seedBroken func(t *testing.T), cleanup func(t *testing.T)) {
		t.Helper()
		key := module + "/" + name
		ch := findCheck(t, module, name)
		if !ch.EachCompany {
			t.Fatalf("%s must have EachCompany=true", key)
		}
		tested[key] = true
		t.Run(key, func(t *testing.T) {
			if cleanup != nil {
				t.Cleanup(func() { cleanup(t) })
			}
			// 1. Healthy baseline returns rows=0.
			if got := looker.ask(t.Context(), module, ch, time.Now()); got.Level != Healthy || got.Detail != "rows=0" {
				t.Fatalf("healthy baseline = %+v, want HEALTHY rows=0", got)
			}
			// 2. Introduce broken row ONLY in orgB.
			seedBroken(t)
			// 3. Without EachCompany, RLS hides orgB from the worker role.
			blind := ch
			blind.EachCompany = false
			if got := looker.ask(t.Context(), module, blind, time.Now()); got.Level != Healthy || got.Detail != "rows=0" {
				t.Fatalf("without EachCompany = %+v, want RLS to hide row (rows=0)", got)
			}
			// 4. With EachCompany, worker role finds the broken row at declared level.
			got := looker.ask(t.Context(), module, ch, time.Now())
			if got.Level != ch.Level || !strings.HasPrefix(got.Detail, "rows=") || got.Detail == "rows=0" {
				t.Fatalf("with EachCompany = %+v, want %s rows>=1", got, ch.Level)
			}
		})
	}

	runCase("company-access", "no-owner",
		func(t *testing.T) {
			execSeed(t, `UPDATE org_role_assignments SET ended_at = now(), revision = 2 WHERE org_id = $1 AND id = $2`, orgB, roleAssignB)
		},
		func(t *testing.T) {
			execSeed(t, `UPDATE org_role_assignments SET ended_at = NULL, revision = 1 WHERE org_id = $1 AND id = $2`, orgB, roleAssignB)
		})

	runCase("company-access", "closure-overdue",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_closure_requests (org_id, operation_id, job_id, archive_revision, requested_at, closes_at, state, hold_count)
				VALUES ($1, $2, '20000000-0000-4000-8000-000000000081', 2, now() - interval '10 days', now() - interval '1 day', 'PENDING', NULL)`, orgB, opBase)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_closure_requests WHERE org_id = $1`, orgB)
		})

	runCase("company-access", "erased-member-active",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_employee_identities (org_id, id, state) VALUES ($1, '20000000-0000-4000-8000-000000000091', 'ACTIVE')`, orgB)
			execSeed(t, `INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, created_at, started_at)
				VALUES ($1, '20000000-0000-4000-8000-000000000092', '20000000-0000-4000-8000-000000000091', $2, 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '3 days', now() - interval '2 days')`, orgB, accDeleted)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_memberships WHERE org_id = $1 AND id = '20000000-0000-4000-8000-000000000092'`, orgB)
			execSeed(t, `DELETE FROM org_employee_identities WHERE org_id = $1 AND id = '20000000-0000-4000-8000-000000000091'`, orgB)
		})

	runCase("company-people", "terminated-still-linked",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO accounts (id, alias, status) VALUES ('20000000-0000-4000-8000-000000000098', 'org-b-term', 'active')`)
			execSeed(t, `INSERT INTO org_employee_identities (org_id, id, state) VALUES ($1, '20000000-0000-4000-8000-000000000101', 'TERMINATED')`, orgB)
			execSeed(t, `INSERT INTO org_memberships (org_id, id, employee_id, account_id, access_model, state, created_at, started_at)
				VALUES ($1, '20000000-0000-4000-8000-000000000102', '20000000-0000-4000-8000-000000000101', '20000000-0000-4000-8000-000000000098', 'EXISTING_ACCOUNT', 'ACTIVE', now() - interval '3 days', now() - interval '2 days')`, orgB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_memberships WHERE org_id = $1 AND id = '20000000-0000-4000-8000-000000000102'`, orgB)
			execSeed(t, `DELETE FROM org_employee_identities WHERE org_id = $1 AND id = '20000000-0000-4000-8000-000000000101'`, orgB)
			execSeed(t, `DELETE FROM accounts WHERE id = '20000000-0000-4000-8000-000000000098'`)
		})

	runCase("company-fleet", "reservation-overdue",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_asset_reservations (org_id, id, asset_id, purpose, starts_at, ends_at, no_show_tolerance, state, revision, operation_id, requested_by)
				VALUES ($1, '20000000-0000-4000-8000-000000000111', $2, 'test trip', now() - interval '2 days', now() - interval '1 day', 900, 'REQUESTED', 1, $3, $4)`,
				orgB, assetB, opBase, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_asset_reservations WHERE org_id = $1`, orgB)
		})

	runCase("company-trips", "positions-past-retention",
		func(t *testing.T) {
			tripID := "20000000-0000-4000-8000-000000000121"
			sessID := "20000000-0000-4000-8000-000000000122"
			execSeed(t, `INSERT INTO org_trips (org_id, id, operation_id, payload_digest, asset_id, driver_employee_id, author_membership_id, author_employee_id, enrollment_id, occurred_at, occurred_submicro, entry_zone, device_offset_seconds, reporting_day, reporting_zone, reporting_source, state, missing_reading_reason)
				VALUES ($1, $2, $5, 'sha256:'||repeat('a',64), $3, $6, $4, $6, $4, now() - interval '2 days', 0, 'America/Sao_Paulo', -10800, current_date - 2, 'America/Sao_Paulo', 'organization', 'IN_PROGRESS', 'no meter')`, orgB, tripID, assetB, memB, opBase, empB)
			execSeed(t, `INSERT INTO org_tracking_sessions (org_id, id, trip_id, owner_membership_id, policy, policy_revision, operation_id, opened_at)
				VALUES ($1, $2, $3, $4, 'OPTIONAL', 1, $5, now() - interval '2 days')`, orgB, sessID, tripID, memB, opBase)
			execSeed(t, `INSERT INTO org_tracking_live_positions (org_id, trip_id, session_id, expires_at)
				VALUES ($1, $2, $3, now() - interval '1 day')`, orgB, tripID, sessID)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_tracking_live_positions WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_tracking_sessions WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_trips WHERE org_id = $1`, orgB)
		})

	runCase("company-fuelings", "redemption-mismatch",
		func(t *testing.T) {
			agrID := "20000000-0000-4000-8000-000000000131"
			authID := "20000000-0000-4000-8000-000000000132"
			redID := "20000000-0000-4000-8000-000000000133"
			stID := "20000000-0000-4000-8000-000000000134"
			execSeed(t, `INSERT INTO directory_stations (id, display_name, municipality_code, state) VALUES ($1, 'Posto Teste', '5103403', 'MT')`, stID)
			execSeed(t, `INSERT INTO org_station_agreements (org_id, id, station_id, org_label, state, valid_from, valid_until, proposed_by_membership_id, decided_by_account_id, decided_at)
				VALUES ($1, $2, $3, 'Org B', 'ACTIVE', now() - interval '1 day', now() + interval '1 day', $4, $5, now() - interval '1 day')`, orgB, agrID, stID, memB, accB)
			execSeed(t, `INSERT INTO org_fuel_authorizations (org_id, id, agreement_id, station_id, employee_id, fuel_product, unit, max_quantity_milli, max_centavos, valid_until, code_hash, state, issued_by_membership_id)
				VALUES ($1, $2, $3, $4, $5, 'GASOLINE_REGULAR', 'L', 50000, 30000, now() + interval '1 hour', repeat('a', 64), 'ISSUED', $6)`,
				orgB, authID, agrID, stID, empB, memB)
			execSeed(t, `INSERT INTO org_fuel_redemptions (org_id, id, authorization_id, agreement_id, station_id, employee_id, fuel_product, unit, quantity_milli, price_milli_brl, total_centavos, operation_id, confirmed_by_account_id)
				VALUES ($1, $2, $3, $4, $5, $6, 'GASOLINE_REGULAR', 'L', 10000, 5000, 5000, $7, $8)`,
				orgB, redID, authID, agrID, stID, empB, opBase, accB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_fuel_redemptions WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_fuel_authorizations WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_station_agreements WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM directory_stations WHERE id = '20000000-0000-4000-8000-000000000134'`)
		})

	runCase("company-finance", "advances-over-settled",
		func(t *testing.T) {
			advID := "20000000-0000-4000-8000-000000000141"
			setID := "20000000-0000-4000-8000-000000000142"
			execSeed(t, `INSERT INTO org_advance_entries (org_id, id, advance_id, kind, employee_id, amount_centavos, happened_on, method, note, actor_membership_id)
				VALUES ($1, $2, $2, 'GIVEN', $3, 10000, current_date, 'PIX', 'seed', $4)`, orgB, advID, empB, memB)
			execSeed(t, `INSERT INTO org_advance_entries (org_id, id, advance_id, kind, amount_centavos, happened_on, method, note, actor_membership_id)
				VALUES ($1, $2, $3, 'RETURN', 15000, current_date, 'PIX', '', $4)`, orgB, setID, advID, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_advance_entries WHERE org_id = $1`, orgB)
		})

	runCase("company-finance", "reimbursements-overpaid",
		func(t *testing.T) {
			expID := "20000000-0000-4000-8000-000000000151"
			reimbID := "20000000-0000-4000-8000-000000000152"
			execSeed(t, `INSERT INTO org_expenses (org_id, id, origin_kind, source_id, source_revision, operation_id, payload_digest, asset_id, author_membership_id, author_employee_id, enrollment_id, category, paid_centavos, company_centavos, payer, occurred_at, occurred_submicro, entry_zone, device_offset_seconds, reporting_day, reporting_zone, reporting_source, review_state, revision)
				VALUES ($1, $2, 'DIRECT', $2, 1, $3, 'sha256:'||repeat('b',64), $4, $5, $6, $5, 'TOLL', 5000, 5000, 'EMPLOYEE', now(), 0, 'America/Sao_Paulo', -10800, current_date, 'America/Sao_Paulo', 'organization', 'SUBMITTED', 1)`,
				orgB, expID, opBase, assetB, memB, empB)
			execSeed(t, `INSERT INTO org_reimbursement_entries (org_id, expense_id, sequence, id, kind, amount_centavos, paid_on, method, note, actor_membership_id)
				VALUES ($1, $2, 1, $3, 'PAYMENT', 6000, current_date, 'PIX', '', $4)`, orgB, expID, reimbID, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_reimbursement_entries WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_expenses WHERE org_id = $1`, orgB)
		})

	runCase("company-finance", "payables-overpaid",
		func(t *testing.T) {
			expID := "20000000-0000-4000-8000-000000000161"
			supID := "20000000-0000-4000-8000-000000000162"
			payID := "20000000-0000-4000-8000-000000000163"
			pmtID := "20000000-0000-4000-8000-000000000164"
			execSeed(t, `INSERT INTO org_expenses (org_id, id, origin_kind, source_id, source_revision, operation_id, payload_digest, asset_id, author_membership_id, author_employee_id, enrollment_id, category, paid_centavos, company_centavos, payer, occurred_at, occurred_submicro, entry_zone, device_offset_seconds, reporting_day, reporting_zone, reporting_source, review_state, revision)
				VALUES ($1, $2, 'DIRECT', $2, 1, '20000000-0000-4000-8000-000000000160', 'sha256:'||repeat('c',64), $3, $4, $5, $4, 'OTHER', 5000, 5000, 'COMPANY', now(), 0, 'America/Sao_Paulo', -10800, current_date, 'America/Sao_Paulo', 'organization', 'SUBMITTED', 1)`,
				orgB, expID, assetB, memB, empB)
			execSeed(t, `INSERT INTO org_suppliers (org_id, id, kinds, name, created_by) VALUES ($1, $2, ARRAY['OTHER']::text[], 'Fornecedor Teste', $3)`, orgB, supID, memB)
			execSeed(t, `INSERT INTO org_payable_entries (org_id, payable_id, sequence, id, kind, supplier_id, document_number, due_on, line_count, note, actor_membership_id)
				VALUES ($1, $2, 1, $2, 'RECORDED', $3, 'NF-1', current_date, 1, '', $4)`, orgB, payID, supID, memB)
			execSeed(t, `INSERT INTO org_payable_lines (org_id, payable_id, position, expense_id) VALUES ($1, $2, 1, $3)`, orgB, payID, expID)
			execSeed(t, `INSERT INTO org_payable_entries (org_id, payable_id, sequence, id, kind, amount_centavos, paid_on, method, note, actor_membership_id)
				VALUES ($1, $2, 2, $3, 'PAYMENT', 7000, current_date, 'PIX', '', $4)`, orgB, payID, pmtID, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_payable_lines WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_payable_entries WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_suppliers WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_expenses WHERE org_id = $1`, orgB)
		})

	runCase("company-documents", "upload-stuck",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO job_queue (id, kind, status, created_at) VALUES ('20000000-0000-4000-8000-000000000171', 'org-document-safety', 'done', now() - interval '1 hour')`)
			execSeed(t, `INSERT INTO org_documents (org_id, id, kind, data_mode, operation_id, created_by, original_sha256, original_bytes, original_type, storage_state, storage_revision, extraction_state, extraction_revision, structure_state, structure_revision, conference_state, conference_revision, reconciliation_state, fiscal_state, fiscal_revision, created_at)
				VALUES ($1, '20000000-0000-4000-8000-000000000172', 'RECEIPT', 'SYNTHETIC', $2, $3, repeat('d', 64), 1024, 'image/jpeg', 'RECEIVED', 1, 'NONE', 1, 'NOT_APPLICABLE', 1, 'UNCONFERRED', 1, 'UNALLOCATED', 'NOT_CONSULTED', 1, now() - interval '30 hours')`,
				orgB, opBase, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_documents WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM job_queue WHERE id = '20000000-0000-4000-8000-000000000171'`)
		})

	runCase("company-maintenance", "hold-after-close",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_work_orders (org_id, id, operation_id, asset_id, kind, description, state, requester_membership_id, hold_open)
				VALUES ($1, '20000000-0000-4000-8000-000000000181', $2, $3, 'CORRECTIVE', 'brake fix', 'CANCELLED', $4, true)`,
				orgB, opBase, assetB, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_work_orders WHERE org_id = $1`, orgB)
		})

	runCase("company-stock", "tank-balance-mismatch",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_fuel_tanks (org_id, id, name, product, unit, capacity_milli, quantity_milli)
				VALUES ($1, '20000000-0000-4000-8000-000000000191', 'Tank 1', 'DIESEL_S10', 'L', 1000000, 5000)`, orgB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_fuel_tanks WHERE org_id = $1`, orgB)
		})

	runCase("company-routes", "plan-owner-missing",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_route_plans (org_id, id, owner_kind, owner_id, revision, waypoints, planned_distance_m, planned_distance_source)
				VALUES ($1, '20000000-0000-4000-8000-000000000201', 'TRIP', '20000000-0000-4000-8000-000000000202', 1, '[{"lat":-23.5,"lon":-46.6},{"lat":-23.6,"lon":-46.7}]'::jsonb, 1000, 'MANUAL')`, orgB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_route_plans WHERE org_id = $1`, orgB)
		})

	runCase("company-reports", "schedule-run-stuck",
		func(t *testing.T) {
			schID := "20000000-0000-4000-8000-000000000211"
			expJobID := "20000000-0000-4000-8000-000000000212"
			execSeed(t, `INSERT INTO org_report_schedules (org_id, id, operation_id, owner_membership_id, report_kind, cadence, state)
				VALUES ($1, $2, $3, $4, 'COST_SUMMARY', 'DAILY', 'ACTIVE')`, orgB, schID, opBase, memB)
			execSeed(t, `INSERT INTO org_export_jobs (org_id, id, operation_id, requester_account_id, requester_membership_id, kind, parameters, parameters_digest, request_hash, media_type, row_limit, byte_limit, time_limit_ms, retention_seconds, max_attempts, state, attempts, object_sha256, object_bytes, row_count, requested_at, as_of, updated_at, ready_at, expires_at)
				VALUES ($1, $2, $3, $4, $5, 'report.cost_summary', '{}', repeat('e',64), repeat('f',64), 'text/csv', 100, 1000, 1000, 86400, 3, 'READY', 1, repeat('a', 64), 512, 10, now() - interval '8 hours', now() - interval '8 hours', now() - interval '7 hours', now() - interval '7 hours', now() + interval '1 day')`,
				orgB, expJobID, opBase, accB, memB)
			execSeed(t, `INSERT INTO org_report_schedule_runs (org_id, schedule_id, period_start, period_end, recipient_membership_id, state, export_job_id, created_at)
				VALUES ($1, $2, current_date - 1, current_date, $3, 'REQUESTED', $4, now() - interval '7 hours')`,
				orgB, schID, memB, expJobID)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_report_schedule_runs WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_export_jobs WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_report_schedules WHERE org_id = $1`, orgB)
		})

	runCase("company-reports", "findings-overdue-unescalated",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO job_queue (id, kind, status, created_at) VALUES ('20000000-0000-4000-8000-000000000221', 'org-finding-escalation', 'done', now() - interval '1 hour')`)
			execSeed(t, `INSERT INTO org_findings (org_id, id, finding_type, subject_key, severity, state, title, non_proof_note, created_at)
				VALUES ($1, '20000000-0000-4000-8000-000000000222', 'FT-001', 'subj-1', 'MEDIUM', 'OPEN', 'Overdue finding', 'Not proof', now() - interval '20 days')`, orgB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_findings WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM job_queue WHERE id = '20000000-0000-4000-8000-000000000221'`)
		})

	runCase("company-integrations", "expired-exports-retained",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_export_jobs (org_id, id, operation_id, requester_account_id, requester_membership_id, kind, parameters, parameters_digest, request_hash, media_type, row_limit, byte_limit, time_limit_ms, retention_seconds, max_attempts, state, attempts, object_sha256, object_bytes, row_count, requested_at, as_of, updated_at, ready_at, expires_at)
				VALUES ($1, '20000000-0000-4000-8000-000000000231', $2, $3, $4, 'report.cost_summary', '{}', repeat('1',64), repeat('2',64), 'text/csv', 100, 1000, 1000, 86400, 3, 'READY', 1, repeat('a', 64), 512, 10, now() - interval '3 days', now() - interval '3 days', now() - interval '3 days', now() - interval '2 days', now() - interval '1 day')`,
				orgB, opBase, accB, memB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_export_jobs WHERE org_id = $1`, orgB)
		})

	runCase("company-integrations", "webhooks-stuck",
		func(t *testing.T) {
			connID := "20000000-0000-4000-8000-000000000241"
			jobID := "20000000-0000-4000-8000-000000000242"
			delID := "20000000-0000-4000-8000-000000000243"
			execSeed(t, `INSERT INTO job_queue (id, kind, status, created_at) VALUES ($1, 'org_connector.fleet_webhook', 'dead', now() - interval '2 hours')`, jobID)
			execSeed(t, `INSERT INTO org_webhook_deliveries (org_id, id, connection_id, operation_id, job_id, connection_revision, outcome)
				VALUES ($1, $2, $3, $4, $5, 1, 'PENDING')`, orgB, delID, connID, opBase, jobID)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_webhook_deliveries WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM job_queue WHERE id = '20000000-0000-4000-8000-000000000242'`)
		})

	runCase("company-integrations", "notices-undispatched",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_notification_requests (org_id, id, idempotency_key, source_event_id, source_event_name, source_target_type, source_target_id, kind, template, params, content_hash, recipient_count, created_at)
				VALUES ($1, '20000000-0000-4000-8000-000000000251', 'k1', $2, 'org.test.created', 'organization', $1, 'org.notice', 'org.notice', '{}'::jsonb, repeat('a', 64), 1, now() - interval '2 hours')`,
				orgB, opBase)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_notification_requests WHERE org_id = $1`, orgB)
		})

	runCase("company-sync", "reviews-expired-open",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_sync_operations (org_id, operation_id, owner_account_id, enrollment_id, api_origin, membership_id, operation_type, operation_schema, entity_type, entity_id, payload_digest, claimed_at)
				VALUES ($1, $2, $3, $4, 'https://api.test.invalid', $4, 'meter.reading', 1, 'asset', $5, 'sha256:'||repeat('a', 64), now() - interval '70 days')`,
				orgB, opBase, accB, memB, assetB)
			execSeed(t, `INSERT INTO org_sync_review_items (org_id, id, operation_id, operation_type, operation_schema, payload_digest, code, author_employee_id)
				VALUES ($1, '20000000-0000-4000-8000-000000000261', $2, 'meter.reading', 1, 'sha256:'||repeat('a', 64), 'STALE_REVISION', $3)`,
				orgB, opBase, empB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_sync_review_items WHERE org_id = $1`, orgB)
			execSeed(t, `DELETE FROM org_sync_operations WHERE org_id = $1`, orgB)
		})

	runCase("company-subscriptions", "subscription-past-term",
		func(t *testing.T) {
			execSeed(t, `INSERT INTO org_billing_subscription_events (org_id, subscription_id, revision, product_code, plan_code, plan_revision, from_state, state, prior_state, event_kind, event_source, evidence_reference, occurred_at, term_start, term_end)
				VALUES ($1, '20000000-0000-4000-8000-000000000271', 1, 'FLEET', 'PRO', 1, '', 'ACTIVE', '', 'CONFIRM_SETTLEMENT', 'VERIFIED_BILLING', 'ref-1', now() - interval '40 days', now() - interval '40 days', now() - interval '5 days')`, orgB)
		},
		func(t *testing.T) {
			execSeed(t, `DELETE FROM org_billing_subscription_events WHERE org_id = $1`, orgB)
		})

	// Guarantee zero EachCompany checks were skipped.
	for key := range allEach {
		if !tested[key] {
			t.Errorf("EachCompany check %s was not exercised in TestEachCompanyChecksIsolateAndDetect", key)
		}
	}
}

// B-BR-MODULE-05: EachCompany batches across 40 organizations well under budget
// and still enforces statement_timeout per slow query.
func TestEachCompanyBatchedScaleAndTimeout(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 2)}

	const orgCount = 40
	for i := range orgCount {
		id := fmt.Sprintf("30000000-0000-4000-8000-%012d", i+1)
		mustExec(t, f, `INSERT INTO organizations (org_id) VALUES ($1) ON CONFLICT DO NOTHING`, id)
		mustExec(t, f, `INSERT INTO org_platform_index (org_id, state) VALUES ($1, 'ACTIVE') ON CONFLICT DO NOTHING`, id)
	}
	want := fmt.Sprintf("rows=%d", orgCount+len(f.Organizations))
	check := Check{Name: "scale", Level: Broken, EachCompany: true, Count: "SELECT count(*) FROM organizations"}
	start := time.Now()
	got := looker.ask(t.Context(), "lab", check, time.Now())
	if got.Level != Broken || got.Detail != want || time.Since(start) > 2*time.Second {
		t.Fatalf("batched 42 orgs = %+v in %s, want BROKEN %s (<2s)", got, time.Since(start), want)
	}

	// Ensure statement_timeout still stops a runaway per-company query.
	mustExec(t, f, `CREATE FUNCTION lab_slow_company() RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM (SELECT pg_sleep(10)) s $$`)
	slow := Check{Name: "slow", Level: Broken, EachCompany: true, Count: "SELECT lab_slow_company()"}
	start = time.Now()
	got = looker.ask(t.Context(), "lab", slow, time.Now())
	if got.Level != Unknown || got.Detail != "code=sql_57014" || time.Since(start) > 6*time.Second {
		t.Fatalf("slow EachCompany = %+v in %s, want UNKNOWN code=sql_57014", got, time.Since(start))
	}
}
