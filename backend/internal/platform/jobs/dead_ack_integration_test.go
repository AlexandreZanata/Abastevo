//go:build integration

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
)

// killJob enqueues one single-attempt job and fails it into DEAD.
func killJob(t *testing.T, q *Queue, kind string) string {
	t.Helper()
	ctx := context.Background()
	if _, err := Enqueue(ctx, q.pool, kind, []byte(`{}`), "", 1, time.Time{}); err != nil {
		t.Fatal(err)
	}
	job, err := q.Claim(ctx, kind, "w-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if status, err := q.Fail(ctx, job.ID, job.LeaseToken, 0, "anp: essential columns not found"); err != nil || status != "dead" {
		t.Fatalf("fail = %q, %v; want dead", status, err)
	}
	return job.ID
}

func deadCount(t *testing.T, q *Queue) int64 {
	t.Helper()
	_, dead, _, err := q.Backlog(context.Background())
	if err != nil {
		t.Fatalf("backlog: %v", err)
	}
	return dead
}

func TestAcknowledgedDeathStopsCountingUntilTheJobDiesAgain(t *testing.T) {
	q, _ := freshQueue(t)
	ctx := context.Background()
	id := killJob(t, q, "anp-import")
	other := killJob(t, q, "verify-evidence")
	if got := deadCount(t, q); got != 2 {
		t.Fatalf("dead = %d, want 2", got)
	}

	if err := q.AcknowledgeDead(ctx, id, "weekly summary sent to the station importer", "ops-a"); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if got := deadCount(t, q); got != 1 {
		t.Errorf("dead after acknowledgement = %d, want 1", got)
	}
	listed, err := q.ListDead(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != other || listed[0].Kind != "verify-evidence" {
		t.Errorf("unacknowledged dead jobs = %+v, want only %s", listed, other)
	}
	// History is kept: the job row is still dead with its diagnosis.
	var status, lastErr string
	if err := q.pool.QueryRow(ctx, "SELECT status, last_error FROM job_queue WHERE id = $1", id).Scan(&status, &lastErr); err != nil {
		t.Fatal(err)
	}
	if status != "dead" || lastErr != "anp: essential columns not found" {
		t.Errorf("acknowledged job row = %q/%q, want unchanged dead row", status, lastErr)
	}
	if err := q.AcknowledgeDead(ctx, id, "again", "ops-a"); !errors.Is(err, ErrAlreadyAcknowledged) {
		t.Errorf("second acknowledgement = %v, want ErrAlreadyAcknowledged", err)
	}

	// A replay that dies again is a new death and counts again.
	if err := q.ReplayDead(ctx, id, "operator: retry once"); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if err := q.AcknowledgeDead(ctx, id, "not dead now", "ops-a"); !errors.Is(err, ErrNotDead) {
		t.Errorf("acknowledging a queued job = %v, want ErrNotDead", err)
	}
	job, err := q.Claim(ctx, "anp-import", "w-1", time.Minute)
	if err != nil {
		t.Fatalf("replayed claim: %v", err)
	}
	if _, err := q.Fail(ctx, job.ID, job.LeaseToken, 0, "still broken"); err != nil {
		t.Fatal(err)
	}
	if got := deadCount(t, q); got != 2 {
		t.Errorf("dead after second death = %d, want 2", got)
	}
	if err := q.AcknowledgeDead(ctx, id, "second death reviewed", "ops-b"); err != nil {
		t.Fatalf("acknowledge second death: %v", err)
	}
	var acks int
	if err := q.pool.QueryRow(ctx, "SELECT count(*) FROM job_dead_acknowledgements WHERE job_id = $1", id).Scan(&acks); err != nil {
		t.Fatal(err)
	}
	if acks != 2 {
		t.Errorf("acknowledgement rows = %d, want one per death", acks)
	}
}

func TestAcknowledgeDeadRejectsUnknownJobsAndBlankAudit(t *testing.T) {
	q, _ := freshQueue(t)
	ctx := context.Background()
	id := killJob(t, q, "import")
	if err := q.AcknowledgeDead(ctx, "4f0c0d43-9a43-4a3b-9b8e-2b7c1d1e0f00", "unknown job", "ops-a"); !errors.Is(err, ErrNotDead) {
		t.Errorf("unknown job = %v, want ErrNotDead", err)
	}
	if err := q.AcknowledgeDead(ctx, "not-a-uuid", "bad id", "ops-a"); err == nil {
		t.Error("malformed id accepted")
	}
	for _, c := range []struct{ reason, operator string }{{"", "ops-a"}, {"  ", "ops-a"}, {"ok reason", ""}} {
		if err := q.AcknowledgeDead(ctx, id, c.reason, c.operator); err == nil {
			t.Errorf("acknowledgement with reason %q operator %q accepted", c.reason, c.operator)
		}
	}
	if got := deadCount(t, q); got != 1 {
		t.Errorf("dead = %d after rejected acknowledgements, want 1", got)
	}
}

func TestDeadAcknowledgementsAreAppendOnly(t *testing.T) {
	q, _ := freshQueue(t)
	ctx := context.Background()
	id := killJob(t, q, "import")
	if err := q.AcknowledgeDead(ctx, id, "reviewed: cannot succeed", "ops-a"); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"UPDATE job_dead_acknowledgements SET reason = 'rewritten'",
		"DELETE FROM job_dead_acknowledgements",
		"TRUNCATE job_dead_acknowledgements",
	} {
		if _, err := q.pool.Exec(ctx, stmt); err == nil {
			t.Errorf("%s succeeded on append-only history", stmt)
		}
	}
	if got := deadCount(t, q); got != 0 {
		t.Errorf("dead = %d, want the acknowledgement to survive", got)
	}
}
