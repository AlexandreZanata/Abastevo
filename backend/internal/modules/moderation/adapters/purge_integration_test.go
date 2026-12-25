//go:build integration

package adapters

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
)

func TestPurgeClosedCases(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	old := now.Add(-400 * 24 * time.Hour)
	// One long-closed case with audit rows (due), one recent closed
	// case (kept), one old but still open case (never touched).
	seed := func(id, target, status string, opened time.Time) {
		if _, err := pool.Exec(ctx, `INSERT INTO moderation_cases
			(id, target_type, target_id, status, priority, reason, opened_at, policy_version)
			VALUES ($1::uuid, 'OBSERVATION', $2, $3, 'P2', 'r', $4, 'moderation-v1')`,
			id, target, status, opened); err != nil {
			t.Fatalf("seed case: %v", err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO moderation_actions
			(id, case_id, actor_id, action, reason, occurred_at, policy_version)
			VALUES (gen_random_uuid(), $1::uuid, 'op-7', 'RESOLVE', 'r', $2, 'moderation-v1')`, id, opened); err != nil {
			t.Fatalf("seed action: %v", err)
		}
	}
	seed("c0000000-0000-4000-8000-000000000001", "b0000000-0000-4000-8000-000000000001", domain.StatusResolved, old)
	seed("c0000000-0000-4000-8000-000000000002", "b0000000-0000-4000-8000-000000000002", domain.StatusResolved, now)
	seed("c0000000-0000-4000-8000-000000000003", "b0000000-0000-4000-8000-000000000003", domain.StatusOpen, old)

	cases, actions, oldest, err := s.PurgeClosedCases(ctx, now.Add(-365*24*time.Hour), 500)
	if err != nil {
		t.Fatalf("purge = %v", err)
	}
	if cases != 1 || actions != 1 {
		t.Errorf("purged cases=%d actions=%d, want 1/1", cases, actions)
	}
	if oldest.IsZero() || oldest.After(old) || oldest.Before(old.Add(-time.Minute)) {
		t.Errorf("oldest = %v want ~%v", oldest, old)
	}
	var leftCases, leftActions int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM moderation_cases`).Scan(&leftCases); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM moderation_actions`).Scan(&leftActions); err != nil {
		t.Fatal(err)
	}
	if leftCases != 2 || leftActions != 2 {
		t.Errorf("remaining cases=%d actions=%d, want 2/2", leftCases, leftActions)
	}
	// Converges: nothing due anymore.
	cases, actions, oldest, err = s.PurgeClosedCases(ctx, now.Add(-365*24*time.Hour), 500)
	if err != nil || cases != 0 || actions != 0 || !oldest.IsZero() {
		t.Errorf("second purge = %d/%d %v %v", cases, actions, oldest, err)
	}
}

// The 12 months of a closed case count from its last action, the one that
// closed it. A closed case without any action counts from its opening.
func TestPurgeCountsFromTheClosingAction(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	cutoff := now.Add(-365 * 24 * time.Hour)
	ago := func(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }
	type action struct {
		name string
		at   time.Time
	}
	for name, c := range map[string]struct {
		opened  time.Time
		actions []action
	}{
		"keep: closed yesterday":                    {ago(400), []action{{domain.ActionResolve, ago(1)}}},
		"keep: dismissed yesterday":                 {ago(400), []action{{domain.ActionDismiss, ago(1)}}},
		"keep: reviewed long ago, closed yesterday": {ago(400), []action{{domain.ActionReview, ago(390)}, {domain.ActionInvalidate, ago(1)}}},
		"keep: closed exactly at the cutoff":        {ago(400), []action{{domain.ActionBlock, cutoff}}},
		"keep: only a review, yesterday":            {ago(400), []action{{domain.ActionReview, ago(1)}}},
		"keep: no action, opened recently":          {ago(300), nil},
		"purge: closed long ago":                    {ago(900), []action{{domain.ActionReview, ago(800)}, {domain.ActionResolve, ago(380)}}},
		"purge: no action, opened long ago":         {ago(400), nil},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO moderation_cases (id, target_type, target_id, status, priority, reason, opened_at, policy_version)
			VALUES (md5($1)::uuid, 'OBSERVATION', md5($1), 'RESOLVED', 'P2', $1, $2, 'moderation-v1')`, name, c.opened); err != nil {
			t.Fatal(name, err)
		}
		for _, a := range c.actions {
			if _, err := pool.Exec(ctx, `INSERT INTO moderation_actions (id, case_id, actor_id, action, reason, occurred_at, policy_version)
				VALUES (gen_random_uuid(), md5($1)::uuid, 'op-7', $2, 'r', $3, 'moderation-v1')`, name, a.name, a.at); err != nil {
				t.Fatal(name, err)
			}
		}
	}
	cases, actions, oldest, err := s.PurgeClosedCases(ctx, cutoff, 2)
	if err != nil || cases != 2 || actions != 2 {
		t.Errorf("purge = %d cases, %d actions, %v; want 2 and 2", cases, actions, err)
	}
	// Closed 380 days ago, opened 400 days ago without an action: the second is older.
	if !oldest.Equal(ago(400)) {
		t.Errorf("oldest = %v, want %v", oldest, ago(400))
	}
	var left string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(reason, '; ' ORDER BY reason) FILTER (WHERE reason NOT LIKE 'keep: %'), '') || '|' || count(*) FROM moderation_cases`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "|6" {
		t.Errorf("left %q, want only the six kept cases", left)
	}
}

// Both reads of the purge walk the index of closed cases by opening date, so
// recent and open cases cost nothing.
func TestPurgeReadsOnlyOldClosedCases(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO moderation_cases (id, target_type, target_id, status, priority, reason, opened_at, policy_version)
		SELECT md5('case-'||n)::uuid, 'OBSERVATION', n::text, CASE WHEN n % 3 = 0 THEN 'OPEN' ELSE 'RESOLVED' END, 'P2', 'r',
			now() - CASE WHEN n <= 60 THEN interval '400 days' ELSE interval '10 days' END, 'moderation-v1' FROM generate_series(1, 12000) n;
		INSERT INTO moderation_actions (id, case_id, actor_id, action, reason, occurred_at, policy_version)
		SELECT gen_random_uuid(), id, 'op-7', 'RESOLVE', 'r', now() - interval '5 days', 'moderation-v1' FROM moderation_cases WHERE status = 'RESOLVED';
		ANALYZE moderation_cases; ANALYZE moderation_actions;`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../db/queries/moderation/moderation.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"OldestClosedCase :one", "DueClosedCases :many"} {
		query := strings.Split(strings.Split(string(raw), "-- name: "+name+"\n")[1], ";\n")[0]
		query = strings.NewReplacer("@cutoff", "now() - interval '365 days'", "@batch", "500",
			"@after_opened_at", "'0001-01-01'", "@after_id", "'00000000-0000-0000-0000-000000000000'").Replace(query)
		rows, err := pool.Query(ctx, "EXPLAIN "+query)
		if err != nil {
			t.Fatal(name, err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(name, err)
		}
		if plan := strings.Join(lines, "\n"); !strings.Contains(plan, "moderation_cases_closed_idx") || strings.Contains(plan, "Seq Scan") {
			t.Errorf("%s does not use its indexes:\n%s", name, plan)
		}
	}
}

