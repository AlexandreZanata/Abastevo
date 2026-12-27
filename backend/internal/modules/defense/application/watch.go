// Package application runs the defence: Watch inside each API process and
// Keeper inside the worker of the primary (B-BR-DEF).
package application

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

const (
	// CycleEvery is the pause between two readings of the mode.
	CycleEvery = 10 * time.Second
	// reportEvery keeps a quiet process visible in the backoffice.
	reportEvery = time.Minute
	// storeTime bounds one cycle: the connection is shared with other counts.
	storeTime = 8 * time.Second
	// oldAfter without a reading, nobody new is slowed.
	oldAfter = 2 * time.Minute
	// mostFailures of the defence itself turn it off until a restart.
	mostFailures = 5
	maxPending   = 200
	maxAnswers   = 100
)

// Why the mode in force is what it is.
const (
	WhyChosen   = "chosen"
	WhyCeiling  = "ceiling"  // the server allows less than what was chosen
	WhyStopped  = "stopped"  // the local command
	WhyBroken   = "broken"   // repeated failures of the defence itself
	WhyStarting = "starting" // no reading yet
)

// Settings is what the owner chose.
type Settings struct {
	Mode      domain.Mode
	AI        bool
	Revision  int64
	ChangedAt time.Time
	ChangedBy string
}

// Order kinds that a process obeys.
const (
	OrderApprove    = "approve"
	OrderRelease    = "release"
	OrderReleaseAll = "release_all"
)

// Order is one decision of the owner for a process.
type Order struct {
	ID       int64
	Kind     string
	Incident string
	Refs     []string
}

// answer is what this process did with an order.
type answer struct {
	order  int64
	result string
}

// Report is one row about one process.
type Report struct {
	Instance string
	Server   string
	Started  time.Time
	Mode     domain.Mode
	Why      string
	Revision int64
	Status   domain.Snapshot
}

// WatchStore is the primary database, for both servers.
type WatchStore interface {
	Settings(ctx context.Context) (Settings, error)
	Orders(ctx context.Context, instance string, after int64) ([]Order, error)
	// AnswerOrder stores the result next to the order: it outlives the process.
	AnswerOrder(ctx context.Context, order int64, instance, server, result string) error
	SaveIncident(ctx context.Context, instance, server string, incident domain.Incident) error
	Report(ctx context.Context, report Report) error
	// StopEverywhere stores off and answers the revision that says so.
	StopEverywhere(ctx context.Context) (revision int64, err error)
	// Leave says that this process ended on purpose.
	Leave(ctx context.Context, instance string) error
}

// Watch keeps one engine in step with the choice of the owner. Its fields are
// set once, before Run.
type Watch struct {
	Engine   *domain.Engine
	Store    WatchStore
	Ceiling  domain.Mode
	Instance string
	Started  time.Time
	// Server says primary or follower.
	Server func(context.Context) string
	Now    func() time.Time
	// Every is the pause between two cycles; zero means CycleEvery.
	Every time.Duration
	Log   func(ctx context.Context, level slog.Level, event, message string, attrs ...slog.Attr)

	cycle sync.Mutex // one cycle at a time; never held while a request waits

	mu       sync.Mutex
	settings Settings
	read     time.Time // of the last good reading; zero before the first
	stopped  bool
	stops    int   // counts the local stops
	stopRev  int64 // newest revision that the local stop overrules; zero when unknown
	failures int

	after    int64
	pending  map[string]domain.Incident
	told     map[string]string // what the log already says of an open incident
	answers  []answer
	reported time.Time
	last     Report
}

// decide works out the mode in force. Call it with mu held.
func (w *Watch) decide() (domain.Mode, string) {
	switch {
	case w.failures >= mostFailures:
		return domain.Off, WhyBroken
	case w.stopped:
		return domain.Off, WhyStopped
	case w.read.IsZero():
		return domain.Off, WhyStarting
	case w.settings.Mode > w.Ceiling:
		return w.Ceiling, WhyCeiling
	}
	return w.settings.Mode, WhyChosen
}

// Failed records a failure of the defence itself. The request that met it goes
// on (B-BR-DEF-10).
func (w *Watch) Failed() {
	w.mu.Lock()
	w.failures++
	broken := w.failures == mostFailures
	w.mu.Unlock()
	if broken {
		w.follow(w.Now())
		w.Log(context.Background(), slog.LevelError, "defense.broken", "the defence turned itself off after repeated failures")
	}
}

// follow puts the engine in the mode in force.
func (w *Watch) follow(now time.Time) (domain.Mode, string, int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	mode, why := w.decide()
	w.Engine.SetFresh(!w.read.IsZero() && now.Sub(w.read) < oldAfter)
	w.Engine.SetMode(now, mode)
	return mode, why, w.settings.Revision
}

// State is the mode in force, why, and when the choice was last read.
func (w *Watch) State() (domain.Mode, string, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	mode, why := w.decide()
	return mode, why, w.read
}

