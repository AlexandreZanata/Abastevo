//go:build integration

package adapters

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	community "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/community"
	communityjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	trustadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/adapters"
	jobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// erasureHarness seeds validated prices and their votes, and recomputes
// with the stored trust verdicts like the worker does.
type erasureHarness struct {
	t       *testing.T
	store   *Store
	pool    *pgxpool.Pool
	station string
	now     time.Time
	ids     int
}

func newErasureHarness(t *testing.T) *erasureHarness {
	t.Helper()
	s, pool, station := freshStore(t)
	return &erasureHarness{t: t, store: s, pool: pool, station: station, now: time.Now().UTC().Truncate(time.Millisecond)}
}

func (h *erasureHarness) nextID() string {
	h.ids++
	return fmt.Sprintf("d1000000-0000-4000-8000-%012d", h.ids)
}

func ignoreJob(context.Context, pgx.Tx, string, []byte, string) error { return nil }

func (h *erasureHarness) price(author, product string, amount int64) domain.Observation {
	h.t.Helper()
	ctx := context.Background()
	id := h.nextID()
	obs, _, err := domain.NewObservation(domain.Params{ID: id, ContributorRef: author, ClientSubmissionID: "price-" + id,
		StationID: h.station, Product: product, Unit: "L", AmountMilli: amount, RawText: "synthetic",
		ConditionKind: "STANDARD", ReceivedAt: h.now.Add(-time.Minute)})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, _, err := h.store.Submit(ctx, obs, ignoreJob); err != nil {
		h.t.Fatal(err)
	}
	claim, err := domain.ClaimValidation(obs, domain.StateReceived, "synthetic-job", domain.ActorWorker, h.now, 1)
	if err != nil {
		h.t.Fatal(err)
	}
	admit, err := domain.Admit(obs, domain.StateValidating, domain.ActorWorker, h.now, 2)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, d := range []domain.Decision{claim, admit} {
		if err := h.store.RecordDecision(ctx, d); err != nil {
			h.t.Fatal(err)
		}
	}
	return obs
}

func (h *erasureHarness) confirm(voter string, target domain.Observation) {
	h.t.Helper()
	id := h.nextID()
	c, _, err := domain.NewConfirmation(domain.ConfirmationParams{ID: id, ObservationID: target.ID, ContributorRef: voter,
		AuthorRef: target.ContributorRef, ClientSubmissionID: "confirm-" + id, ReceivedAt: h.now})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, _, err := h.store.Confirm(context.Background(), c, ignoreJob); err != nil {
		h.t.Fatal(err)
	}
}

