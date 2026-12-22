package main

import (
	"context"
	"testing"
	"time"

	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type retryTestHandler struct{}

func (retryTestHandler) Kind() string                           { return "retry-test" }
func (retryTestHandler) Version() int                           { return 7 }
func (retryTestHandler) Handle(context.Context, jobs.Job) error { return nil }

func TestSpacedHandlerKeepsTheHandlerAndSpacesItsRetries(t *testing.T) {
	handler := spaced(retryTestHandler{}, []time.Duration{time.Minute, time.Hour})
	if handler.Kind() != "retry-test" || handler.Version() != 7 || handler.Handle(t.Context(), jobs.Job{}) != nil {
		t.Fatal("the wrapper changed the handler")
	}
	backoff, ok := handler.(jobs.Backoff)
	if !ok {
		t.Fatal("the dispatcher cannot see the waits")
	}
	for attempt, want := range map[int32]time.Duration{0: time.Minute, 1: time.Minute, 2: time.Hour, 3: time.Hour, 90: time.Hour} {
		if got := backoff.RetryDelay(attempt); got != want {
			t.Errorf("wait after attempt %d = %s, want %s", attempt, got, want)
		}
	}
}

func total(waits []time.Duration) (sum time.Duration) {
	for _, wait := range waits {
		sum += wait
	}
	return sum
}

func TestRetryPlansFitTheirDeadlines(t *testing.T) {
	// The API queues verify-evidence with five attempts.
	if len(verifyEvidenceWaits) != 4 {
		t.Fatalf("%d waits for five attempts", len(verifyEvidenceWaits))
	}
	if span := total(verifyEvidenceWaits); span < 45*time.Minute || span > (evidenceapp.SessionHardCap-evidenceapp.CleanupMargin)/4 {
		t.Errorf("photo retries take %s: too short for an outage or too close to the expiry", span)
	}
	if len(officialImportWaits) != officialImportAttempts-1 {
		t.Fatalf("%d waits for %d attempts", len(officialImportWaits), officialImportAttempts)
	}
	// Longer than a source outage, over before the next daily discovery.
	if span := total(officialImportWaits); span < 4*time.Hour || span > 12*time.Hour {
		t.Errorf("import retries take %s", span)
	}
}
