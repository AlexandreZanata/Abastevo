package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/defensetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// base is a fake primary database.
type base struct {
	down      bool
	noStop    bool
	left      bool
	settings  Settings
	orders    []Order
	incidents map[string]domain.Incident
	saves     int
	reports   []Report
	answered  []string
	reading   func() // runs in the middle of a reading
}

var errDown = errors.New("down")

func (b *base) Leave(context.Context, string) error {
	b.left = true
	return nil
}

func (b *base) Settings(context.Context) (Settings, error) {
	if b.down {
		return Settings{}, errDown
	}
	out := b.settings
	if b.reading != nil {
		b.reading()
	}
	return out, nil
}

func (b *base) AnswerOrder(_ context.Context, order int64, instance, server, result string) error {
	if b.down {
		return errDown
	}
	b.answered = append(b.answered, fmt.Sprintf("%d %s %s %s", order, instance, server, result))
	return nil
}

func (b *base) Orders(_ context.Context, instance string, after int64) ([]Order, error) {
	var out []Order
	for _, o := range b.orders {
		if o.ID > after {
			out = append(out, o)
		}
	}
	if b.down {
		return nil, errDown
	}
	return out, nil
}

func (b *base) SaveIncident(_ context.Context, _, _ string, i domain.Incident) error {
	if b.down {
		return errDown
	}
	if b.incidents == nil {
		b.incidents = map[string]domain.Incident{}
	}
	b.incidents[i.ID] = i
	b.saves++
	return nil
}

func (b *base) Report(_ context.Context, r Report) error {
	if b.down {
		return errDown
	}
	b.reports = append(b.reports, r)
	return nil
}

func (b *base) StopEverywhere(context.Context) (int64, error) {
	if b.down || b.noStop {
		return 0, errDown
	}
	b.settings.Mode, b.settings.ChangedBy = domain.Off, "server"
	b.settings.Revision++
	return b.settings.Revision, nil
}

type process struct {
	*Watch
	*base
	t   *testing.T
	now time.Time
	log *strings.Builder
}

func newProcess(t *testing.T, ceiling, chosen domain.Mode) *process {
	t.Helper()
	b := &base{settings: Settings{Mode: chosen, Revision: 1}}
	out := &process{base: b, t: t, now: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC), log: &strings.Builder{}}
	out.Watch = &Watch{Engine: defensetest.Engine(t, out.now, domain.Off), Store: b, Ceiling: ceiling, Instance: "process-1", Now: func() time.Time { return out.now },
		Server: func(context.Context) string { return "primary" },
		Log: func(_ context.Context, _ slog.Level, event, _ string, attrs ...slog.Attr) {
			fmt.Fprintln(out.log, event, attrs)
		}}
	return out
}

func (p *process) after(d time.Duration) *process {
	p.now = p.now.Add(d)
	p.Cycle(context.Background())
	return p
}

func (p *process) flood(address string) {
	client := domain.Exemptions{}.Client(address)
	for range defensetest.Flood + 10 {
		p.Engine.Record(p.now, domain.Event{Client: client, Region: "SP", Signals: domain.Read})
	}
}

func (p *process) slowed(address string) bool {
	client := domain.Exemptions{}.Client(address)
	for range 200 {
		if _, ok := p.Engine.Allow(p.now, client, domain.Reads, 0); !ok {
			return true
		}
	}
	return false
}

func (p *process) is(mode domain.Mode, why string) {
	p.t.Helper()
	got, reason, _ := p.State()
	if got != mode || reason != why || p.Engine.Mode() != mode {
		p.t.Fatalf("%v (%s), engine %v; want %v (%s)", got, reason, p.Engine.Mode(), mode, why)
	}
}

func TestTheLowerOfTheTwoSwitchesCounts(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Act)
	p.is(domain.Off, WhyStarting)
	p.after(0).is(domain.Act, WhyChosen)

	p = newProcess(t, domain.Observe, domain.Act)
	p.after(0).is(domain.Observe, WhyCeiling)

	p = newProcess(t, domain.Act, domain.Off)
	p.after(0).is(domain.Off, WhyChosen)
	p.base.settings.Mode, p.base.settings.Revision = domain.Suggest, 2
	p.after(CycleEvery).is(domain.Suggest, WhyChosen)
	if r := p.base.reports[len(p.base.reports)-1]; r.Mode != domain.Suggest || r.Revision != 2 || r.Server != "primary" || r.Instance != "process-1" {
		t.Fatalf("%+v", r)
	}
}

