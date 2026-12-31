package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/jackc/pgx/v5"
)

// WakeListener shares one dedicated LISTEN session across all serial
// dispatchers. Coalesced hints can only hasten a normal fenced claim.
type WakeListener struct {
	queue *Queue
	lanes map[string]chan struct{}
	log   Logger
}

func laneKey(kind string) string {
	sum := sha256.Sum256([]byte(kind))
	return hex.EncodeToString(sum[:])
}

// NewWakeListener wires dispatchers before any Run call. Only a registered
// kind can wake a lane. Workers with different feature flags need no common
// registry of names.
func NewWakeListener(ds []*Dispatcher) *WakeListener {
	w := &WakeListener{lanes: make(map[string]chan struct{})}
	for _, d := range ds {
		w.queue = d.Queue
		w.log = d.Log
		d.wake = make(chan struct{}, 1)
		if d.Kind == "" {
			for kind := range d.Handlers {
				w.lanes[laneKey(kind)] = d.wake
			}
		}
	}
	for _, d := range ds {
		if d.Kind != "" {
			w.lanes[laneKey(d.Kind)] = d.wake
		}
	}
	return w
}

func signalLane(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (w *WakeListener) listen(ctx context.Context) error {
	cfg := w.queue.pool.Config().ConnConfig
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err = conn.Exec(ctx, "LISTEN anpfuel_jobs"); err != nil {
		return err
	}
	// Close the startup and reconnect gaps after LISTEN commits.
	for _, lane := range w.lanes {
		signalLane(lane)
	}
	for {
		note, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		if note.Payload == "busy" {
			w.queue.busyUntil.Store(time.Now().Add(15 * time.Second).Unix())
			continue
		}
		if lane := w.lanes[note.Payload]; lane != nil {
			signalLane(lane)
		}
	}
}

// Run retries independently of claims. A dropped notice, a delayed job,
// an expired lease or an unavailable listener costs at most one idle poll.
func (w *WakeListener) Run(ctx context.Context) {
	if w.queue == nil || w.queue.pool == nil {
		return
	}
	var backoff OutageBackoff
	for ctx.Err() == nil {
		started := time.Now()
		_ = w.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			backoff.Reset()
		}
		if w.log != nil {
			w.log.Warn(ctx, "jobs.listen-unavailable", "queue wakeups unavailable; polling continues")
		}
		pause(ctx, backoff.Next())
	}
}

func nextIdle(delay time.Duration) time.Duration { return min(delay*2, 8*time.Second) }
