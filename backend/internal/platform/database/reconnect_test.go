package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

func TestReconnectionsBoundDialWaveAndLeaveOtherOrganizationsRoom(t *testing.T) {
	gate := newRecovery()
	ctx := t.Context()
	first, second := &pgx.ConnConfig{}, &pgx.ConnConfig{}
	if gate.before(ctx, first) != nil || gate.before(ctx, second) != nil {
		t.Fatal("initial admission")
	}
	cut, stop := context.WithCancel(ctx)
	stop()
	if err := gate.before(cut, &pgx.ConnConfig{}); !errors.Is(err, context.Canceled) {
		t.Fatal("third should not dial", err)
	}
	for _, config := range []*pgx.ConnConfig{first, second} {
		tracer := config.Tracer.(pgx.ConnectTracer)
		tracer.TraceConnectEnd(ctx, pgx.TraceConnectEndData{Err: errors.New("offline")})
	}
	for range 100 {
		if err := gate.before(ctx, &pgx.ConnConfig{}); !errors.Is(err, errRecovering) {
			t.Fatal("dial wave", err)
		}
	}
	a, _ := kernel.ParseOrgID("11111111-1111-4111-8111-111111111111")
	b, _ := kernel.ParseOrgID("22222222-2222-4222-8222-222222222222")
	var releases []func()
	for range 2 {
		release, ok := gate.enter(a)
		if !ok {
			t.Fatal("first tenant blocked")
		}
		releases = append(releases, release)
	}
	if _, ok := gate.enter(a); ok {
		t.Fatal("one scope occupied the recovery pool")
	}
	release, ok := gate.enter(b)
	if !ok {
		t.Fatal("unrelated tenant blocked")
	}
	release()
	for _, f := range releases {
		f()
	}
	if len(gate.active) != 0 {
		t.Fatal("held tenant keys after completion")
	}
	gate.next = time.Now().Add(-time.Second)
	if err := gate.before(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := gate.before(ctx, second); !errors.Is(err, errRecovering) {
		t.Fatal("more than one half-open probe", err)
	}
	first.Tracer.(pgx.ConnectTracer).TraceConnectEnd(ctx, pgx.TraceConnectEndData{})
	if gate.failures != 0 {
		t.Fatal("healthy connection did not clear backoff")
	}
}