// Stop turns this process off at once and then tries to store off for
// everybody. It reports whether the second part worked: without it the stop
// lasts until a restart or a new choice.
func (w *Watch) Stop(ctx context.Context) (everywhere bool) {
	w.mu.Lock()
	w.stopped, w.stopRev = true, 0
	w.stops++
	mine := w.stops
	w.mu.Unlock()
	w.follow(w.Now())
	w.Log(ctx, slog.LevelWarn, "defense.stopped", "the local command stopped the defence")
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	revision, err := w.Store.StopEverywhere(ctx)
	if err != nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stops == mine {
		w.stopRev = max(w.stopRev, revision)
	}
	return true
}

// Run reads the mode, obeys orders and reports until ctx ends.
func (w *Watch) Run(ctx context.Context) {
	every := w.Every
	if every <= 0 {
		every = CycleEvery
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			w.leave(ctx)
			return
		case <-timer.C:
		}
		w.guarded(ctx)
		timer.Reset(every)
	}
}

// leave says that this process ends, so its incidents close and nobody waits
// for its answer. It is an attempt: the database closes with it.
func (w *Watch) leave(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := w.Store.Leave(ctx, w.Instance); err != nil {
		w.Log(ctx, slog.LevelInfo, "defense.leave", "the process ends without saying so")
	}
}

func (w *Watch) guarded(ctx context.Context) {
	defer func() {
		if recover() != nil { // the value may hold anything: it is not logged
			w.Failed()
		}
	}()
	w.Cycle(ctx)
}

// Cycle does one round. A database that does not answer leaves the engine as
// it is; what changed waits for the next round.
func (w *Watch) Cycle(ctx context.Context) {
	w.cycle.Lock()
	defer w.cycle.Unlock()
	ctx, cancel := context.WithTimeout(ctx, storeTime)
	defer cancel()
	w.mu.Lock()
	stops := w.stops
	w.mu.Unlock()
	settings, err := w.Store.Settings(ctx)
	now := w.Now()
	if err == nil {
		w.mu.Lock()
		switch {
		case !w.stopped || w.stops != stops: // this reading is older than the stop
		case w.stopRev == 0:
			// The first reading after the stop. The choice in it can be older
			// than the stop, so only a newer one starts the defence again.
			w.stopRev = settings.Revision
		case settings.Revision > w.stopRev:
			w.stopped = false
		}
		w.settings, w.read = settings, now
		w.mu.Unlock()
	}
	mode, why, revision := w.follow(now)
	urgent := err == nil && w.obey(ctx, now)
	w.Engine.Tick(now)
	if w.pending == nil {
		w.pending = map[string]domain.Incident{}
	}
	for _, i := range w.Engine.Changes() {
		if _, known := w.pending[i.ID]; known || len(w.pending) < maxPending {
			w.pending[i.ID] = i
		}
	}
	report := Report{Instance: w.Instance, Started: w.Started, Mode: mode, Why: why, Revision: revision}
	urgent = urgent || len(w.pending) > 0 || len(w.answers) > 0 || report.Mode != w.last.Mode || report.Why != w.last.Why || report.Revision != w.last.Revision
	if err != nil || !urgent && now.Sub(w.reported) < reportEvery && now.Sub(w.reported) >= 0 {
		return
	}
	server := w.Server(ctx)
	for len(w.answers) > 0 {
		if a := w.answers[0]; w.Store.AnswerOrder(ctx, a.order, w.Instance, server, a.result) != nil {
			return
		}
		w.answers = w.answers[1:]
	}
	for id, i := range w.pending {
		if w.Store.SaveIncident(ctx, w.Instance, server, i) != nil {
			return
		}
		delete(w.pending, id)
		w.tell(ctx, i)
	}
	full := report
	full.Server, full.Status = server, w.Engine.Snapshot(now)
	if w.Store.Report(ctx, full) == nil {
		w.reported, w.last = now, report
	}
}

// tell logs an incident when it opens, gets worse or closes, and not each time
// that it is stored.
func (w *Watch) tell(ctx context.Context, i domain.Incident) {
	if w.told == nil {
		w.told = map[string]string{}
	}
	if i.Open() && w.told[i.ID] == i.Severity.String() {
		return
	}
	w.told[i.ID] = i.Severity.String()
	if !i.Open() {
		delete(w.told, i.ID)
	}
	w.Log(ctx, slog.LevelWarn, "defense.incident", "incident recorded", slog.String("rule", string(i.Rule)),
		slog.String("severity", i.Severity.String()), slog.Bool("open", i.Open()), slog.Int("clients", i.Clients))
}

// obey carries out the new orders for this process.
func (w *Watch) obey(ctx context.Context, now time.Time) bool {
	orders, err := w.Store.Orders(ctx, w.Instance, w.after)
	if err != nil {
		return false
	}
	for _, o := range orders {
		w.after = max(w.after, o.ID)
		result := domain.NotFound
		switch o.Kind {
		case OrderApprove:
			result = w.Engine.Approve(now, o.Incident, o.Refs)
		case OrderRelease:
			if len(o.Refs) == 1 {
				result = w.Engine.Release(now, o.Refs[0])
			}
		case OrderReleaseAll:
			result = w.Engine.ReleaseAll(now)
		}
		w.answers = append(w.answers, answer{o.ID, result})
		w.Log(ctx, slog.LevelInfo, "defense.order", "order carried out", slog.String("kind", o.Kind), slog.String("result", result))
	}
	w.answers = w.answers[max(0, len(w.answers)-maxAnswers):]
	return len(orders) > 0
}
