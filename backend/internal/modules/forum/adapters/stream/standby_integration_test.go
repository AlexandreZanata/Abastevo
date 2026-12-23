//go:build integration

package stream

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/standbytest"
	"github.com/jackc/pgx/v5"
)

// A standby refuses LISTEN. The listener says so once, asks again on the same
// connection without a word, and starts by itself when the standby becomes the
// primary. Streams that were open until then reload, because no event of the
// time before reached them.
func TestListenerWaitsQuietlyOnAStandbyAndStartsAfterItsPromotion(t *testing.T) {
	pair := standbytest.Start(t)
	hub := NewHub(10, 10, 10, 8)
	reports, waits := make(chan string, 1000), make(chan time.Duration, 1000)
	connections := make(chan struct{}, 1000)
	l := &Listener{
		Connect: func(ctx context.Context) (*pgx.Conn, error) {
			connections <- struct{}{}
			return pgx.Connect(ctx, pair.Standby)
		},
		Hub: hub,
		Resolve: func(_ context.Context, n Notification) (Event, bool, error) {
			return Event{Type: n.Type, Data: []byte("{}")}, true, nil
		},
		Report:     func(event string, _ error) { reports <- event },
		MinBackoff: 10 * time.Millisecond, MaxBackoff: 150 * time.Millisecond,
		after: func(d time.Duration) <-chan time.Time {
			waits <- d
			return time.After(20 * time.Millisecond)
		},
	}
	stream, err := hub.Subscribe(testPost, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { l.Run(ctx); close(stopped) }()

	for range 5 {
		if d := await(t, "wait", waits); d != standbyCheck {
			t.Fatalf("a standby is asked again after %v, want %v", d, standbyCheck)
		}
	}
	if event := await(t, "report", reports); event != "standby" || len(reports) != 0 || len(connections) != 1 {
		t.Fatalf("first report %q, %d more, %d connections", event, len(reports), len(connections))
	}

	pair.Promote(t)
	if event := await(t, "report", reports); event != "listening" {
		t.Fatalf("after the promotion: %q", event)
	}
	await(t, "resync", stream.Resync())
	stream, err = hub.Subscribe(testPost, "")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(t.Context(), pair.Standby)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(t.Context(), `SELECT pg_notify($1, $2)`, Channel, `{"type":"post_reactions","post":"`+testPost+`"}`); err != nil {
		t.Fatal(err)
	}
	if event := await(t, "event", stream.Events()); event.Type != "post_reactions" {
		t.Fatalf("event %q", event.Type)
	}
	stop()
	await(t, "end of Run", stopped)
	if len(reports) != 0 {
		t.Fatalf("unexpected report %q", <-reports)
	}
}
