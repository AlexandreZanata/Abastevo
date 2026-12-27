package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrWeatherUnavailable means INMET never answered and nothing is cached.
var ErrWeatherUnavailable = errors.New("weather alerts unavailable")

// Alert is one INMET alert; the words are INMET's.
type Alert struct {
	ID           string    `json:"id"`
	Event        string    `json:"event"`
	Severity     string    `json:"severity"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	Risks        []string  `json:"risks"`
	Instructions []string  `json:"instructions"`
	SourceURL    string    `json:"source_url"`
	// Municipalities are the IBGE codes the alert covers.
	Municipalities []string `json:"-"`
}

// Reading is one answer of the source.
type Reading struct {
	Alerts []Alert
	// Unreadable counts the alerts left out because they do not follow the known
	// profile. A closed alert is not one of them.
	Unreadable int
}

// AlertSource fetches every active alert in one call.
type AlertSource interface {
	Active(ctx context.Context) (Reading, error)
}

const (
	weatherFresh = 15 * time.Minute
	// weatherRetry keeps a failing source from being asked on every request.
	weatherRetry = time.Minute
	// weatherStale is how long the last answer is still shown, marked stale.
	weatherStale = 3 * time.Hour
	// weatherReminder is how often a trouble that lasts is told again.
	weatherReminder = time.Hour
	fetchTimeout    = 12 * time.Second
)

// Weather caches the active alerts of the whole country.
type Weather struct {
	Source AlertSource
	Now    func() time.Time
	// Trouble hears that the source failed or that alerts were left out: once
	// when it starts and once an hour while it lasts.
	Trouble func(ctx context.Context, err error)

	mu       sync.Mutex
	fetched  time.Time
	tried    time.Time
	told     time.Time // when the present trouble was last told
	byCity   map[string][]Alert
	inFlight chan struct{}
}

// CityAlerts is the answer for one municipality.
type CityAlerts struct {
	FetchedAt time.Time
	Stale     bool
	Alerts    []Alert
}

func (w *Weather) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// ForMunicipality returns the alerts that have not ended for one IBGE code.
func (w *Weather) ForMunicipality(ctx context.Context, ibge string) (CityAlerts, error) {
	if err := w.refresh(ctx); err != nil {
		return CityAlerts{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	age := now.Sub(w.fetched)
	if w.fetched.IsZero() || age > weatherStale {
		return CityAlerts{}, ErrWeatherUnavailable
	}
	answer := CityAlerts{FetchedAt: w.fetched, Stale: age > weatherFresh+weatherRetry, Alerts: []Alert{}}
	for _, alert := range w.byCity[ibge] {
		if alert.EndsAt.After(now) {
			answer.Alerts = append(answer.Alerts, alert)
		}
	}
	return answer, nil
}

// refresh lets one request fetch while the others wait for its result, or
// go on with a copy that can still be shown.
func (w *Weather) refresh(ctx context.Context) error {
	w.mu.Lock()
	now := w.now()
	if now.Sub(w.fetched) < weatherFresh || now.Sub(w.tried) < weatherRetry {
		waiting := w.inFlight
		cached := !w.fetched.IsZero() && now.Sub(w.fetched) <= weatherStale
		w.mu.Unlock()
		if waiting == nil || cached {
			return nil
		}
		select {
		case <-waiting:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	w.tried = now
	done := make(chan struct{})
	w.inFlight = done
	w.mu.Unlock()

	// The fetch serves everyone: it must not die with one caller.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()
	reading, err := w.Source.Active(fetchCtx)
	w.tell(ctx, now, reading, err)

	w.mu.Lock()
	defer w.mu.Unlock()
	w.inFlight = nil
	close(done)
	if err != nil {
		return nil //nolint:nilerr // the caller falls back to the cached answer
	}
	byCity := map[string][]Alert{}
	for _, alert := range reading.Alerts {
		for _, code := range alert.Municipalities {
			byCity[code] = append(byCity[code], alert)
		}
	}
	w.byCity, w.fetched = byCity, now
	return nil
}

// tell reports a source that failed or left alerts out, without repeating it at
// every try. A clean answer ends the trouble, so the next one is told at once.
func (w *Weather) tell(ctx context.Context, now time.Time, reading Reading, err error) {
	if err == nil && reading.Unreadable > 0 {
		err = fmt.Errorf("%d weather alerts unreadable", reading.Unreadable)
	}
	w.mu.Lock()
	speak := err != nil && (w.told.IsZero() || now.Sub(w.told) >= weatherReminder)
	if err == nil {
		w.told = time.Time{}
	} else if speak {
		w.told = now
	}
	w.mu.Unlock()
	if speak && w.Trouble != nil {
		w.Trouble(ctx, err)
	}
}