func TestIncidentsAndStatusReachTheDatabase(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Act).after(0)
	quiet := len(p.base.reports)
	for range 5 {
		p.after(CycleEvery)
	}
	if len(p.base.reports) != quiet {
		t.Fatal("a quiet process wrote every cycle")
	}
	if p.after(CycleEvery); len(p.base.reports) != quiet+1 {
		t.Fatal("a quiet process was silent for a minute")
	}
	p.flood("203.0.113.9")
	p.after(CycleEvery)
	if len(p.incidents) != 1 || len(p.base.reports[len(p.base.reports)-1].Status.Holds) != 1 || !p.slowed("203.0.113.9") || p.slowed("203.0.113.10") {
		t.Fatalf("%+v", p.incidents)
	}
}

func TestLostDatabaseKeepsIncidentsAndStartsNothingNew(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Act).after(0)
	p.flood("203.0.113.9")
	p.down = true
	p.after(CycleEvery)
	p.is(domain.Act, WhyChosen)
	p.after(3 * time.Minute)
	p.flood("203.0.113.20")
	p.after(CycleEvery)
	if !p.slowed("203.0.113.9") || p.slowed("203.0.113.20") {
		t.Fatal("an old reading started a measure, or ended one")
	}
	p.down = false
	p.after(CycleEvery)
	if len(p.incidents) != 1 {
		t.Fatalf("lost: %+v", p.incidents)
	}
	for _, i := range p.incidents {
		if i.Clients != 2 {
			t.Fatalf("the newest state was not stored: %+v", i)
		}
	}
}

func TestLocalStopWinsUntilTheOwnerChoosesAgain(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Act).after(0)
	p.flood("203.0.113.9")
	if !p.Stop(context.Background()) || p.base.settings.Mode != domain.Off || p.slowed("203.0.113.9") {
		t.Fatal("not stopped at once and everywhere")
	}
	p.is(domain.Off, WhyStopped)

	p = newProcess(t, domain.Act, domain.Act).after(0)
	p.noStop = true
	if p.Stop(context.Background()) {
		t.Fatal("said that every server stopped")
	}
	for range 10 {
		p.after(CycleEvery).is(domain.Off, WhyStopped)
	}
	p.base.settings.Revision = 2 // the owner chose act again
	p.after(CycleEvery).is(domain.Act, WhyChosen)

	// Stopped before the first reading.
	p = newProcess(t, domain.Act, domain.Act)
	p.noStop = true
	p.Stop(context.Background())
	p.after(0).is(domain.Off, WhyStopped)
	p.after(CycleEvery).is(domain.Off, WhyStopped)
}

// The owner chose act while this server could not read it, and then somebody
// stopped this server. The old choice must not start it again.
func TestLocalStopWinsOverAChoiceFromBeforeIt(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Observe).after(0)
	p.base.settings.Mode, p.base.settings.Revision = domain.Act, 2
	p.down = true
	p.after(CycleEvery)
	if p.Stop(context.Background()) {
		t.Fatal("said that every server stopped")
	}
	p.down = false
	for range 3 {
		p.after(CycleEvery).is(domain.Off, WhyStopped)
	}
	p.base.settings.AI = true // a choice about the AI says nothing about the mode
	p.after(CycleEvery).is(domain.Off, WhyStopped)
	p.base.settings.Revision = 3
	p.after(CycleEvery).is(domain.Act, WhyChosen)

	// The stop arrives in the middle of a reading.
	for _, everywhere := range []bool{true, false} {
		p = newProcess(t, domain.Act, domain.Act).after(0)
		p.noStop = !everywhere
		p.base.reading = func() {
			p.base.reading = nil
			if p.Stop(context.Background()) != everywhere {
				t.Fatal("wrong answer")
			}
		}
		p.after(CycleEvery).is(domain.Off, WhyStopped)
		p.after(CycleEvery).is(domain.Off, WhyStopped)
		p.base.settings.Mode = domain.Act
		p.base.settings.Revision++
		p.after(CycleEvery).is(domain.Act, WhyChosen)
	}
}

