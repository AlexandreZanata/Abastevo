//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	communityjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/jobs"
	communityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/read"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	trustadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/adapters"
	jobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// consensusAt wires the recompute ports of the worker to a test clock.
func consensusAt(s *Store, pool *pgxpool.Pool, clock func() time.Time) communityapp.RecomputePorts {
	trust := trustadapters.NewStore(pool)
	return communityapp.RecomputePorts{Clock: clock, Store: s, Anchors: s.EligibleAnchors, Confirmations: s.ConfirmationsForAnchors,
		Tiers: func(ctx context.Context, refs []string) (map[string]string, error) {
			out := map[string]string{}
			for _, ref := range refs {
				tier, err := trust.Tier(ctx, ref)
				if err != nil {
					return nil, err
				}
				out[ref] = tier
			}
			return out, nil
		},
		Photo: func(context.Context, domain.Observation) (communityapp.PhotoInfo, error) {
			return communityapp.PhotoInfo{}, nil
		},
		Moderation: func(context.Context, domain.PriceKey) (bool, error) { return false, nil },
	}
}

// validatedPrice stores one admitted price of an author at a given time.
func validatedPrice(t *testing.T, s *Store, station, author, submission string, amount int64, at time.Time) domain.Observation {
	t.Helper()
	obs, _, err := domain.NewObservation(domain.Params{ID: fmt.Sprintf("d1000000-0000-4000-8000-%012d", fixtureSeq.Add(1)), ContributorRef: author,
		ClientSubmissionID: submission, StationID: station, Product: "GASOLINE_REGULAR", Unit: "L", AmountMilli: amount,
		RawText: fmt.Sprint(amount), ConditionKind: "STANDARD", ReceivedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Submit(t.Context(), obs, func(context.Context, pgx.Tx, string, []byte, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	claim, err := domain.ClaimValidation(obs, domain.StateReceived, "synthetic-job", domain.ActorWorker, at, 1)
	if err != nil {
		t.Fatal(err)
	}
	admit, err := domain.Admit(obs, domain.StateValidating, domain.ActorWorker, at, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []domain.Decision{claim, admit} {
		if err := s.RecordDecision(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	return obs
}

// sweepBoundaries runs one boundary job and every recomputation it queued, as
// the worker does, and returns how many prices were recomputed.
func sweepBoundaries(t *testing.T, s *Store, pool *pgxpool.Pool, clock func() time.Time) (recomputed int) {
	t.Helper()
	ctx, queue, ports := t.Context(), jobs.NewQueue(pool), consensusAt(s, pool, clock)
	run := func(handler jobs.Handler) (done int) {
		t.Helper()
		for {
			job, err := queue.Claim(ctx, handler.Kind(), "synthetic-worker", time.Minute)
			if errors.Is(err, jobs.ErrNoJob) {
				return done
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := handler.Handle(ctx, job); err != nil {
				t.Fatal(err)
			}
			if err := queue.Complete(ctx, job.ID, job.LeaseToken); err != nil {
				t.Fatal(err)
			}
			done++
		}
	}
	boundary := communityjobs.Boundary{Clock: clock, Batch: 100, Due: s.DueProjections,
		Enqueue: func(ctx context.Context, kind string, payload []byte, dedupe string) error {
			_, err := jobs.Enqueue(ctx, pool, kind, payload, dedupe, 5, time.Time{})
			return err
		}}
	consensus := communityjobs.Consensus{ByKey: func(ctx context.Context, key domain.PriceKey) (domain.Result, error) {
		return communityapp.RecomputeKey(ctx, ports, key)
	}}
	envelope, err := json.Marshal(map[string]any{"version": 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Enqueue(ctx, pool, boundary.Kind(), envelope, fmt.Sprint("sweep-", fixtureSeq.Add(1)), 3, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if n := run(boundary); n != 1 {
		t.Fatalf("sweeps = %d", n)
	}
	return run(consensus)
}

// GIVEN an amount held by three people and a newer one held by a single person,
// WHEN every vote of the first expires and nobody contributes again,
// THEN the sweep publishes the newer amount.
func TestBoundarySweepReplacesAnAmountWhoseVotesExpired(t *testing.T) {
	s, pool, station := freshStore(t)
	start := time.Now().UTC().Truncate(time.Millisecond).Add(-49 * time.Hour)
	for _, author := range []string{"first", "second", "third"} {
		validatedPrice(t, s, station, author, author, 5000, start)
	}
	newer := validatedPrice(t, s, station, "fourth", "fourth", 6000, start.Add(10*time.Hour))
	now := start.Add(11 * time.Hour)
	clock := func() time.Time { return now }
	if _, err := communityapp.Recompute(t.Context(), consensusAt(s, pool, clock), newer.ID); err != nil {
		t.Fatal(err)
	}
	published := func() (amount int64) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `SELECT amount_milli_brl FROM community_current_prices WHERE station_id=$1`, station).Scan(&amount); err != nil {
			t.Fatal(err)
		}
		return amount
	}
	if got := published(); got != 5000 {
		t.Fatalf("starting amount = %d", got)
	}

	now = start.Add(49 * time.Hour)
	// A second sweep in the same instant finds nothing left to recompute.
	for sweep, want := range []int{1, 0} {
		if n := sweepBoundaries(t, s, pool, clock); n != want {
			t.Fatalf("sweep %d recomputed %d prices, want %d", sweep, n, want)
		}
	}
	if got := published(); got != 6000 {
		t.Fatalf("amount after every vote of the first expired = %d, want 6000", got)
	}
}

// GIVEN a price whose last anchor is older than 48 hours, WHEN the sweep runs,
// THEN the price stays stored and is still answered as expired, with the time
// of its last observation.
func TestBoundarySweepKeepsAnExpiredPriceAnsweredAsExpired(t *testing.T) {
	s, pool, station := freshStore(t)
	received := time.Now().UTC().Truncate(time.Millisecond).Add(-49 * time.Hour)
	price := validatedPrice(t, s, station, "first", "first", 5000, received)
	now := received.Add(time.Hour)
	clock := func() time.Time { return now }
	if _, err := communityapp.Recompute(t.Context(), consensusAt(s, pool, clock), price.ID); err != nil {
		t.Fatal(err)
	}
	now = received.Add(49 * time.Hour)
	if n := sweepBoundaries(t, s, pool, clock); n != 0 {
		t.Errorf("the sweep recomputed %d expired prices", n)
	}
	rows, err := communityread.NewReader(pool).StationPrices(t.Context(), station, "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("prices = %+v, %v", rows, err)
	}
	view := rows[0].View
	if view.Availability != "UNKNOWN" || view.HasAmount || view.Freshness != "STALE" ||
		!view.ExpiresAt.Equal(received.Add(48*time.Hour)) || !view.AnchorReceivedAt.Equal(received) {
		t.Fatalf("expired price is answered as %+v", view)
	}
}
