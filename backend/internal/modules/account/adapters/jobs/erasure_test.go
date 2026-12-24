package jobs

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

func TestErasureJobAttemptsEveryCleanupDespiteFailures(t *testing.T) {
	steps := []struct {
		name string
		err  error
	}{
		{name: "erasure", err: errors.New("erasure failure")},
		{name: "verifiers", err: errors.New("code cleanup failure")},
		{name: "audit", err: errors.New("audit cleanup failure")},
		{name: "proposals", err: errors.New("proposal cleanup failure")},
	}
	for _, failed := range []int{-1, 0, 1, 2, 3, 4} {
		var attempted [4]int
		run := func(i int) func(context.Context) error {
			return func(context.Context) error {
				attempted[i]++
				if failed == i || failed == len(steps) {
					return steps[i].err
				}
				return nil
			}
		}
		handler := Erasure{
			Reconcile: run(0), PurgeEmailCodes: run(1), PurgeRecoveryAudit: run(2), PurgeExpiredProposals: run(3),
		}
		err := handler.Handle(t.Context(), jobs.Job{Payload: []byte(`{"version":1}`)})
		for i, step := range steps {
			if attempted[i] != 1 {
				t.Errorf("run with failure %d: %s attempted %d times", failed, step.name, attempted[i])
			}
			if got, want := errors.Is(err, step.err), failed == i || failed == len(steps); got != want {
				t.Errorf("run with failure %d: %s error = %v, expected %v", failed, step.name, err, want)
			}
		}
		if failed == -1 && err != nil {
			t.Errorf("successful cleanup returned %v", err)
		}
	}
}

// Work that is only unfinished is not a failed attempt: the durable request is
// reclaimed by the next tick, so the job must not die waiting for it.
func TestErasureJobSucceedsWhileWorkRemains(t *testing.T) {
	broken := errors.New("cleanup failure")
	for name, c := range map[string]struct{ reconcile, purge, want error }{
		"pending":              {reconcile: fmt.Errorf("pass: %w", application.ErrErasurePending)},
		"pending with failure": {reconcile: application.ErrErasurePending, purge: broken, want: broken},
		"failure":              {reconcile: broken, want: broken},
	} {
		ok := func(context.Context) error { return nil }
		handler := Erasure{
			Reconcile:          func(context.Context) error { return c.reconcile },
			PurgeEmailCodes:    func(context.Context) error { return c.purge },
			PurgeRecoveryAudit: ok, PurgeExpiredProposals: ok,
		}
		err := handler.Handle(t.Context(), jobs.Job{Payload: []byte(`{"version":1}`)})
		if (c.want == nil && err != nil) || (c.want != nil && !errors.Is(err, c.want)) || errors.Is(err, application.ErrErasurePending) {
			t.Error(name, err)
		}
	}
}
