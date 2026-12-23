package adapters

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

const (
	// A count of the current month serves tallyRest times as long as it took,
	// at most tallyAge: while the month is cheap to count, a driver sees the
	// own visit in the ranking almost at once. After that the next reader starts
	// a new count and everybody still gets the old one, but never one of twice
	// that age. A month that has ended only changes by moderation.
	tallyRest      = 60
	tallyAge       = time.Minute
	closedTallyAge = 10 * time.Minute
	// tallyTimeout ends a count that no reader can use any more: the transport
	// drops a response after 15 seconds.
	tallyTimeout = 15 * time.Second
)

// CountMonth reads every visit of a month. The cost grows with the prices of
// the whole country: put a Tally in front of it.
func CountMonth(pool *pgxpool.Pool) func(context.Context, domain.Month) (*domain.MonthBoard, error) {
	return func(ctx context.Context, month domain.Month) (*domain.MonthBoard, error) {
		rows, err := db.New(database.PerValue{Querier: pool}).MonthVisits(ctx, db.MonthVisitsParams{MonthStart: stamp(month.Start), MonthEnd: stamp(month.End)})
		if err != nil {
			return nil, err
		}
		visits := make([]domain.AreaVisits, len(rows))
		for i, row := range rows {
			state, city, _ := strings.Cut(row.Area, " ")
			visits[i] = domain.AreaVisits{Account: row.AccountID, Alias: row.Alias, State: state, City: city, Visits: row.Visits}
		}
		return domain.NewMonthBoard(visits), nil
	}
}

// Tally shares one count of a month among all its readers, so a busy ranking or
// an account in a loop costs at most one connection, and that one for a
// sixtieth of the time for each month, whatever the number of requests
// (B-BR-COIN-23, -25).
type Tally struct {
	count func(context.Context, domain.Month) (*domain.MonthBoard, error)
	now   func() time.Time
	turn  chan struct{} // one count at a time, of any month
	mu    sync.Mutex
	kept  map[string]*monthTally
}

type monthTally struct {
	board   *domain.MonthBoard // nil until the first count ends
	at      time.Time          // when that count began
	life    time.Duration      // how long it serves
	running *tallyRun
}

// tallyRun is one count and the readers who wait for it.
type tallyRun struct {
	done  chan struct{}
	board *domain.MonthBoard
	err   error
}

func NewTally(count func(context.Context, domain.Month) (*domain.MonthBoard, error), now func() time.Time) *Tally {
	return &Tally{count: count, now: now, turn: make(chan struct{}, 1), kept: map[string]*monthTally{}}
}

// tallyLife is how long a count of the month serves.
func tallyLife(month domain.Month, began time.Time, took time.Duration) time.Duration {
	if began.Before(month.End) {
		return min(tallyRest*took, tallyAge)
	}
	return closedTallyAge
}

// Month answers from the last count while it is young, and starts or joins a
// new one otherwise. The count belongs to no reader: whoever leaves does not
// end it for the others.
func (t *Tally) Month(ctx context.Context, month domain.Month) (*domain.MonthBoard, error) {
	t.mu.Lock()
	now := t.now()
	entry := t.kept[month.Label]
	if entry == nil {
		entry = &monthTally{}
		t.kept[month.Label] = entry
	}
	age := now.Sub(entry.at)
	if entry.board != nil && age < entry.life {
		defer t.mu.Unlock()
		return entry.board, nil
	}
	run := entry.running
	if run == nil {
		// Nobody has read these months for a while.
		maps.DeleteFunc(t.kept, func(_ string, other *monthTally) bool {
			return other != entry && other.running == nil && now.Sub(other.at) >= 2*closedTallyAge
		})
		run = &tallyRun{done: make(chan struct{})}
		entry.running = run
		go t.run(context.WithoutCancel(ctx), month, entry, run)
	}
	old, life := entry.board, entry.life
	t.mu.Unlock()
	if old != nil && age < 2*life {
		return old, nil
	}
	select {
	case <-run.done:
		return run.board, run.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (t *Tally) run(ctx context.Context, month domain.Month, entry *monthTally, run *tallyRun) {
	t.turn <- struct{}{}
	defer func() { <-t.turn }()
	ctx, cancel := context.WithTimeout(ctx, tallyTimeout)
	defer cancel()
	began := t.now()
	run.board, run.err = func() (board *domain.MonthBoard, err error) {
		// Outside a request no router recovers a panic for us.
		defer func() {
			if cause := recover(); cause != nil {
				err = fmt.Errorf("driver profile: month count panicked: %T", cause)
			}
		}()
		return t.count(ctx, month)
	}()
	t.mu.Lock()
	defer t.mu.Unlock()
	entry.running = nil
	if run.err == nil {
		entry.board, entry.at, entry.life = run.board, began, tallyLife(month, began, t.now().Sub(began))
	}
	close(run.done)
}
