//go:build integration

package adapters

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	communityjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/jobs"
	forumjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
	qualityjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/jobs"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func mustAction(t *testing.T, id, caseID, actor, action, reason string, at time.Time) domain.Action {
	t.Helper()
	a, _, err := domain.NewAction(domain.ActionParams{
		ID: id, CaseID: caseID, ActorID: actor,
		Action: action, Reason: reason, OccurredAt: at,
	})
	if err != nil {
		t.Fatalf("new action: %v", err)
	}
	return a
}

func captureEnqueue(jobs *[][3]string) func(context.Context, pgx.Tx, string, []byte, string) error {
	return func(_ context.Context, _ pgx.Tx, kind string, payload []byte, dedupe string) error {
		*jobs = append(*jobs, [3]string{kind, string(payload), dedupe})
		return nil
	}
}

// B-BR-012 end to end: the operator decides, the worker drains the queue with
// the handlers that consume decisions, and no decision ends as a dead job.
func TestDecisionWithoutRecomputeLeavesNoDeadJob(t *testing.T) {
	s, pool := freshStore(t)
	ctx := t.Context()
	handlers := map[string]platformjobs.Handler{}
	for _, h := range []platformjobs.Handler{
		communityjobs.Consensus{}, communityjobs.TrustAffected{}, forumjobs.ModerationApplied{}, qualityjobs.ReportReviewed{},
	} {
		handlers[h.Kind()] = h
	}
	worker := platformjobs.Dispatcher{Queue: platformjobs.NewQueue(pool), Handlers: handlers, WorkerID: "synthetic-worker"}
	ports := application.ActPorts{
		Clock: time.Now, NewID: platformjobs.NewUUIDv4, Store: s,
		SettleComment: func(context.Context, pgx.Tx, string, bool) error { return nil },
		EnqueueJob: func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := platformjobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		},
	}
	for i, tc := range []struct{ target, action, status string }{
		{domain.TargetObservation, domain.ActionReview, domain.StatusInReview},
		{domain.TargetObservation, domain.ActionResolve, domain.StatusResolved},
		{domain.TargetObservation, domain.ActionDismiss, domain.StatusRejected},
		{domain.TargetContribution, domain.ActionDismiss, domain.StatusRejected},
		{domain.TargetComment, domain.ActionInvalidate, domain.StatusResolved},
		{domain.TargetComment, domain.ActionDismiss, domain.StatusRejected},
		{domain.TargetContributor, domain.ActionReview, domain.StatusInReview},
		{domain.TargetCommunityAccount, domain.ActionResolve, domain.StatusResolved},
	} {
		t.Run(tc.target+" "+tc.action, func(t *testing.T) {
			c := mustCase(t, fmt.Sprintf("c0000000-0000-4000-8000-%012d", i+1), tc.target,
				fmt.Sprintf("b0000000-0000-4000-8000-%012d", i+1), domain.PriorityP2, domain.ContributionReasonSpam, time.Now())
			if _, _, err := s.OpenCase(ctx, c); err != nil {
				t.Fatal(err)
			}
			if _, err := application.Act(ctx, ports, application.Caller{OperatorID: "op-7"},
				application.ActDTO{CaseID: c.ID, Action: tc.action, Reason: "reviewed"}); err != nil {
				t.Fatalf("act: %v", err)
			}
			for found := true; found; {
				var err error
				if found, err = worker.RunOnce(ctx); err != nil {
					t.Fatalf("worker: %v", err)
				}
			}
			var left int
			var trail string
			if err := pool.QueryRow(ctx, `SELECT count(*), coalesce(string_agg(concat_ws(' ', status, last_error), ', '), '')
FROM job_queue WHERE dedupe_key LIKE 'moderation:'||$1||':%'`, c.ID).Scan(&left, &trail); err != nil || left != 0 {
				t.Errorf("jobs after the decision = %d (%s), %v", left, trail, err)
			}
			got, err := s.Get(ctx, c.ID)
			if err != nil || got.Status != tc.status {
				t.Errorf("case = %+v, %v", got, err)
			}
			history, err := s.ListActions(ctx, c.ID)
			if err != nil || len(history) != 1 || history[0].Action != tc.action || history[0].ActorID != "op-7" {
				t.Errorf("audit = %+v, %v", history, err)
			}
		})
	}
}

