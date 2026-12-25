package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type records struct{ lines []string }

func (r *records) Info(_ context.Context, code, _ string, args ...any) {
	r.lines = append(r.lines, fmt.Sprint(code, args))
}

func (r *records) Warn(ctx context.Context, code, msg string, args ...any) {
	r.Info(ctx, code, msg, args...)
}

type fakeStore struct {
	scans      []application.RuleCursor
	results    []application.ScanResult
	scanErr    error
	dispatches int
	batches    []application.DispatchResult
}

func (f *fakeStore) EvaluateDue(_ context.Context, after application.RuleCursor, _ time.Time, budget time.Duration) (application.ScanResult, error) {
	if budget != RunBudget {
		return application.ScanResult{}, errors.New("unbounded run")
	}
	f.scans = append(f.scans, after)
	var got application.ScanResult
	if len(f.results) > 0 {
		got, f.results = f.results[0], f.results[1:]
	}
	return got, f.scanErr
}

func (f *fakeStore) Dispatch(_ context.Context, _ time.Time, limit int) (application.DispatchResult, error) {
	if limit != dispatchBatch {
		return application.DispatchResult{}, errors.New("unbounded batch")
	}
	f.dispatches++
	var got application.DispatchResult
	if len(f.batches) > 0 {
		got, f.batches = f.batches[0], f.batches[1:]
	}
	return got, nil
}

var rule = application.RuleCursor{AccountID: "account-identifier", RuleID: "rule-identifier"}

func TestEvaluateContinuesAPassAndPacesTheNext(t *testing.T) {
	now := time.Date(2026, time.October, 20, 13, 0, 0, 0, time.UTC)
	log := &records{}
	store := &fakeStore{results: []application.ScanResult{
		{Read: 3, Candidates: 2, Lapsed: 1, Next: rule},
		{Read: 1, Done: true},
		{Read: 4, Done: true},
	}}
	handler := &Evaluate{Enabled: true, Store: store, Now: func() time.Time { return now }, Log: log}
	run := func(at time.Duration) {
		t.Helper()
		now = now.Add(at)
		if err := handler.Handle(context.Background(), platform.Job{}); err != nil {
			t.Fatal(err)
		}
	}
	run(0)
	run(time.Minute) // continues from the cursor
	run(time.Minute) // the pass is over and the next one is not due
	if len(store.scans) != 2 || store.scans[0] != (application.RuleCursor{}) || store.scans[1] != rule {
		t.Fatalf("scans %+v", store.scans)
	}
	run(PassInterval)
	if len(store.scans) != 3 || store.scans[2] != (application.RuleCursor{}) {
		t.Fatalf("next pass %+v", store.scans)
	}
	logged := strings.Join(log.lines, "\n")
	if !strings.Contains(logged, "rules_read=3") || !strings.Contains(logged, "candidates=2") || strings.Contains(logged, "identifier") {
		t.Fatalf("counters %s", logged)
	}
}

func TestEvaluateKeepsItsPlaceAfterAFailure(t *testing.T) {
	store := &fakeStore{results: []application.ScanResult{{Read: 10, Failed: 10, Next: rule}}, scanErr: errors.New("unavailable")}
	handler := &Evaluate{Enabled: true, Store: store, Now: time.Now, Log: &records{}}
	if err := handler.Handle(context.Background(), platform.Job{}); err == nil {
		t.Fatal("failure hidden")
	}
	store.scanErr = nil
	if err := handler.Handle(context.Background(), platform.Job{}); err != nil || store.scans[1] != rule {
		t.Fatalf("retry %v %+v", err, store.scans)
	}
}

func TestDispatchDrainsUntilAShortBatch(t *testing.T) {
	log := &records{}
	full := application.DispatchResult{Dispatched: 20, Dropped: 4, Skipped: 1}
	store := &fakeStore{batches: []application.DispatchResult{full, full, {Dispatched: 2}}}
	handler := Dispatch{Enabled: true, Store: store, Now: time.Now, Log: log}
	if err := handler.Handle(context.Background(), platform.Job{}); err != nil || store.dispatches != 3 {
		t.Fatalf("%v after %d batches", err, store.dispatches)
	}
	if logged := strings.Join(log.lines, "\n"); !strings.Contains(logged, "dispatched=42") || !strings.Contains(logged, "dropped=8") || !strings.Contains(logged, "deferred=2") {
		t.Fatalf("counters %s", logged)
	}
}

// A job queued before the switch went off does nothing.
func TestSwitchOffEvaluatesAndDispatchesNothing(t *testing.T) {
	store := &fakeStore{}
	for _, handler := range []platform.Handler{
		&Evaluate{Store: store, Now: time.Now, Log: &records{}},
		Dispatch{Store: store, Now: time.Now, Log: &records{}},
	} {
		if err := handler.Handle(context.Background(), platform.Job{}); err != nil || handler.Version() != 1 {
			t.Fatal(err)
		}
	}
	if len(store.scans) != 0 || store.dispatches != 0 {
		t.Fatal("the switch is off")
	}
}

// A pass that could not read its first page has not started: the queue's retry
// reads again instead of reporting success.
func TestEvaluateRetriesAPassThatReadNothing(t *testing.T) {
	now := time.Date(2026, time.October, 20, 13, 0, 0, 0, time.UTC)
	store := &fakeStore{scanErr: errors.New("unavailable")}
	handler := &Evaluate{Enabled: true, Store: store, Now: func() time.Time { return now }, Log: &records{}}
	if err := handler.Handle(context.Background(), platform.Job{}); err == nil {
		t.Fatal("failure hidden")
	}
	store.scanErr, now = nil, now.Add(time.Minute)
	if err := handler.Handle(context.Background(), platform.Job{}); err != nil || len(store.scans) != 2 {
		t.Fatalf("retry %v read %d times", err, len(store.scans))
	}
}
