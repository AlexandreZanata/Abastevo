package jobs

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
)

// ReadPressure coalesces API overload into a best-effort hint for the worker.
// Requests never wait for the database. There are no routes or identities.
type ReadPressure struct{ notify chan struct{} }

func NewReadPressure() *ReadPressure { return &ReadPressure{notify: make(chan struct{}, 1)} }

func (p *ReadPressure) Busy() { signalLane(p.notify) }

func (p *ReadPressure) Run(ctx context.Context, db platform.DBTX) {
	q := platform.New(db)
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.notify:
			send, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
			_ = q.NotifyReadPressure(send)
			cancel()
			if !pause(ctx, 10*time.Second) {
				return
			}
		}
	}
}

// APIBusy expires automatically after a short window, including when the API
// that reported the overload has gone away.
func (q *Queue) APIBusy() bool { return time.Now().Unix() < q.busyUntil.Load() }
