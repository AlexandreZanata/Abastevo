//go:build integration

package adapters_test

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/jackc/pgx/v5/pgxpool"
)

// killJob leaves a job as its last failed attempt would: dead, under a lease
// token no earlier death had.
func killJob(t *testing.T, admin *pgxpool.Pool, id string) {
	t.Helper()
	if _, err := admin.Exec(t.Context(), `UPDATE job_queue SET status='dead',attempts=max_attempts,
 lease_token=lease_token+1,lease_expires_at=NULL,worker_id='',last_error='synthetic failure' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
}

func closureJobID(t *testing.T, fx deviceFixtureState, operation string) string {
	t.Helper()
	var id string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT job_id::text FROM org_closure_requests WHERE org_id=$1 AND operation_id=$2`,
		fx.scope.OrgID().String(), operation).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func replayRequest(t *testing.T, scope kernel.OrgScope, job string) enterprisesuite.JobReplay {
	t.Helper()
	return enterprisesuite.JobReplay{Scope: scope, JobID: job, OperatorID: "5d0f7b0a-1c1e-4c56-8a0b-6a4f2b9d8e22", Reason: "cause_fixed"}
}

func refusedReplay(t *testing.T, o enterprisesuite.Options, request enterprisesuite.JobReplay, want error) {
	t.Helper()
	before := jobState(t, o.Pool, request.JobID)
	if _, err := enterprisesuite.ReplayDeadJob(t.Context(), o, request); !errors.Is(err, want) {
		t.Fatalf("replay = %v, want %v", err, want)
	}
	if after := jobState(t, o.Pool, request.JobID); after != before {
		t.Fatalf("refused replay changed the job: %q to %q", before, after)
	}
}

func jobState(t *testing.T, pool *pgxpool.Pool, id string) (state string) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE((SELECT status||'/'||attempts||'/'||last_error FROM job_queue WHERE id=$1),'')`,
		id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

// replayedOnce sends the same replay twice at once and then again: one call
// requeues the job, the others say so, and the company log has one more event.
func replayedOnce(t *testing.T, admin *pgxpool.Pool, o enterprisesuite.Options, request enterprisesuite.JobReplay, action string, events int) {
	t.Helper()
	type outcome struct {
		result enterprisesuite.JobReplayResult
		err    error
	}
	done := make(chan outcome, 2)
	for range 2 {
		go func() {
			result, err := enterprisesuite.ReplayDeadJob(t.Context(), o, request)
			done <- outcome{result, err}
		}()
	}
	first, second := <-done, <-done
	if first.err != nil || second.err != nil || first.result.Already == second.result.Already {
		t.Fatalf("concurrent replay = %+v %v / %+v %v", first.result, first.err, second.result, second.err)
	}
	again, err := enterprisesuite.ReplayDeadJob(t.Context(), o, request)
	if err != nil || !again.Already {
		t.Fatalf("repeated replay = %+v %v", again, err)
	}
	var queued bool
	var recorded int
	if err := admin.QueryRow(t.Context(), `SELECT j.status='queued' AND j.attempts=0 AND j.last_error='operator replay: '||$4,
 (SELECT count(*) FROM org_audit_events WHERE org_id=$2 AND action=$3 AND actor_id=$5 AND reason_code=$4)
 FROM job_queue j WHERE j.id=$1`, request.JobID, request.Scope.OrgID().String(), action, request.Reason, request.OperatorID).
		Scan(&queued, &recorded); err != nil || !queued || recorded != events {
		t.Fatalf("replay state: queued=%v events=%d err=%v", queued, recorded, err)
	}
}
