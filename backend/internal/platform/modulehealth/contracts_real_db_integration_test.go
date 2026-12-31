//go:build integration

package modulehealth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// B-BR-MODULE-05, B-BR-MODULE-09: run EXPLAIN (ANALYZE, FORMAT TEXT) on every
// declared contract check using the real script-provisioned worker role,
// verifying zero SQL/permission errors and bounded execution time.
func TestAllContractsExplainAndLatencyUnderRuntimeRole(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 2)
	orgID := f.Organizations[0].ID

	total := 0
	var slowestName string
	var slowest time.Duration
	for _, contract := range Contracts() {
		for _, check := range contract.Checks {
			total++
			query := check.Count
			if query == "" {
				query = check.Last
			}
			key := contract.Module + "/" + check.Name
			start := time.Now()
			err := pgx.BeginTxFunc(t.Context(), pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
				if _, err := tx.Exec(t.Context(), "SELECT set_config('statement_timeout', '3000', true)"); err != nil {
					return err
				}
				if check.EachCompany {
					if _, err := tx.Exec(t.Context(), "SELECT set_config('anpfuel.org_id', $1, true)", orgID); err != nil {
						return err
					}
				}
				rows, err := tx.Query(t.Context(), "EXPLAIN (ANALYZE, FORMAT TEXT) "+query)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var line string
					if err := rows.Scan(&line); err != nil {
						return err
					}
				}
				return rows.Err()
			})
			took := time.Since(start)
			if err != nil {
				t.Errorf("EXPLAIN ANALYZE %s failed: %v", key, err)
				continue
			}
			if took > questionTimeout {
				t.Errorf("%s took %s > %s", key, took, questionTimeout)
			}
			if took > slowest {
				slowest = took
				slowestName = key
			}
		}
	}
	t.Logf("EXPLAIN ANALYZE verified %d contract checks under runtime role; slowest=%s (%s)", total, slowestName, slowest)
}

