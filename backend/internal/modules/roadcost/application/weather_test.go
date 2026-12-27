package application

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSource struct {
	calls      atomic.Int32
	alerts     []Alert
	unreadable int
	err        error
	gate       chan struct{}
}

func (f *fakeSource) Active(context.Context) (Reading, error) {
	f.calls.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	return Reading{Alerts: f.alerts, Unreadable: f.unreadable}, f.err
}

func TestWeatherCachesFiltersAndMarksStale(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	source := &fakeSource{alerts: []Alert{
		{ID: "a", EndsAt: now.Add(time.Hour), Municipalities: []string{"4106902"}},
		{ID: "ended", EndsAt: now.Add(-time.Hour), Municipalities: []string{"4106902"}},
		{ID: "b", EndsAt: now.Add(time.Hour), Municipalities: []string{"3550308"}},
	}}
	weather := &Weather{Source: source, Now: func() time.Time { return now }}
	got, err := weather.ForMunicipality(context.Background(), "4106902")
	if err != nil || got.Stale || len(got.Alerts) != 1 || got.Alerts[0].ID != "a" {
		t.Fatalf("%+v %v", got, err)
	}
	if none, err := weather.ForMunicipality(context.Background(), "1100015"); err != nil || none.Alerts == nil || len(none.Alerts) != 0 {
		t.Fatalf("%+v %v", none, err)
	}
	if source.calls.Load() != 1 {
		t.Fatalf("%d calls", source.calls.Load())
	}
	source.err = errors.New("down")
	now = now.Add(20 * time.Minute)
	if got, err := weather.ForMunicipality(context.Background(), "4106902"); err != nil || !got.Stale || len(got.Alerts) != 1 {
		t.Fatalf("stale answer: %+v %v", got, err)
	}
	now = now.Add(30 * time.Second)
	_, _ = weather.ForMunicipality(context.Background(), "4106902")
	if source.calls.Load() != 2 {
		t.Fatalf("a failing source was asked again at once: %d", source.calls.Load())
	}
	now = now.Add(4 * time.Hour)
	if _, err := weather.ForMunicipality(context.Background(), "4106902"); !errors.Is(err, ErrWeatherUnavailable) {
		t.Fatalf("too old: %v", err)
	}
}

func TestWeatherFetchesOnceForParallelRequests(t *testing.T) {
	source := &fakeSource{gate: make(chan struct{}), alerts: []Alert{{ID: "a", EndsAt: time.Now().Add(time.Hour), Municipalities: []string{"4106902"}}}}
	weather := &Weather{Source: source}
	var group sync.WaitGroup
	var found atomic.Int32
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			if got, err := weather.ForMunicipality(context.Background(), "4106902"); err == nil && len(got.Alerts) == 1 {
				found.Add(1)
			}
		}()
	}
	for source.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	close(source.gate)
	group.Wait()
	if source.calls.Load() != 1 || found.Load() != 20 {
		t.Fatalf("%d calls, %d answers", source.calls.Load(), found.Load())
	}
}

// A copy too old to be shown is no reason to answer at once: everyone waits
// for the fetch in flight.
func TestWeatherWaitsWhenTheCopyIsTooOldToShow(t *testing.T) {
	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	source := &fakeSource{alerts: []Alert{{ID: "a", EndsAt: now.Add(9 * time.Hour), Municipalities: []string{"4106902"}}}}
	weather := &Weather{Source: source, Now: func() time.Time { return now }}
	if _, err := weather.ForMunicipality(context.Background(), "4106902"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(4 * time.Hour)
	source.gate = make(chan struct{})
	first := make(chan error, 1)
	go func() {
		_, err := weather.ForMunicipality(context.Background(), "4106902")
		first <- err
	}()
	for source.calls.Load() != 2 {
		time.Sleep(time.Millisecond)
	}
	second := make(chan error, 1)
	go func() {
		_, err := weather.ForMunicipality(context.Background(), "4106902")
		second <- err
	}()
	select {
	case err := <-second:
		t.Fatalf("answered before the fetch ended: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(source.gate)
	if a, b := <-first, <-second; a != nil || b != nil || source.calls.Load() != 2 {
		t.Fatalf("%v %v after %d calls", a, b, source.calls.Load())
	}
}

// B-BR-ROAD-09: a source that stopped answering is told once, then once an hour
// while it lasts, and the last good alerts stay.
func TestWeatherTellsAFailingSourceOnce(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	source := &fakeSource{alerts: []Alert{{ID: "a", EndsAt: now.Add(24 * time.Hour), Municipalities: []string{"4106902"}}}}
	var told []string
	weather := &Weather{
		Source: source, Now: func() time.Time { return now },
		Trouble: func(_ context.Context, err error) { told = append(told, err.Error()) },
	}
	ask := func(after time.Duration) (CityAlerts, error) {
		now = now.Add(after)
		return weather.ForMunicipality(context.Background(), "4106902")
	}
	if _, err := ask(0); err != nil || len(told) != 0 {
		t.Fatalf("%v %q", err, told)
	}
	source.err = errors.New("alerts unreadable")
	for range 3 {
		if got, err := ask(20 * time.Minute); err != nil || len(got.Alerts) != 1 {
			t.Fatalf("the last good alerts are gone: %+v %v", got, err)
		}
	}
	if len(told) != 1 || told[0] != "alerts unreadable" {
		t.Fatalf("told %q, want one line", told)
	}
	if _, err := ask(time.Hour); err != nil || len(told) != 2 {
		t.Fatalf("after an hour: %v %q", err, told)
	}
	source.err = nil
	if _, err := ask(20 * time.Minute); err != nil || len(told) != 2 {
		t.Fatalf("recovered: %v %q", err, told)
	}
	source.err = errors.New("down")
	if _, err := ask(20 * time.Minute); err != nil || len(told) != 3 || told[2] != "down" {
		t.Fatalf("a new failure: %v %q", err, told)
	}
}

func TestWeatherTellsAlertsLeftOut(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	source := &fakeSource{unreadable: 2, alerts: []Alert{{ID: "a", EndsAt: now.Add(time.Hour), Municipalities: []string{"4106902"}}}}
	var told []string
	weather := &Weather{
		Source: source, Now: func() time.Time { return now },
		Trouble: func(_ context.Context, err error) { told = append(told, err.Error()) },
	}
	if got, err := weather.ForMunicipality(context.Background(), "4106902"); err != nil || len(got.Alerts) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if len(told) != 1 || told[0] != "2 weather alerts unreadable" {
		t.Fatalf("told %q", told)
	}
}
