package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type retentionRun struct{ err error }

func (r retentionRun) PurgeExpired(context.Context, *kernel.OrgID, time.Time) (app.RetentionResult, error) {
	return app.RetentionResult{PurgedSessions: 3}, r.err
}

// B-BR-EMP-649: the run that went on after a company that failed still counts
// as failed, and not as postponed, so the queue tries it again.
func TestRetentionHandsTheFailureOfOneCompanyToTheRetry(t *testing.T) {
	job := jobs.Job{Kind: app.RetentionKind, Payload: json.RawMessage(`{"version":1}`)}
	one := errors.Join(app.ErrUnavailable)
	err := app.RetentionHandler{Store: retentionRun{one}}.Handle(t.Context(), job)
	if !errors.Is(err, app.ErrUnavailable) {
		t.Fatal("the failure of one company was not reported", err)
	}
	if delay, postponed := jobs.Postponed(err); postponed {
		t.Fatal("a failure was hidden as a wait", delay)
	}
	if err := (app.RetentionHandler{Store: retentionRun{}}).Handle(t.Context(), job); err != nil {
		t.Fatal("a whole run failed", err)
	}
}
