package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

// sourceWatch evaluates the three rules as the CronJob does, with one ledger.
type sourceWatch struct {
	*testing.T
	at      time.Time
	checks  map[string]sourcehealth.Check
	off     bool
	reads   int
	fault   error
	ledger  *alerts.Ledger
	notices []alerts.Alert
}

func newSourceWatch(t *testing.T) *sourceWatch {
	return &sourceWatch{T: t, at: time.Date(2026, 12, 7, 11, 5, 0, 0, time.UTC), checks: map[string]sourcehealth.Check{}, ledger: &alerts.Ledger{}}
}

func (w *sourceWatch) set(source string, state sourcehealth.State, reason string) {
	w.checks[source] = sourcehealth.Check{Source: source, State: state, Reason: reason, CheckedAt: w.at}
}

// eval returns the notices of one run as "name state detail".
func (w *sourceWatch) eval() (told []string, err error) {
	read := func(context.Context) ([]sourcehealth.Check, error) {
		w.reads++
		var out []sourcehealth.Check
		for _, source := range sourcehealth.Sources() { // the order of the database is by name
			if check, ok := w.checks[source.ID]; ok {
				out = append(out, check)
			}
		}
		slices.SortFunc(out, func(a, b sourcehealth.Check) int { return map[bool]int{true: -1, false: 1}[a.Source < b.Source] })
		return out, w.fault
	}
	log := &noticeLog{}
	_, _, err = runChecks(w.Context(), sourceRules(!w.off, read, func() time.Time { return w.at }), log, w.ledger, defaultRepeat, func() time.Time { return w.at })
	for _, notice := range log.got {
		told = append(told, notice.Name+" "+notice.State+" "+notice.Detail)
		if notice.Name != evalFailedRule && notice.Severity != alerts.SeverityWarning {
			w.Errorf("%s has severity %s", notice.Name, notice.Severity)
		}
	}
	return told, err
}

func (w *sourceWatch) want(want ...string) {
	w.Helper()
	got, err := w.eval()
	if err != nil {
		w.Fatal(err)
	}
	if !slices.Equal(got, want) {
		w.Errorf("on %s: told %q, want %q", w.at.Format(time.DateTime), got, want)
	}
}

// days lets time pass with every check made again each day.
func (w *sourceWatch) days(n int) {
	w.at = w.at.AddDate(0, 0, n)
	for source, check := range w.checks {
		check.CheckedAt = w.at
		w.checks[source] = check
	}
}

func TestSourcesSpeakWhenTheListChanges(t *testing.T) {
	w := newSourceWatch(t)
	w.set(sourcehealth.Survey, sourcehealth.Healthy, "")
	w.set(sourcehealth.Fines, sourcehealth.Off, sourcehealth.ReasonOff)
	w.set(sourcehealth.Enforcement, sourcehealth.Late, sourcehealth.ReasonImportOff)
	w.set(sourcehealth.Quality, sourcehealth.Healthy, sourcehealth.ReasonImportOff)
	w.want()
	w.set(sourcehealth.Tolls, sourcehealth.Late, sourcehealth.ReasonOld)
	w.want("sources_unhealthy firing road-tolls=LATE")
	w.want()
	w.days(29)
	w.want()
	w.set(sourcehealth.EnergyFlag, sourcehealth.Changed, sourcehealth.ReasonForm)
	w.want("sources_unhealthy firing energy-flag=CHANGED,road-tolls=LATE")
	w.days(29)
	w.want()
	w.days(1)
	w.want("sources_unhealthy firing energy-flag=CHANGED,road-tolls=LATE")
	w.set(sourcehealth.EnergyFlag, sourcehealth.Healthy, "")
	w.want("sources_unhealthy firing road-tolls=LATE")
	w.set(sourcehealth.Tolls, sourcehealth.Healthy, "")
	got, err := w.eval()
	if err != nil || len(got) != 1 || got[0][:len("sources_unhealthy resolved")] != "sources_unhealthy resolved" {
		t.Errorf("all is well again: told %q, %v", got, err)
	}
	w.want()
}