// B-BR-MODULE-09: representative non-company checks detect real broken rows
// under the real schema, constraints and worker role.
func TestCoreNonCompanyChecksDetectRealBrokenStates(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	looker := Looker{Pool: f.ScriptRuntimePool(t, role, secret, 2), Contracts: Contracts(), Now: time.Now}

	execReplica := func(t *testing.T, sql string, args ...any) {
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
			t.Fatalf("seed failed:\n%s\nerr: %v", sql, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}

	assertDetects := func(module, name string, seed func(t *testing.T), cleanup func(t *testing.T)) {
		t.Helper()
		ch := findCheck(t, module, name)
		t.Run(module+"/"+name, func(t *testing.T) {
			if cleanup != nil {
				t.Cleanup(func() { cleanup(t) })
			}
			if got := looker.ask(t.Context(), module, ch, time.Now()); got.Level != Healthy {
				t.Fatalf("baseline = %+v, want HEALTHY", got)
			}
			seed(t)
			got := looker.ask(t.Context(), module, ch, time.Now())
			if got.Level != ch.Level {
				t.Fatalf("broken = %+v, want %s", got, ch.Level)
			}
		})
	}

	assertDetects("accounts", "deleted-enters",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO accounts (id, alias, status) VALUES ('40000000-0000-4000-8000-000000000001', 'del-1', 'deleted')`)
			execReplica(t, `INSERT INTO account_erasure_requests (account_id, requested_at, next_attempt_at) VALUES ('40000000-0000-4000-8000-000000000001', now() - interval '2 days', now() - interval '1 day')`)
			execReplica(t, `INSERT INTO account_key_credentials (account_id, username_hash, key_lookup, key_salt, key_hash, created_at) VALUES ('40000000-0000-4000-8000-000000000001', repeat('a', 64), repeat('b', 64), repeat('c', 32), repeat('d', 64), 1700000000)`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM account_key_credentials WHERE account_id = '40000000-0000-4000-8000-000000000001'`)
			execReplica(t, `DELETE FROM account_erasure_requests WHERE account_id = '40000000-0000-4000-8000-000000000001'`)
			execReplica(t, `DELETE FROM accounts WHERE id = '40000000-0000-4000-8000-000000000001'`)
		})

	assertDetects("forum", "agenda-late",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO job_queue (id, kind, status, dedupe_key, created_at) VALUES ('40000000-0000-4000-8000-000000000010', 'forum-bulletin-generate', 'done', 'schedule:forum-bulletin-reconcile-daily:' || to_char((now() - interval '15 minutes') AT TIME ZONE 'UTC', 'YYYY-MM-DD'), now() - interval '1 hour')`)
			execReplica(t, `INSERT INTO forum_posts (id, kind, category, title, body_text, source_id, publication_state, visibility, revision) VALUES ('40000000-0000-4000-8000-000000000011', 'EDITORIAL', 'FUELS', 'Late post', 'body', '00000000-0000-0000-0000-000000000001', 'DRAFT', 'HIDDEN', 1)`)
			execReplica(t, `INSERT INTO forum_post_schedules (post_id, state, format, approved_revision, publish_at, admin_audit_ref, created_at, updated_at) VALUES ('40000000-0000-4000-8000-000000000011', 'SCHEDULED', 'ARTICLE', 1, now() - interval '20 minutes', 'audit-ref-1', now() - interval '1 hour', now() - interval '1 hour')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM forum_post_schedules WHERE post_id = '40000000-0000-4000-8000-000000000011'`)
			execReplica(t, `DELETE FROM forum_posts WHERE id = '40000000-0000-4000-8000-000000000011'`)
			execReplica(t, `DELETE FROM job_queue WHERE id = '40000000-0000-4000-8000-000000000010'`)
		})

	assertDetects("helpdesk", "answer-waiting",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO accounts (id, alias, status) VALUES ('40000000-0000-4000-8000-000000000081', 'help-user', 'active')`)
			execReplica(t, `INSERT INTO helpdesk_reports (id, account_id, client_token, request_sha256, category, subject, status, created_at, status_changed_at, last_message_at)
				VALUES ('40000000-0000-4000-8000-000000000082', '40000000-0000-4000-8000-000000000081', '40000000-0000-4000-8000-000000000083', decode(repeat('a', 64), 'hex'), 'APP_ERROR', 'App crash', 'WAITING_SUPPORT', now() - interval '30 hours', now() - interval '30 hours', now() - interval '30 hours')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM helpdesk_reports WHERE id = '40000000-0000-4000-8000-000000000082'`)
			execReplica(t, `DELETE FROM accounts WHERE id = '40000000-0000-4000-8000-000000000081'`)
		})

	assertDetects("prices", "week-hidden",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status) VALUES ('40000000-0000-4000-8000-000000000021', 'https://source.test.invalid/w.xlsx', repeat('1',64), 't', 'completed')`)
			execReplica(t, `INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status) VALUES ('40000000-0000-4000-8000-000000000022', '40000000-0000-4000-8000-000000000021', '2026-12-20', '2026-12-26', now(), 'failed')`)
			execReplica(t, `INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES ('2026-12-20', '2026-12-26', '40000000-0000-4000-8000-000000000022')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM official_current_revisions WHERE revision_id = '40000000-0000-4000-8000-000000000022'`)
			execReplica(t, `DELETE FROM official_revisions WHERE id = '40000000-0000-4000-8000-000000000022'`)
			execReplica(t, `DELETE FROM official_import_runs WHERE id = '40000000-0000-4000-8000-000000000021'`)
		})

	assertDetects("map", "withdrawn-shown",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO map_generations (id, generation_key, format, product_class, visibility, profile_id, profile_sha256, rights_sha256, source_revision, assertions_sha256, content_sha256, input_count, accepted_count, duplicate_count, quarantined_count, status)
				VALUES ('40000000-0000-4000-8000-000000000031', 'gen-test', 'abastevo.map-prepared-v1', 'PUBLIC_OVERLAY', 'PUBLIC', 'p1', repeat('1',64), repeat('2',64), 'r1', repeat('3',64), repeat('4',64), 0, 0, 0, 0, 'ACTIVE')`)
			execReplica(t, `INSERT INTO map_generation_revocations (id, generation_id, reason, source_reference, revoked_at) VALUES ('40000000-0000-4000-8000-000000000032', '40000000-0000-4000-8000-000000000031', 'license', 'ref-1', now())`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM map_generation_revocations WHERE generation_id = '40000000-0000-4000-8000-000000000031'`)
			execReplica(t, `DELETE FROM map_generations WHERE id = '40000000-0000-4000-8000-000000000031'`)
		})

	assertDetects("payments", "charged-after-leaving",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO accounts (id, alias, status) VALUES ('40000000-0000-4000-8000-000000000091', 'pay-exit-user', 'deleted')`)
			execReplica(t, `INSERT INTO payment_contracts (id, account_id, offer_id, source, environment, merchant, provider, remote_subscription_id, remote_customer_id, provider_status, cancel_at_period_end, last_event_at, created_at)
				VALUES ('40000000-0000-4000-8000-000000000092', '40000000-0000-4000-8000-000000000091', 'premium', 'stripe_card', 'production', 'abastevo', 'stripe', 'sub_test_exit', 'cus_test_exit', 'active', false, now() - interval '2 days', now() - interval '2 days')`)
			execReplica(t, `INSERT INTO payment_billing_exits (id, account_id, operation_key, reason, state, requested_at, last_event_at)
				VALUES ('40000000-0000-4000-8000-000000000093', '40000000-0000-4000-8000-000000000091', 'account-deletion', 'ACCOUNT_DELETION', 'PENDING', now() - interval '2 days', now() - interval '2 days')`)
			execReplica(t, `INSERT INTO payment_billing_exit_sources (id, exit_id, account_id, source, local_id, remote_id, offer_id, provider, environment, merchant, state, attempts, last_event_at, created_at)
				VALUES ('40000000-0000-4000-8000-000000000094', '40000000-0000-4000-8000-000000000093', '40000000-0000-4000-8000-000000000091', 'stripe_card', '40000000-0000-4000-8000-000000000092', 'sub_test_exit', 'premium', 'stripe', 'production', 'abastevo', 'PENDING', 1, now() - interval '2 days', now() - interval '2 days')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM payment_billing_exit_sources WHERE id = '40000000-0000-4000-8000-000000000094'`)
			execReplica(t, `DELETE FROM payment_billing_exits WHERE id = '40000000-0000-4000-8000-000000000093'`)
			execReplica(t, `DELETE FROM payment_contracts WHERE id = '40000000-0000-4000-8000-000000000092'`)
			execReplica(t, `DELETE FROM accounts WHERE id = '40000000-0000-4000-8000-000000000091'`)
		})

	assertDetects("backoffice", "entry-without-record",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO admin_sessions (id, token_lookup, token_salt, token_hash, csrf_salt, csrf_hash, key_fingerprint, created_at, last_seen_at, expires_at)
				VALUES ('40000000-0000-4000-8000-000000000041', repeat('a', 64), repeat('b', 32), repeat('c', 64), repeat('d', 32), repeat('e', 64), repeat('f', 12), now(), now(), now() + interval '4 hours')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM admin_sessions WHERE id = '40000000-0000-4000-8000-000000000041'`)
		})

	assertDetects("job-queue", "work-stuck",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO job_queue (id, kind, status, not_before, lease_expires_at) VALUES ('40000000-0000-4000-8000-000000000051', 'alerts-evaluate', 'leased', now() - interval '7 hours', now() + interval '5 minutes')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM job_queue WHERE id = '40000000-0000-4000-8000-000000000051'`)
		})

	assertDetects("public-site", "build-stuck",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO job_queue (id, kind, status, not_before, lease_expires_at) VALUES ('40000000-0000-4000-8000-000000000061', 'enterprise-portal-refresh', 'leased', now() - interval '13 hours', now() + interval '5 minutes')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM job_queue WHERE id = '40000000-0000-4000-8000-000000000061'`)
		})

	assertDetects("job-queue", "schedules-stopped",
		func(t *testing.T) {
			execReplica(t, `INSERT INTO job_queue (id, kind, status, dedupe_key, created_at) VALUES ('40000000-0000-4000-8000-000000000071', 'account-erasure-reconcile', 'done', 'schedule:account-erasure-reconcile-every-minute:old', now() - interval '15 minutes')`)
		},
		func(t *testing.T) {
			execReplica(t, `DELETE FROM job_queue WHERE id = '40000000-0000-4000-8000-000000000071'`)
		})
}

// B-BR-MODULE-09: disabled optional job kinds ignore late queued rows while
// still reporting dead and failing rows.
func TestDisabledJobsIgnoreLateButKeepDeadAndFailing(t *testing.T) {
	l := newLab(t)
	l.looker.DisabledJobs = []string{"lab-job"}
	l.exec(`INSERT INTO job_queue (id, kind, status, attempts, lease_token, not_before, last_error)
		VALUES (gen_random_uuid(), 'lab-job', 'queued', 0, 1, $1, '')`, l.now.Add(-2*time.Hour))
	l.expect("late disabled job stays quiet", l.look()+l.look(), "")

	l.exec(`UPDATE job_queue SET status = 'dead', attempts = 5`)
	l.expect("dead disabled job still alerts", l.look()+l.look(), "lab/jobs OPENED DEGRADED")
}

// B-BR-MODULE-05: a tiny RoundBudget ends the round early and the next tick
// picks up the remaining oldest signals.
func TestRoundBudgetPausesAndResumesOldest(t *testing.T) {
	c1 := Check{Name: "check-one", Rule: "B-BR-LAB-01", Says: "Um.", Level: Degraded, Every: time.Hour, Count: "SELECT lab_pause()"}
	c2 := Check{Name: "check-two", Rule: "B-BR-LAB-02", Says: "Dois.", Level: Degraded, Every: time.Hour, Count: "SELECT lab_pause()"}
	c3 := Check{Name: "check-three", Rule: "B-BR-LAB-03", Says: "Três.", Level: Degraded, Every: time.Hour, Count: "SELECT lab_pause()"}
	l := newLab(t, c1, c2, c3)
	l.exec(`CREATE FUNCTION lab_pause() RETURNS bigint LANGUAGE sql AS $$ SELECT 0::bigint FROM (SELECT pg_sleep(0.05)) s $$`)
	l.looker.RoundBudget = 20 * time.Millisecond

	if err := l.looker.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := l.number(`SELECT count(*) FROM module_signals`)
	if first == 0 || first >= 5 {
		t.Fatalf("first bounded round recorded %d signals, want between 1 and 4", first)
	}
	// Run enough ticks to finish all remaining signals.
	for range 6 {
		l.now = l.now.Add(time.Minute)
		if err := l.looker.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if total := l.number(`SELECT count(*) FROM module_signals`); total != 5 {
		t.Fatalf("after subsequent rounds recorded %d signals, want 5", total)
	}
}

// B-BR-MODULE-10: a check that fails to answer is asked again after five minutes,
// also when its contract asks once a day. The first failures are no news.
func TestBlindCheckRetriesFastAndReportsInBlind(t *testing.T) {
	daily := Check{Name: "daily", Rule: "B-BR-LAB-01", Says: "Diário.", Level: Degraded, Every: 24 * time.Hour, Count: "SELECT count(*) FROM lab_facts WHERE late"}
	l := newLab(t, daily)
	l.exec(`ALTER TABLE lab_facts RENAME TO lab_away`)

	told := func(when string, want int) {
		t.Helper()
		blind, err := Blind(t.Context(), l.pool)
		if err != nil || len(blind) != want {
			t.Fatalf("%s: blind = %+v, err = %v, want %d", when, blind, err, want)
		}
		if want == 1 && (blind[0].Module != "lab" || blind[0].Signal != "daily" || blind[0].Level != Unknown) {
			t.Fatalf("%s: blind = %+v", when, blind)
		}
	}
	answered := func(when string, want bool) {
		t.Helper()
		if got := l.number(`SELECT count(*) FROM module_signals WHERE signal = 'daily' AND look = 'HEALTHY'`) == 1; got != want {
			t.Fatalf("%s: answered = %v, want %v", when, got, want)
		}
	}

	l.look()
	told("one look ran out of time", 0)
	l.look()
	told("two looks", 0)
	l.exec(`ALTER TABLE lab_away RENAME TO lab_facts`)
	l.look()
	answered("five minutes after the fault ended", true)
	told("it answered", 0)

	// It breaks for good on the next day.
	l.exec(`ALTER TABLE lab_facts RENAME TO lab_away`)
	l.now = l.now.Add(24 * time.Hour)
	for range 2 {
		l.look()
		told("again one and two looks", 0)
	}
	l.look()
	told("three looks in a row", 1)

	// Who knows about it does not need a question that fails every five minutes.
	l.exec(`ALTER TABLE lab_away RENAME TO lab_facts`)
	l.look()
	answered("five minutes after it was told", false)
	told("nobody asked", 1)
	l.now = l.now.Add(time.Hour)
	l.look()
	answered("one hour after it was told", true)
	told("it answers", 0)
}

// B-BR-MODULE-07: schedules-stopped opens Broken while Looker itself stays alive.
func TestSchedulesStoppedDetectedWhileLookerAlive(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	ch := findCheck(t, "job-queue", "schedules-stopped")
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var told []string
	looker := Looker{
		Pool:      f.ScriptRuntimePool(t, role, secret, 2),
		Contracts: []Contract{{Module: "job-queue", Label: "Trabalhos", Checks: []Check{ch}}},
		Now:       func() time.Time { return now },
		Changed: func(_ context.Context, finding Finding, event Event) {
			told = append(told, finding.Module+"/"+finding.Signal+" "+string(event)+" "+string(finding.Level))
		},
	}
	mustExec(t, f, `INSERT INTO job_queue (id, kind, status, dedupe_key, created_at)
		VALUES (gen_random_uuid(), 'account-erasure-reconcile', 'done', 'schedule:account-erasure-reconcile-every-minute:last', $1)`, now.Add(-15*time.Minute))
	for range 2 {
		now = now.Add(Interval)
		if err := looker.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(strings.Join(told, "; "), "job-queue/schedules-stopped OPENED BROKEN") {
		t.Fatalf("told = %v, want job-queue/schedules-stopped OPENED BROKEN", told)
	}
}
