package jobs

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const observation = "11111111-1111-4111-8111-111111111111"

type fakeSweeper struct {
	calls  []string
	fail   map[string]error
	counts Counts
	batch  int
}

func (f *fakeSweeper) step(ctx context.Context, name string, batch int) error {
	if _, bounded := ctx.Deadline(); !bounded {
		return errors.New("a pass without a time limit")
	}
	f.calls, f.batch = append(f.calls, name), batch
	return f.fail[name]
}

func (f *fakeSweeper) Settle(ctx context.Context, batch int) (int, error) {
	return f.counts.Settled, f.step(ctx, "settle", batch)
}

func (f *fakeSweeper) Release(ctx context.Context, batch int) (app.ReleaseResult, error) {
	return f.counts.ReleaseResult, f.step(ctx, "release", batch)
}

func (f *fakeSweeper) Forget(ctx context.Context, batch int) (int, error) {
	return f.counts.Forgotten, f.step(ctx, "forget", batch)
}

func run(payload string) platform.Job { return platform.Job{Payload: []byte(payload)} }

// A failed step never keeps the others from running, and the job reports it.
func TestSweepRunsEveryStep(t *testing.T) {
	broken := errors.New("broken")
	for _, failing := range []string{"", "settle", "release", "forget"} {
		sweeper := &fakeSweeper{fail: map[string]error{failing: broken}, counts: Counts{Settled: 2}}
		var reported []Counts
		handler := Sweep{Service: sweeper, Report: func(_ context.Context, c Counts) { reported = append(reported, c) }}
		err := handler.Handle(context.Background(), run(`{"version":1}`))
		if errors.Is(err, broken) != (failing != "") || !slices.Equal(sweeper.calls, []string{"settle", "release", "forget"}) ||
			sweeper.batch != SweepBatch || len(reported) != 1 || reported[0].Settled != 2 {
			t.Fatalf("%q: %v %v %v", failing, err, sweeper.calls, reported)
		}
	}
	quiet := Sweep{Service: &fakeSweeper{}, Report: func(context.Context, Counts) { t.Error("an empty pass was logged") }}
	if err := quiet.Handle(context.Background(), run(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{`{}`, `{"version":2}`, `x`} {
		sweeper := &fakeSweeper{}
		if err := (Sweep{Service: sweeper}).Handle(context.Background(), run(payload)); !errors.Is(err, domain.ErrInvalid) || len(sweeper.calls) != 0 {
			t.Fatalf("%s: %v", payload, err)
		}
	}
	if err := (Sweep{}).Handle(context.Background(), run(`{"version":1}`)); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatal(err)
	}
}

// B-BR-COIN-19: the schedule has no switch, so pending visits always finish.
func TestSweepScheduleIsAlwaysOn(t *testing.T) {
	s := SweepSchedule()
	if !s.Enabled || s.Interval != time.Minute || !s.Coalesce || s.Kind != (Sweep{}).Kind() || s.Version != (Sweep{}).Version() {
		t.Fatalf("schedule: %+v", s)
	}
	if payload := s.Build("any"); payload["version"] != 1 || len(payload) != 1 {
		t.Fatalf("payload: %v", payload)
	}
}

func TestVisitJobEnvelope(t *testing.T) {
	broken := errors.New("broken")
	var recorded []string
	handler := Visit{Record: func(_ context.Context, id string) error {
		recorded = append(recorded, id)
		return broken
	}}
	payload, dedupe, err := VisitJob(observation)
	if err != nil || dedupe != "coins-visit:"+observation {
		t.Fatal(dedupe, err)
	}
	if err := handler.Handle(context.Background(), run(string(payload))); !errors.Is(err, broken) || !slices.Equal(recorded, []string{observation}) {
		t.Fatalf("a failure must reach the queue: %v %v", err, recorded)
	}
	for _, bad := range []string{`{"version":1}`, `{"version":2,"observation_id":"` + observation + `"}`, `{"version":1,"observation_id":"x"}`} {
		if err := handler.Handle(context.Background(), run(bad)); !errors.Is(err, domain.ErrInvalid) || len(recorded) != 1 {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	if err := (Visit{}).Handle(context.Background(), run(string(payload))); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatal(err)
	}
}