func (h *erasureHarness) helpful(contributor string, target domain.Observation) {
	h.t.Helper()
	if _, err := application.Cast(context.Background(), helpfulPorts(NewHelpfulnessStore(h.pool)), helpfulCaller(contributor),
		application.CastDTO{ObservationID: target.ID, DecisionSequence: 2, Choice: domain.ChoiceHelpful, ClientSubmissionID: h.nextID()}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *erasureHarness) helpfulTally(target domain.Observation) int64 {
	h.t.Helper()
	tally, _, err := NewHelpfulnessStore(h.pool).Tally(context.Background(), target.ID, 2)
	if err != nil {
		h.t.Fatal(err)
	}
	return tally.Helpful
}

func (h *erasureHarness) recomputePorts() application.RecomputePorts {
	trustStore := trustadapters.NewStore(h.pool)
	return application.RecomputePorts{
		Clock: func() time.Time { return h.now }, Store: h.store,
		Anchors: h.store.EligibleAnchors, Confirmations: h.store.ConfirmationsForAnchors,
		Tiers: func(ctx context.Context, refs []string) (map[string]string, error) {
			out := map[string]string{}
			for _, ref := range refs {
				tier, err := trustStore.Tier(ctx, ref)
				if err != nil {
					return nil, err
				}
				out[ref] = tier
			}
			return out, nil
		},
		Photo: func(_ context.Context, obs domain.Observation) (application.PhotoInfo, error) {
			return application.PhotoInfo{Found: true, Validated: true, MediaKey: obs.ID}, nil
		},
		Moderation: func(context.Context, domain.PriceKey) (bool, error) { return false, nil },
	}
}

func (h *erasureHarness) recompute(target domain.Observation) domain.Result {
	h.t.Helper()
	result, err := application.Recompute(context.Background(), h.recomputePorts(), target.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	return result
}

func (h *erasureHarness) erase(ref, anon string) (prices, votes int64, keys int) {
	h.t.Helper()
	prices, votes, keys, err := h.store.EraseContributor(context.Background(), ref, anon,
		func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
			_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
			return err
		})
	if err != nil {
		h.t.Fatal(err)
	}
	return prices, votes, keys
}

// drainConsensus runs every queued recompute through its real handler and
// returns the recomputed products.
func (h *erasureHarness) drainConsensus() map[string]int {
	h.t.Helper()
	ctx := context.Background()
	recomputed := map[string]int{}
	handler := communityjobs.Consensus{
		ByObservation: func(ctx context.Context, id string) (domain.Result, error) {
			obs, err := h.store.Observation(ctx, id)
			if err != nil {
				return domain.Result{}, err
			}
			recomputed[obs.Product]++
			return application.Recompute(ctx, h.recomputePorts(), id)
		},
		ByKey: func(ctx context.Context, key domain.PriceKey) (domain.Result, error) {
			recomputed[key.Product]++
			return application.RecomputeKey(ctx, h.recomputePorts(), key)
		},
	}
	queue := jobs.NewQueue(h.pool)
	for {
		job, err := queue.Claim(ctx, handler.Kind(), "synthetic-worker", time.Minute)
		if err == jobs.ErrNoJob {
			return recomputed
		}
		if err != nil {
			h.t.Fatal(err)
		}
		if err := handler.Handle(ctx, job); err != nil {
			h.t.Fatal(err)
		}
		if err := queue.Complete(ctx, job.ID, job.LeaseToken); err != nil {
			h.t.Fatal(err)
		}
	}
}

// digest fingerprints every row an erasure may write.
func (h *erasureHarness) digest() string {
	h.t.Helper()
	var all string
	for _, table := range []string{"community_observations", "community_confirmations", "community_disputes",
		"community_helpfulness_votes", "community_helpfulness_tallies", "job_queue"} {
		var sum string
		if err := h.pool.QueryRow(context.Background(), "SELECT count(*)||':'||COALESCE(md5(string_agg(r::text,'|' ORDER BY r::text)),'') FROM "+
			pgx.Identifier{table}.Sanitize()+" r").Scan(&sum); err != nil {
			h.t.Fatal(err)
		}
		all += table + "=" + sum + "\n"
	}
	return all
}

func (h *erasureHarness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestEraseContributorRemovesHelpfulnessAndRecomputesEveryAffectedKey(t *testing.T) {
	h := newErasureHarness(t)
	authored := h.price("tok-erased", "GASOLINE_REGULAR", 5000)
	confirmed := h.price("tok-author", "ETHANOL", 4000)
	withdrawn := h.price("tok-author", "DIESEL_S10", 6000)
	h.confirm("tok-erased", confirmed)
	for _, voter := range []string{"erased", "other"} {
		h.helpful(voter, confirmed)
		h.helpful(voter, withdrawn)
	}
	h.helpful("other", authored)
	if removed, err := NewHelpfulnessStore(h.pool).RemoveVote(context.Background(), "tok-erased", withdrawn.ID, 2); err != nil || !removed {
		t.Fatalf("withdraw = %v, %v", removed, err)
	}
	if before := h.recompute(confirmed); before.Supporters != 2 {
		t.Fatalf("supporters before = %d, want 2", before.Supporters)
	}

	prices, votes, keys := h.erase("tok-erased", "erased-synthetic")

	// One price; one confirmation and two helpfulness rows, the withdrawn
	// one included: a tombstone must not keep naming the person either.
	if prices != 1 || votes != 3 || keys != 2 {
		t.Errorf("report = %d prices, %d votes, %d keys; want 1, 3, 2", prices, votes, keys)
	}
	for _, table := range []string{"community_observations", "community_confirmations", "community_helpfulness_votes"} {
		if n := h.count("SELECT count(*) FROM " + table + " WHERE contributor_ref='tok-erased'"); n != 0 {
			t.Errorf("%s keeps %d rows of the erased contributor", table, n)
		}
	}
	if n := h.count("SELECT count(*) FROM community_helpfulness_votes"); n != 5 {
		t.Errorf("helpfulness rows = %d, want all 5 kept for audit", n)
	}
	for name, target := range map[string]domain.Observation{"confirmed": confirmed, "withdrawn": withdrawn, "authored": authored} {
		if got := h.helpfulTally(target); got != 1 {
			t.Errorf("%s tally = %d, want only the other person's vote", name, got)
		}
	}
	if got := h.drainConsensus(); len(got) != 2 || got["GASOLINE_REGULAR"] != 1 || got["ETHANOL"] != 1 {
		t.Errorf("recomputed = %v, want the authored and the confirmed key once each", got)
	}
	if n := h.count("SELECT independent_supporters FROM community_current_prices WHERE fuel_product='ETHANOL'"); n != 1 {
		t.Errorf("published supporters = %d, want only the author", n)
	}

	before := h.digest()
	if prices, votes, keys := h.erase("tok-erased", "erased-again"); prices != 0 || votes != 0 || keys != 0 {
		t.Errorf("second erasure = %d, %d, %d, want nothing", prices, votes, keys)
	}
	if after := h.digest(); after != before {
		t.Errorf("second erasure changed rows:\n%s\n%s", before, after)
	}
}

func TestEraseContributorRecomputesKeysBeyondOnePage(t *testing.T) {
	h := newErasureHarness(t)
	const authored, confirmed = affectedKeysPage + 1, affectedKeysPage
	if _, err := h.pool.Exec(context.Background(), `WITH stations AS (
			INSERT INTO directory_stations (id, display_name)
			SELECT ('e1000000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid, 'Synthetic ' || n FROM generate_series(1, $1::int) n
			RETURNING id
		), prices AS (
			INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit,
				amount_milli_brl, condition_kind, qualifier_key, received_at, policy_version)
			SELECT id, CASE WHEN right(id::text, 12)::int <= $2::int THEN 'tok-erased' ELSE 'tok-author' END, id::text, id,
				'ETHANOL', 'L', 4000, 'STANDARD', 'STANDARD', now(), 'community-v1' FROM stations
			RETURNING id, contributor_ref
		)
		INSERT INTO community_confirmations (id, observation_id, contributor_ref, client_submission_id, policy_version)
		SELECT id, id, 'tok-erased', id::text, 'community-v1' FROM prices WHERE contributor_ref = 'tok-author'`,
		authored+confirmed, authored); err != nil {
		t.Fatal(err)
	}
	prices, votes, keys := h.erase("tok-erased", "erased-synthetic")
	if prices != authored || votes != confirmed || keys != authored+confirmed {
		t.Errorf("report = %d prices, %d votes, %d keys", prices, votes, keys)
	}
	if n := h.count("SELECT count(DISTINCT payload->'price_key'->>'station_id') FROM job_queue WHERE kind='community-consensus'"); n != authored+confirmed {
		t.Errorf("queued keys = %d, want %d", n, authored+confirmed)
	}
}

// One person counts once however many prices of a key they confirmed, and
// not at all after the erasure.
func TestErasedConfirmationsNeverSupportAPrice(t *testing.T) {
	for _, tier := range []string{"NEW", "ESTABLISHED", "BLOCKED"} {
		t.Run(tier, func(t *testing.T) {
			h := newErasureHarness(t)
			if tier != "NEW" {
				if _, err := h.pool.Exec(context.Background(), "INSERT INTO trust_current(contributor_ref,tier) VALUES('tok-erased',$1)", tier); err != nil {
					t.Fatal(err)
				}
			}
			first := h.price("tok-author-1", "ETHANOL", 4000)
			for i := 2; i <= 3; i++ {
				h.confirm("tok-erased", h.price(fmt.Sprintf("tok-author-%d", i), "ETHANOL", 4000))
			}
			h.confirm("tok-erased", first)
			h.confirm("tok-other", first)
			want := 5
			if tier == "BLOCKED" {
				want = 4
			}
			if got := h.recompute(first); got.Supporters != want {
				t.Fatalf("supporters before = %d, want %d", got.Supporters, want)
			}
			h.erase("tok-erased", "erased-synthetic")
			if _, err := trustadapters.NewStore(h.pool).EraseContributor(context.Background(), "tok-erased", "erased-synthetic"); err != nil {
				t.Fatal(err)
			}
			if got := h.recompute(first); got.Supporters != 4 || got.Confirmations != 1 {
				t.Fatalf("after erasure = %d supporters, %d confirmations; want 4 and 1", got.Supporters, got.Confirmations)
			}
		})
	}
}

// A vote that another person is storing while the tally is rebuilt stays
// counted.
func TestEraseContributorKeepsVoteInFlight(t *testing.T) {
	h := newErasureHarness(t)
	ctx := context.Background()
	target := h.price("tok-author", "ETHANOL", 4000)
	h.helpful("erased", target)

	casting, err := h.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = casting.Rollback(ctx) }()
	q := community.New(casting)
	id, _ := mustUUID(h.nextID())
	observation, _ := mustUUID(target.ID)
	if err := q.InsertHelpfulnessVote(ctx, community.InsertHelpfulnessVoteParams{ID: id, ContributorRef: "tok-other", ObservationID: observation,
		DecisionSequence: 2, Choice: string(domain.ChoiceHelpful), ClientSubmissionID: "in-flight", CreatedAt: pgTime(h.now)}); err != nil {
		t.Fatal(err)
	}
	if n, err := q.BumpHelpfulnessTally(ctx, community.BumpHelpfulnessTallyParams{ObservationID: observation, DecisionSequence: 2,
		HelpfulDelta: 1, UpdatedAt: pgTime(h.now)}); err != nil || n != 1 {
		t.Fatalf("bump = %d, %v", n, err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, _, err := h.store.EraseContributor(ctx, "tok-erased", "erased-synthetic", ignoreJob)
		done <- err
	}()
	for deadline := time.Now().Add(20 * time.Second); h.count("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'") == 0; {
		select {
		case err := <-done:
			t.Fatalf("erasure did not wait for the vote in flight: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("erasure never reached the tally")
		}
	}
	if err := casting.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := h.helpfulTally(target); got != 1 {
		t.Fatalf("tally = %d, want the other person's vote", got)
	}
}