func TestSteadyAttackIsStoredEachMinuteAndLoggedOnce(t *testing.T) {
	p := newProcess(t, domain.Observe, domain.Observe).after(0)
	for range 5 {
		p.flood("203.0.113.9") // the peak
	}
	p.after(CycleEvery)
	saves := p.saves
	for range 5 * 6 {
		p.flood("203.0.113.9")
		p.after(CycleEvery)
	}
	if got := p.saves - saves; got < 5 || got > 12 {
		t.Fatalf("stored %d times in five minutes", got)
	}
	if n := strings.Count(p.log.String(), "defense.incident"); n > 2 { // it opens and gets worse
		t.Fatalf("%d lines for one incident:\n%s", n, p.log)
	}
}

func TestRepeatedFailuresTurnTheDefenceOff(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Act).after(0)
	for range mostFailures - 1 {
		p.Failed()
	}
	p.is(domain.Act, WhyChosen)
	p.Failed()
	p.is(domain.Off, WhyBroken)
	p.base.settings.Revision = 9
	p.after(CycleEvery).is(domain.Off, WhyBroken)

	// A failure inside a cycle counts too and leaves the loop alive.
	p = newProcess(t, domain.Act, domain.Act).after(0)
	p.Server = func(context.Context) string { panic("secret value") }
	p.now = p.now.Add(time.Hour)
	for range mostFailures {
		p.guarded(context.Background())
	}
	p.is(domain.Off, WhyBroken)
	if strings.Contains(p.log.String(), "secret value") {
		t.Fatal("the log shows the value of a panic")
	}
}

func TestOrdersAreCarriedOutOnceAndAnswered(t *testing.T) {
	p := newProcess(t, domain.Suggest, domain.Suggest).after(0)
	p.flood("203.0.113.9")
	p.after(CycleEvery)
	var incident domain.Incident
	for _, incident = range p.incidents {
	}
	if p.slowed("203.0.113.9") || incident.Suspects[0].State != domain.Offered {
		t.Fatalf("%+v", incident)
	}
	ref := incident.Suspects[0].Ref
	p.orders = []Order{{ID: 7, Kind: OrderApprove, Incident: incident.ID, Refs: []string{ref}}, {ID: 8, Kind: OrderApprove, Incident: "another", Refs: []string{ref}}, {ID: 9, Kind: "rm -rf"}}
	p.after(CycleEvery)
	if !p.slowed("203.0.113.9") {
		t.Fatal("the approval did nothing")
	}
	want := []string{"7 process-1 primary done", "8 process-1 primary not_found", "9 process-1 primary not_found"}
	if !slices.Equal(p.answered, want) {
		t.Fatalf("%q", p.answered)
	}
	p.orders = append(p.orders, Order{ID: 10, Kind: OrderRelease, Refs: []string{ref}})
	p.after(CycleEvery)
	if p.slowed("203.0.113.9") {
		t.Fatal("the release did nothing")
	}
	p.after(CycleEvery) // order 7 is still in the table and must not come back
	if p.slowed("203.0.113.9") {
		t.Fatal("an old approval ran again")
	}
	// An answer waits for the database like an incident does.
	p.answered = nil
	p.orders = append(p.orders, Order{ID: 11, Kind: OrderReleaseAll})
	p.Server = func(context.Context) string { p.down = true; return "primary" }
	p.after(CycleEvery)
	if len(p.answered) != 0 {
		t.Fatal("answered without a database")
	}
	p.down = false
	p.Server = func(context.Context) string { return "primary" }
	if p.after(CycleEvery); !slices.Equal(p.answered, []string{"11 process-1 primary not_found"}) {
		t.Fatalf("%q", p.answered)
	}
}

func TestRunEndsWithItsContext(t *testing.T) {
	p := newProcess(t, domain.Act, domain.Act)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	for deadline := time.Now().Add(5 * time.Second); p.Engine.Mode() != domain.Act; {
		if time.Now().After(deadline) {
			t.Fatal("never read the mode")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	if !p.base.left {
		t.Fatal("a restart looks like silence")
	}
}