// A case never outlives its audit rows: one that another session holds keeps
// them and waits, and the rest of the batch still goes.
func TestPurgeClosedCasesKeepsCaseAndAuditTogether(t *testing.T) {
	s, pool := freshStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cutoff := time.Now().Add(-365 * 24 * time.Hour)
	// Seven cases opened at the same instant, two audit rows each.
	if _, err := pool.Exec(ctx, `WITH due AS (
		INSERT INTO moderation_cases (id, target_type, target_id, status, priority, reason, opened_at, policy_version)
		SELECT gen_random_uuid(), 'OBSERVATION', gen_random_uuid(), 'RESOLVED', 'P2', 'r', $1, 'moderation-v1' FROM generate_series(1, 7)
		RETURNING id)
		INSERT INTO moderation_actions (id, case_id, actor_id, action, reason, occurred_at, policy_version)
		SELECT gen_random_uuid(), id, 'op-7', 'RESOLVE', 'r', $1, 'moderation-v1' FROM due, generate_series(1, 2)`,
		cutoff.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	var held string
	if err := holder.QueryRow(ctx, `SELECT id::text FROM moderation_cases ORDER BY id LIMIT 1 FOR UPDATE`).Scan(&held); err != nil {
		t.Fatal(err)
	}
	purge := func(wantCases, wantActions int64) {
		t.Helper()
		limited, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		cases, actions, _, err := s.PurgeClosedCases(limited, cutoff, 2)
		if err != nil || cases != wantCases || actions != wantActions {
			t.Errorf("purge = %d cases, %d actions, %v; want %d and %d", cases, actions, err, wantCases, wantActions)
		}
	}
	left := func() (cases, heldActions, actions int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM moderation_cases),
			(SELECT count(*) FROM moderation_actions WHERE case_id = $1::uuid), (SELECT count(*) FROM moderation_actions)`, held).
			Scan(&cases, &heldActions, &actions); err != nil {
			t.Fatal(err)
		}
		return cases, heldActions, actions
	}
	purge(6, 12)
	if cases, heldActions, actions := left(); cases != 1 || heldActions != 2 || actions != 2 {
		t.Errorf("left %d cases and %d actions, %d of the held case; want 1, 2 and 2", cases, actions, heldActions)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	purge(1, 2)
	if cases, _, actions := left(); cases != 0 || actions != 0 {
		t.Errorf("left %d cases and %d actions after the last run", cases, actions)
	}
}
