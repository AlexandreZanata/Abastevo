//go:build integration

package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// TestDeadJobReviewOnTheRuntimeScriptRole runs the review the way staging
// does (`kubectl exec … -c api -- /ops jobs …`): on the login provisioned by
// infra/db/runtime-role.sql. It can read the backlog and append an
// acknowledgement, never rewrite one.
func TestDeadJobReviewOnTheRuntimeScriptRole(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	admin := platformjobs.NewQueue(f.Admin)
	if _, err := platformjobs.Enqueue(ctx, f.Admin, "anp-import", []byte(`{}`), "", 1, time.Time{}); err != nil {
		t.Fatal(err)
	}
	job, err := admin.Claim(ctx, "anp-import", "w-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Fail(ctx, job.ID, job.LeaseToken, 0, "anp: essential columns not found"); err != nil {
		t.Fatal(err)
	}

	role, secret := f.ProvisionScriptRole(t)
	runtime := platformjobs.NewQueue(f.ScriptRuntimePool(t, role, secret, 2))
	var out bytes.Buffer
	if err := printDeadJobs(ctx, &out, runtime, 10); err != nil {
		t.Fatalf("list on the runtime login: %v", err)
	}
	if !strings.Contains(out.String(), job.ID+"\tanp-import\t1\t") {
		t.Errorf("listing = %q", out.String())
	}
	out.Reset()
	if err := acknowledgeDeadJobs(ctx, &out, runtime, ackDeadArgs{
		reason: "weekly summary, never a station file", operator: "ops-test", ids: []string{job.ID},
	}); err != nil {
		t.Fatalf("acknowledge on the runtime login: %v", err)
	}
	if _, dead, _, err := runtime.Backlog(ctx); err != nil || dead != 0 {
		t.Errorf("backlog on the runtime login = dead %d, %v; want 0", dead, err)
	}
	pool := f.ScriptRuntimePool(t, role, secret, 1)
	for _, stmt := range []string{
		"UPDATE job_dead_acknowledgements SET reason = 'rewritten'",
		"DELETE FROM job_dead_acknowledgements",
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Errorf("runtime login ran %q", stmt)
		}
	}
}
