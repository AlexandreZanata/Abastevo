package adapters

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// B-BR-FIS-192.
func TestReadSlotsBoundACompanyAndTheProcess(t *testing.T) {
	r := newReadSlots(2, 3, 1)
	for _, company := range []string{"a", "a", "b"} {
		if err := r.enter(t.Context(), company, 0, false); err != nil {
			t.Fatal(company, err)
		}
	}
	for _, company := range []string{"a", "b", "c"} {
		if err := r.enter(t.Context(), company, time.Millisecond, false); !errors.Is(err, app.ErrBusy) {
			t.Fatal("exceeded a limit", company, err)
		}
	}
	r.leave("b")
	if err := r.enter(t.Context(), "a", time.Millisecond, false); !errors.Is(err, app.ErrBusy) {
		t.Fatal("one company took the slot of the others", err)
	}
	if err := r.enter(t.Context(), "c", 0, false); err != nil {
		t.Fatal("a free slot was refused", err)
	}
	for _, company := range []string{"a", "a", "c"} {
		r.leave(company)
	}
	if r.total != 0 || r.waiting != 0 || len(r.held) != 0 {
		t.Fatal("slots leaked", r.total, r.waiting, len(r.held))
	}
}

func TestReadSlotsWaitQueueAndCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newReadSlots(1, 1, 1)
		if err := r.enter(t.Context(), "a", 0, true); err != nil {
			t.Fatal(err)
		}
		cancelled, cancel := context.WithCancel(t.Context())
		answers := make(chan error, 1)
		go func() { answers <- r.enter(cancelled, "a", time.Hour, true) }()
		synctest.Wait()
		start := time.Now()
		if err := r.enter(t.Context(), "a", time.Hour, true); !errors.Is(err, app.ErrBusy) || time.Since(start) != 0 {
			t.Fatal("a second connection waited", err)
		}
		cancel()
		if err := <-answers; !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled reader", err)
		}
		// The place in the queue is free again and the next reader gets the slot.
		go func() { answers <- r.enter(t.Context(), "a", time.Hour, true) }()
		synctest.Wait()
		time.Sleep(time.Minute)
		r.leave("a")
		if err := <-answers; err != nil || r.waiting != 0 {
			t.Fatal("waiting reader", err, r.waiting)
		}
		start = time.Now()
		if err := r.enter(t.Context(), "a", 3*time.Second, false); !errors.Is(err, app.ErrBusy) || time.Since(start) != 3*time.Second {
			t.Fatal("wait is not bounded", err, time.Since(start))
		}
		r.leave("a")
	})
}

func TestReadSlotsNeverExceedLimitsUnderRace(t *testing.T) {
	r := newReadSlots(2, 3, 4)
	var total, refused atomic.Int64
	var company [2]atomic.Int64
	var group sync.WaitGroup
	for i := range 64 {
		group.Go(func() {
			key := i % 2
			for range 20 {
				if err := r.enter(t.Context(), string(rune('a'+key)), 5*time.Millisecond, i%4 == 0); err != nil {
					refused.Add(1)
					continue
				}
				if company[key].Add(1) > 2 || total.Add(1) > 3 {
					t.Error("limit exceeded")
				}
				time.Sleep(100 * time.Microsecond)
				total.Add(-1)
				company[key].Add(-1)
				r.leave(string(rune('a' + key)))
			}
		})
	}
	group.Wait()
	if r.total != 0 || r.waiting != 0 || len(r.held) != 0 {
		t.Fatal("slots leaked after", refused.Load(), "refusals")
	}
}
