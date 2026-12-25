package adapters

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
)

// counter stands for the database: each count takes a second and finds as many
// visits as there were counts.
type counter struct {
	calls, together, most atomic.Int64
	fail                  atomic.Bool
	quick                 bool // ten milliseconds instead
}

func (c *counter) count(ctx context.Context, _ domain.Month) (*domain.MonthBoard, error) {
	n := c.calls.Add(1)
	c.most.Store(max(c.most.Load(), c.together.Add(1)))
	defer c.together.Add(-1)
	took := time.Second
	if c.quick {
		took = 10 * time.Millisecond
	}
	select {
	case <-time.After(took):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if c.fail.Load() {
		return nil, errors.New("synthetic outage")
	}
	return domain.NewMonthBoard([]domain.AreaVisits{{Account: "a", Alias: "aaaa", Visits: n}}), nil
}

func read(t *testing.T, tally *Tally, month domain.Month) int64 {
	t.Helper()
	board, err := tally.Month(t.Context(), month)
	if err != nil {
		t.Fatal(err)
	}
	return board.Top(domain.Area{}, 1)[0].Visits
}

func months(t *testing.T) (current, closed domain.Month) {
	t.Helper()
	now := time.Now()
	current, ok := domain.ParseMonth("", now, time.UTC)
	if !ok {
		t.Fatal("no month")
	}
	closed, _ = domain.ParseMonth(current.Start.AddDate(0, -1, 0).Format("2006-01"), now, time.UTC)
	return current, closed
}

func TestReadersShareOneCount_COIN25(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &counter{}
		tally := NewTally(c.count, time.Now)
		current, closed := months(t)
		var all sync.WaitGroup
		for n := range 200 {
			all.Go(func() { read(t, tally, []domain.Month{current, closed}[n%2]) })
		}
		all.Wait()
		// One count for each month, and never two at once.
		if c.calls.Load() != 2 || c.most.Load() != 1 {
			t.Fatalf("%d counts, %d at once", c.calls.Load(), c.most.Load())
		}
	})
}

func TestCountServesUntilTheNextIsReady_COIN25(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &counter{}
		tally := NewTally(c.count, time.Now)
		current, closed := months(t)
		at := func(month domain.Month, wait time.Duration, want int64) {
			t.Helper()
			time.Sleep(wait)
			started := time.Now()
			if got := read(t, tally, month); got != want {
				t.Errorf("count %d, want %d", got, want)
			}
			if want == 1 && c.calls.Load() > 1 && time.Since(started) > 0 {
				t.Error("a reader waited although a count was there")
			}
		}
		at(current, 0, 1)
		at(current, 50*time.Second, 1)
		at(current, 10*time.Second, 1) // a minute old: starts the second
		at(current, 0, 1)
		at(current, 2*time.Second, 2)
		// Nobody came for long: the old count is not served any more.
		at(current, 3*time.Minute, 3)
		at(closed, 0, 4)
		at(closed, 9*time.Minute, 4)
		at(closed, 12*time.Minute, 5)
		// The first read after a long time forgets the months nobody asks for.
		time.Sleep(time.Hour)
		read(t, tally, current)
		if len(tally.kept) != 1 {
			t.Errorf("%d months kept", len(tally.kept))
		}
	})
}

func TestCheapCountIsRenewedSoon_COIN23(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &counter{quick: true}
		tally := NewTally(c.count, time.Now)
		month, _ := months(t)
		for range 100 {
			read(t, tally, month)
			time.Sleep(time.Millisecond)
		}
		if c.calls.Load() != 1 {
			t.Errorf("%d counts in a tenth of a second", c.calls.Load())
		}
		time.Sleep(1200 * time.Millisecond)
		if got := read(t, tally, month); got != 2 {
			t.Errorf("a count of more than a second ago: %d", got)
		}
	})
}

// A count that began in the last minute of a month misses its last visits, so
// it does not live as long as one of a closed month.
func TestMonthThatEndsIsCountedAgain_COIN23(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &counter{}
		tally := NewTally(c.count, time.Now)
		month, _ := months(t)
		time.Sleep(time.Until(month.End) - 10*time.Second)
		read(t, tally, month)
		time.Sleep(2 * time.Minute)
		if got := read(t, tally, month); got != 2 {
			t.Errorf("count %d", got)
		}
	})
}

func TestFailedCountIsNotKept_COIN25(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &counter{}
		tally := NewTally(c.count, time.Now)
		month, _ := months(t)
		c.fail.Store(true)
		if _, err := tally.Month(t.Context(), month); err == nil {
			t.Fatal("no error")
		}
		c.fail.Store(false)
		if got := read(t, tally, month); got != 2 {
			t.Errorf("count %d", got)
		}
		// With an older count at hand a failure reaches nobody.
		time.Sleep(61 * time.Second)
		c.fail.Store(true)
		for range 3 {
			if got := read(t, tally, month); got != 2 {
				t.Errorf("count %d", got)
			}
			time.Sleep(2 * time.Second)
		}
		// The reader who started a count leaves; the others still get it.
		c.fail.Store(false)
		time.Sleep(time.Hour)
		ctx, leave := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer leave()
		var other sync.WaitGroup
		other.Go(func() {
			time.Sleep(50 * time.Millisecond)
			read(t, tally, month)
		})
		if _, err := tally.Month(ctx, month); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%v", err)
		}
		other.Wait()

		broken := NewTally(func(context.Context, domain.Month) (*domain.MonthBoard, error) { panic("private") }, time.Now)
		for range 2 { // the turn is free again
			if _, err := broken.Month(t.Context(), month); err == nil || err.Error() != "driver profile: month count panicked: string" {
				t.Errorf("%v", err)
			}
		}
	})
}
