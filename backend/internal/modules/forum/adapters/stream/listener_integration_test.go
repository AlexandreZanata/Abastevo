//go:build integration

package stream

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/jackc/pgx/v5"
)

const (
	testPost    = "10000000-0000-4000-8000-000000000001"
	testAccount = "20000000-0000-4000-8000-000000000001"
)

// forumDatabase holds one public post and one reader.
func forumDatabase(t *testing.T) (*pgx.Conn, string) {
	t.Helper()
	ctx := t.Context()
	raw := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("disposable loopback PostGIS URL required")
	}
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("forum_stream_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer admin.Close(c)
		_, _ = admin.Exec(c, "DROP DATABASE "+name+" WITH (FORCE)")
	})
	u.Path = "/" + name
	if _, err := migratetest.Apply(ctx, u.String(), migrations.Files); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(ctx, `INSERT INTO accounts (id, alias, status) VALUES ('`+testAccount+`', 'leitor', 'active')`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO forum_posts (id, kind, category, title, excerpt, body_text, source_id,
			publication_state, visibility, first_publication_seq, first_published_at, comments_enabled, revision)
		SELECT '`+testPost+`', 'EDITORIAL', 'FUELS', 'Etanol ou gasolina', 'Resumo', 'Texto', id,
			'PUBLISHED', 'VISIBLE', 1, now(), true, 1
		FROM forum_sources WHERE kind = 'ABASTEVO' LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	return conn, u.String()
}

func await[T any](t *testing.T, what string, from <-chan T) T {
	t.Helper()
	select {
	case v := <-from:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("no %s in 10 s", what)
		panic("unreachable")
	}
}

// Run is the whole life of a live conversation: an event raised by the
// migration's trigger arrives; a lost connection tells open streams to reload;
// after it reconnects, new events arrive again. A long healthy session ends
// the streak of failures, so one interruption a day does not add up to the
// longest wait.
func TestListenerDeliversReconnectsAndForgetsOldFailures(t *testing.T) {
	db, dsn := forumDatabase(t)
	const shortest, longest = 10 * time.Millisecond, 150 * time.Millisecond
	hub := NewHub(10, 10, 10, 8)
	waits, sessions := make(chan time.Duration, 32), make(chan uint32, 32)
	refusals := 6
	l := &Listener{
		Connect: func(ctx context.Context) (*pgx.Conn, error) {
			if refusals > 0 {
				refusals--
				return nil, errors.New("connection refused")
			}
			conn, err := pgx.Connect(ctx, dsn)
			if err == nil {
				sessions <- conn.PgConn().PID()
			}
			return conn, err
		},
		Hub: hub,
		Resolve: func(_ context.Context, n Notification) (Event, bool, error) {
			return Event{Type: n.Type, Data: fmt.Appendf(nil, "%d/%d", n.Likes, n.Dislikes)}, true, nil
		},
		MinBackoff: shortest, MaxBackoff: longest,
		after: func(d time.Duration) <-chan time.Time {
			waits <- d
			return time.After(d)
		},
	}
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() { l.Run(ctx); close(stopped) }()

	expectWaits := func(want ...time.Duration) {
		t.Helper()
		for i, d := range want {
			if got := await(t, "wait", waits); got != d {
				t.Fatalf("wait %d = %v, want %v", i, got, d)
			}
		}
	}
	// react raises the event until the listener has it: LISTEN starts a moment
	// after the session does.
	react := func(s *Subscriber, value int) Event {
		t.Helper()
		for range 100 {
			if _, err := db.Exec(t.Context(), `DELETE FROM forum_post_reactions`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(t.Context(), `INSERT INTO forum_post_reactions (post_id, account_id, value) VALUES ($1, $2, $3)`, testPost, testAccount, value); err != nil {
				t.Fatal(err)
			}
			timeout := time.After(100 * time.Millisecond)
			for {
				select {
				case ev := <-s.Events():
					if string(ev.Data) != "0/0" { // The delete announces its own count.
						return ev
					}
					continue
				case <-timeout:
				}
				break
			}
		}
		t.Fatal("no event through the trigger")
		return Event{}
	}
	subscribe := func() *Subscriber {
		t.Helper()
		s, err := hub.Subscribe(testPost, "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	kill := func(pid uint32) {
		t.Helper()
		if _, err := db.Exec(t.Context(), `SELECT pg_terminate_backend($1)`, int64(pid)); err != nil {
			t.Fatal(err)
		}
	}

	expectWaits(10*time.Millisecond, 20*time.Millisecond, 40*time.Millisecond, 80*time.Millisecond, longest, longest)
	first := await(t, "session", sessions)
	s := subscribe()
	if ev := react(s, 1); ev.Type != "post_reactions" || string(ev.Data) != "1/0" {
		t.Fatalf("event = %s %s", ev.Type, ev.Data)
	}

	time.Sleep(2 * longest)
	kill(first)
	await(t, "resync", s.Resync())
	expectWaits(shortest)
	hub.Unsubscribe(s)

	second := await(t, "second session", sessions)
	s = subscribe()
	if ev := react(s, -1); string(ev.Data) != "0/1" {
		t.Fatalf("event after reconnecting = %s %s", ev.Type, ev.Data)
	}
	if second == first {
		t.Fatal("the same backend answered after it was terminated")
	}

	stop()
	await(t, "end of Run", stopped)
}
