package stream

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Channel is the PostgreSQL notification channel written by migration 000164.
const Channel = "forum_events"

// standbyCheck is how often a standby is asked whether it is the primary now.
// It costs one refused statement on a connection that stays open.
const standbyCheck = 10 * time.Second

// Notification is the payload of one committed public change.
type Notification struct {
	Type     string  `json:"type"`
	Post     string  `json:"post"`
	Comment  string  `json:"comment,omitempty"`
	Parent   *string `json:"parent,omitempty"`
	Likes    int64   `json:"likes"`
	Dislikes int64   `json:"dislikes"`
}

// Resolver turns a notification into the event clients receive, reading the
// public projection when needed. ok=false drops it (for example, a comment
// hidden again before it could be read).
type Resolver func(ctx context.Context, n Notification) (ev Event, ok bool, err error)

// Listener holds one LISTEN connection and feeds the hub.
type Listener struct {
	// Connect returns a dedicated connection, outside any pool.
	Connect func(ctx context.Context) (*pgx.Conn, error)
	Hub     *Hub
	Resolve Resolver
	// Report receives operational failures ("disconnected", "event_dropped")
	// and, once each, that the database is a standby ("standby") and that a
	// former standby delivers events ("listening").
	Report func(event string, err error)
	// MinBackoff and MaxBackoff bound reconnect waits. A session that listened
	// for longer than MaxBackoff ends the streak of failures.
	MinBackoff, MaxBackoff time.Duration

	after func(time.Duration) <-chan time.Time // time.After, replaced in tests

	standby bool // the last LISTEN was refused by a standby
}

// Run listens until ctx ends, reconnecting with backoff. After any
// reconnection every open stream is told to resync, because notifications
// sent while disconnected are gone.
func (l *Listener) Run(ctx context.Context) {
	backoff := l.MinBackoff
	reconnecting := false
	for ctx.Err() == nil {
		listened, err := l.session(ctx, reconnecting)
		if ctx.Err() != nil {
			return
		}
		reconnecting = true
		l.Hub.ResyncAll()
		l.report("disconnected", err)
		if listened > l.MaxBackoff {
			backoff = l.MinBackoff
		}
		if !l.pause(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, l.MaxBackoff)
	}
}

// pause reports whether the context is still live after the wait.
func (l *Listener) pause(ctx context.Context, wait time.Duration) bool {
	after := l.after
	if after == nil {
		after = time.After
	}
	select {
	case <-ctx.Done():
		return false
	case <-after(wait):
		return true
	}
}

// listen subscribes the connection. A standby refuses that until it is
// promoted, which keeps its connections: it is asked again, quietly.
func (l *Listener) listen(ctx context.Context, conn *pgx.Conn) error {
	for {
		_, err := conn.Exec(ctx, "LISTEN "+Channel)
		var answer *pgconn.PgError
		const readOnly = "25006" // read_only_sql_transaction
		if !errors.As(err, &answer) || answer.Code != readOnly {
			return err
		}
		if !l.standby {
			l.standby = true
			l.report("standby", err)
		}
		if !l.pause(ctx, standbyCheck) {
			return ctx.Err()
		}
	}
}

// session reports how long it listened: zero when it never started.
func (l *Listener) session(ctx context.Context, reconnecting bool) (time.Duration, error) {
	conn, err := l.Connect(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close(context.Background())
	if err := l.listen(ctx, conn); err != nil {
		return 0, err
	}
	started := time.Now()
	promoted := l.standby
	if promoted {
		l.standby = false
		l.report("listening", nil)
	}
	if reconnecting || promoted {
		// Streams opened while we were away may have missed events.
		l.Hub.ResyncAll()
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return time.Since(started), err
		}
		l.dispatch(ctx, n.Payload)
	}
}

func (l *Listener) dispatch(ctx context.Context, payload string) {
	var n Notification
	if err := json.Unmarshal([]byte(payload), &n); err != nil || n.Post == "" {
		return
	}
	if !l.Hub.HasSubscribers(n.Post) {
		return
	}
	ev, ok, err := l.Resolve(ctx, n)
	if err != nil {
		// The reader cannot trust its view anymore; let it reload.
		l.report("event_dropped", err)
		l.Hub.Publish(n.Post, Event{Type: "resync", Data: []byte("{}")})
		return
	}
	if ok {
		l.Hub.Publish(n.Post, ev)
	}
}

func (l *Listener) report(event string, err error) {
	if l.Report != nil {
		l.Report(event, err)
	}
}