// Two days away call nobody, the third one speaks once, and so does the return.
func TestASourceThatIsAwaySpeaksOnTheThirdDay(t *testing.T) {
	w := newSourceWatch(t)
	all := sourcehealth.Sources()
	tolls := all[slices.IndexFunc(all, func(s sourcehealth.Source) bool { return s.ID == sourcehealth.Tolls })]
	signal := sourcehealth.Signal{Served: true, EditionOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	var before sourcehealth.Check
	for day, answer := range []string{sourcehealth.Answered, sourcehealth.ReasonGone, sourcehealth.ReasonGone, sourcehealth.ReasonGone, sourcehealth.ReasonGone, sourcehealth.Answered} {
		before = sourcehealth.Decide(tolls, w.at.Truncate(24*time.Hour), signal, answer, before)
		before.CheckedAt = w.at
		w.checks[tolls.ID] = before
		var want string
		switch day {
		case 3:
			want = "sources_unhealthy firing road-tolls=UNREACHABLE"
		case 5:
			want = "sources_unhealthy resolved road-tolls=UNREACHABLE"
		}
		got, err := w.eval()
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || day == 3 && got[0] != want) {
			t.Errorf("day %d: told %q, want %q", day, got, want)
		}
		if again, _ := w.eval(); len(again) != 0 {
			t.Errorf("day %d told again: %q", day, again)
		}
		w.at = w.at.AddDate(0, 0, 1)
	}
}

func TestAHeldSurveyRemindsOnceADay(t *testing.T) {
	w := newSourceWatch(t)
	w.checks[sourcehealth.Survey] = sourcehealth.Check{Source: sourcehealth.Survey, State: sourcehealth.Held, Reason: "price-jump", Detail: "2026-11-29 price-jump", CheckedAt: w.at}
	w.want("survey_held firing 2026-11-29 price-jump")
	w.at = w.at.Add(23*time.Hour + 55*time.Minute)
	w.want()
	w.at = w.at.Add(5 * time.Minute)
	w.want("survey_held firing 2026-11-29 price-jump")
	// A held file of another source is one of the list.
	w.days(0)
	w.checks[sourcehealth.Registry] = sourcehealth.Check{Source: sourcehealth.Registry, State: sourcehealth.Held, Reason: "row-drop", CheckedAt: w.at}
	w.want("sources_unhealthy firing anp-registry=HELD")
	delete(w.checks, sourcehealth.Registry)
	w.set(sourcehealth.Survey, sourcehealth.Healthy, "")
	if got, err := w.eval(); err != nil || len(got) != 2 {
		t.Errorf("accepted and published: told %q, %v", got, err)
	}
}

func TestACheckThatDoesNotRunIsTold(t *testing.T) {
	w := newSourceWatch(t)
	w.want("source_health_stale firing code=never_checked")
	w.set(sourcehealth.Survey, sourcehealth.Healthy, "")
	if got, _ := w.eval(); len(got) != 1 {
		t.Errorf("the first check: told %q", got)
	}
	w.at = w.at.Add(30 * time.Hour)
	w.want()
	w.at = w.at.Add(time.Minute)
	w.want("source_health_stale firing age_hours=30")
	w.at = w.at.Add(2 * time.Hour)
	w.want()
}

// Until somebody turns them on the rules read nothing, so an evaluator with the
// grants of an older release goes on working, and turning them off closes the rest.
func TestTheSourceAlertsStayOff(t *testing.T) {
	w := newSourceWatch(t)
	w.off, w.fault = true, errors.New("permission denied for table source_checks")
	w.set(sourcehealth.Tolls, sourcehealth.Late, sourcehealth.ReasonOld)
	w.want()
	if w.reads != 0 {
		t.Errorf("%d reads while off", w.reads)
	}
	w.off, w.fault = false, nil
	w.want("sources_unhealthy firing road-tolls=LATE")
	w.off = true
	if got, err := w.eval(); err != nil || len(got) != 1 {
		t.Errorf("turned off: told %q, %v", got, err)
	}
	w.off, w.fault = false, errors.New("permission denied for table source_checks")
	if got, err := w.eval(); err == nil || !slices.Equal(got, []string{"eval_failed firing code=check_failed rule=sources_unhealthy"}) {
		t.Errorf("without the grant: told %q, %v", got, err)
	}
}