func TestRecordActionMovesStatusAndEnqueues(t *testing.T) {
	s, _ := freshStore(t)
	ctx := context.Background()
	base := time.Now().Truncate(time.Millisecond)
	c := mustCase(t, "c0000000-0000-4000-8000-000000000001",
		domain.TargetObservation, "b0000000-0000-4000-8000-000000000001",
		domain.PriorityP2, "report", base)
	if _, _, err := s.OpenCase(ctx, c); err != nil {
		t.Fatal(err)
	}
	var jobs [][3]string
	a := mustAction(t, "a0000000-0000-4000-8000-000000000001", c.ID,
		"op-7", domain.ActionInvalidate, "confirmed fake price", base.Add(time.Minute))
	id, err := s.RecordAction(ctx, a, domain.StatusResolved,
		"community-consensus", []byte(`{"version":1}`), "moderation:"+c.ID+":"+a.ID,
		captureEnqueue(&jobs))
	if err != nil || id != a.ID {
		t.Fatalf("record = %q, %v", id, err)
	}
	got, err := s.Get(ctx, c.ID)
	if err != nil || got.Status != domain.StatusResolved {
		t.Errorf("case status = %+v, %v", got, err)
	}
	history, err := s.ListActions(ctx, c.ID)
	if err != nil || len(history) != 1 || history[0].ActorID != "op-7" {
		t.Errorf("audit = %+v, %v", history, err)
	}
	if len(jobs) != 1 || jobs[0][0] != "community-consensus" {
		t.Errorf("jobs = %v", jobs)
	}
}

func TestRecordActionRollsBackOnEnqueueFailure(t *testing.T) {
	s, _ := freshStore(t)
	ctx := context.Background()
	base := time.Now().Truncate(time.Millisecond)
	c := mustCase(t, "c0000000-0000-4000-8000-000000000001",
		domain.TargetObservation, "b0000000-0000-4000-8000-000000000001",
		domain.PriorityP2, "report", base)
	if _, _, err := s.OpenCase(ctx, c); err != nil {
		t.Fatal(err)
	}
	a := mustAction(t, "a0000000-0000-4000-8000-000000000001", c.ID,
		"op-7", domain.ActionInvalidate, "confirmed fake price", base.Add(time.Minute))
	failing := func(context.Context, pgx.Tx, string, []byte, string) error {
		return context.DeadlineExceeded
	}
	if _, err := s.RecordAction(ctx, a, domain.StatusResolved,
		"community-consensus", []byte(`{}`), "dedupe", failing); err == nil {
		t.Fatal("enqueue failure accepted")
	}
	// Both the audit row and the status move rolled back together.
	got, err := s.Get(ctx, c.ID)
	if err != nil || got.Status != domain.StatusOpen {
		t.Errorf("case status after rollback = %+v, %v", got, err)
	}
	history, err := s.ListActions(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Errorf("orphaned audit rows after rollback: %+v", history)
	}
}

func TestRecordActionRefusesTerminalCase(t *testing.T) {
	s, _ := freshStore(t)
	ctx := context.Background()
	base := time.Now().Truncate(time.Millisecond)
	c := mustCase(t, "c0000000-0000-4000-8000-000000000001",
		domain.TargetObservation, "b0000000-0000-4000-8000-000000000001",
		domain.PriorityP2, "report", base)
	if _, _, err := s.OpenCase(ctx, c); err != nil {
		t.Fatal(err)
	}
	first := mustAction(t, "a0000000-0000-4000-8000-000000000001", c.ID,
		"op-7", domain.ActionResolve, "substantiated", base.Add(time.Minute))
	if _, err := s.RecordAction(ctx, first, domain.StatusResolved,
		"", nil, "", nil); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	second := mustAction(t, "a0000000-0000-4000-8000-000000000002", c.ID,
		"op-7", domain.ActionDismiss, "late dismiss", base.Add(2*time.Minute))
	if _, err := s.RecordAction(ctx, second, domain.StatusRejected,
		"", nil, "", nil); err == nil {
		t.Error("post-closure action accepted")
	}
	history, err := s.ListActions(ctx, c.ID)
	if err != nil || len(history) != 1 {
		t.Errorf("audit after refusal = %+v, %v", history, err)
	}
}
