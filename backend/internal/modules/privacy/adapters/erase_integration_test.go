//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	communityapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	communitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	evidenceadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	privacydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	trustadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trust/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const (
	eraseContributorID = "c1111111-0000-4000-8000-000000000001"
	eraseToken         = "tok-victim"
	eraseStationID     = "d2222222-0000-4000-8000-000000000001"
	eraseObservationID = "b3333333-0000-4000-8000-000000000001"
	eraseConfirmID     = "f4444444-0000-4000-8000-000000000001"
	eraseDisputeID     = "e5555555-0000-4000-8000-000000000001"
	eraseSessionID     = "a6666666-0000-4000-8000-000000000001"
	eraseObjectID      = "07abcdef-0000-4000-8000-000000000001"
	eraseTrustID       = "d7777777-0000-4000-8000-000000000001"
)

// seedErasureFixtures inserts one owner's footprint across every owned
// module with plain SQL: identity, one station observation with a
// confirmation and a dispute, one evidence session with a final object,
// and one trust verdict. It models the pre-erasure backup rows.
func seedErasureFixtures(t *testing.T, ctx context.Context, db pgx.Tx) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture: %v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO identity_contributors (id, status, attribution_token)
		VALUES ('` + eraseContributorID + `', 'active', '` + eraseToken + `')`)
	exec(`INSERT INTO identity_keys (id, contributor_id, algorithm, public_jwk, fingerprint)
		VALUES ('88888888-0000-4000-8000-000000000001', '` + eraseContributorID + `', 'ecdsa-p256-sha512', '{}', 'fp-victim')`)
	exec(`INSERT INTO directory_stations (id, display_name) VALUES ('` + eraseStationID + `', 'Victim Station')`)
	exec(`INSERT INTO community_observations
		(id, contributor_ref, client_submission_id, station_id, fuel_product, unit,
		 amount_milli_brl, condition_kind, qualifier_key, received_at, policy_version)
		VALUES ('` + eraseObservationID + `', '` + eraseToken + `', 'obs-1', '` + eraseStationID + `',
		 'GASOLINE_REGULAR', 'L', 5890, 'STANDARD', 'STANDARD', now(), 'community-v1')`)
	exec(`INSERT INTO community_confirmations
		(id, observation_id, contributor_ref, client_submission_id, policy_version)
		VALUES ('` + eraseConfirmID + `', '` + eraseObservationID + `', '` + eraseToken + `', 'conf-1', 'community-v1')`)
	exec(`INSERT INTO community_disputes
		(id, target_observation_id, contributor_ref, client_submission_id, reason, policy_version)
		VALUES ('` + eraseDisputeID + `', '` + eraseObservationID + `', '` + eraseToken + `', 'disp-1', 'OTHER', 'community-v1')`)
	exec(`INSERT INTO evidence_sessions
		(id, contributor_ref, client_session_id, mime, declared_bytes, claimed_sha256,
		 quarantine_key, status, expires_at, policy_version)
		VALUES ('` + eraseSessionID + `', '` + eraseToken + `', 'sess-1', 'image/jpeg', 100,
		 'aa', 'q/erase-victim-1', 'READY', now() + interval '1 hour', 'evidence-v1')`)
	exec(`INSERT INTO evidence_objects
		(id, session_id, final_key, source_sha256, sanitized_sha256, width, height, dhash)
		VALUES ('` + eraseObjectID + `', '` + eraseSessionID + `', 'f/erase-victim-1', 'bb', 'cc', 4, 4, 42)`)
	exec(`INSERT INTO trust_decisions
		(id, contributor_ref, tier, reason, policy_version)
		VALUES ('` + eraseTrustID + `', '` + eraseToken + `', 'ESTABLISHED', 'review', 'trust-v1')`)
	exec(`INSERT INTO trust_current (contributor_ref, tier) VALUES ('` + eraseToken + `', 'ESTABLISHED')`)
	exec(`INSERT INTO privacy_training_consents
		(contributor_id, contributor_ref, terms_version, terms_digest, state, revision, granted_at, decided_at)
		VALUES ('` + eraseContributorID + `', '` + eraseToken + `', 'training-terms-v1', 'digest-v1', 'GRANTED', 1, now(), now())`)
	exec(`INSERT INTO privacy_training_derivatives
		(image_id, consent_revision, contributor_id, contributor_ref, source_sha256,
		 derivative_sha256, captured_at, terms_version, terms_digest, state, promoted_at,object_key)
		VALUES ('erase-derivative-1', 1, '` + eraseContributorID + `', '` + eraseToken + `', 'sh-erase',
		 'dh-erase', now(), 'training-terms-v1', 'digest-v1', 'ACTIVE', now(), 'training/v1/'||to_char(now() AT TIME ZONE 'UTC','YYYY-MM-DD')||'/erase-derivative-1-1.jpg')`)
}

type eraseTerms struct{}

func (eraseTerms) CurrentVersion() string { return "training-terms-v1" }
func (eraseTerms) CurrentDigest() string  { return "digest-v1" }

type eraseHarness struct {
	privacy   *Store
	deleted   [][2]string
	jobs      []string
	newIDs    []string
	n         int
	clockTime time.Time
	training  *TrainingObjects
	s3        *fakeS3
}

func (h *eraseHarness) newID() (string, error) {
	h.n++
	return fmt.Sprintf("d0000000-0000-4000-8000-0000000001%02d", h.n), nil
}

func queryCount(t *testing.T, ctx context.Context, db pgx.Tx, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func queryText(t *testing.T, ctx context.Context, db pgx.Tx, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := db.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
		t.Fatalf("text: %v", err)
	}
	return s
}

func erasePorts(t *testing.T, h *eraseHarness, s *Store, pool *pgxpool.Pool) privacyapp.ErasePorts {
	t.Helper()
	s3 := &fakeS3{objects: map[string][]byte{}}
	srv := httptest.NewServer(s3)
	t.Cleanup(srv.Close)
	h.s3 = s3
	h.training = NewTrainingObjects(TrainingObjectConfig{
		Endpoint: srv.URL, Bucket: "validation-private", Region: "us-east-1",
		AccessKeyID: "test", SecretAccessKey: "test-secret-test-secret-test12",
	})
	return privacyapp.ErasePorts{
		Clock: func() time.Time { return h.clockTime },
		NewID: h.newID,
		Attribution: func(context.Context, string) (string, error) {
			return eraseToken, nil
		},
		Store:     s,
		Identity:  identityadapters.NewRegistrar(pool),
		Community: communityadapters.NewStore(pool),
		Evidence:  evidenceadapters.NewStore(pool),
		Training: TrainingErasure{
			Clock:       func() time.Time { return h.clockTime },
			Attribution: func(context.Context, string) (string, error) { return eraseToken, nil },
			Consents:    NewConsentStore(pool),
			Terms:       eraseTerms{},
			Inventory:   NewPromotionStore(pool),
			Objects:     h.training,
		},
		Trust: trustadapters.NewStore(pool),
		DeleteObject: func(_ context.Context, key, namespace string) error {
			h.deleted = append(h.deleted, [2]string{key, namespace})
			return nil
		},
		EnqueueJob: func(_ context.Context, _ pgx.Tx, kind string, _ []byte, _ string) error {
			h.jobs = append(h.jobs, kind)
			return nil
		},
	}
}

func TestEraseRemovesLinksMediaAndLocation(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	base := time.Now().Truncate(time.Millisecond)

	admin, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = admin.Rollback(ctx) }()
	seedErasureFixtures(t, ctx, admin)
	if err := admin.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// One READY export archive of the same owner: erasure purges bytes.
	expReq, err := privacydomain.NewRequest(privacydomain.RequestParams{
		ID: "e9999999-0000-4000-8000-000000000001", ContributorID: eraseContributorID,
		ContributorRef: eraseToken, ClientSubmissionID: "export-1",
		Type: privacydomain.TypeExport, RequestedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	var exportJobs int
	if _, _, err := s.RequestExport(ctx, expReq, enqueueOK(&exportJobs)); err != nil {
		t.Fatal(err)
	}
	archive := []byte(`{"format":"privacy-export-v1"}`)
	if err := s.CompleteExport(ctx, expReq.ID, archive, ArchiveSHA256(archive), base); err != nil {
		t.Fatal(err)
	}

	h := &eraseHarness{privacy: s, clockTime: base.Add(time.Hour)}
	ports := erasePorts(t, h, s, pool)
	// One minimized derivative copy of the same owner in the private
	// namespace, like the promotion job would store it.
	var promotedAt time.Time
	if err := pool.QueryRow(ctx, `SELECT promoted_at FROM privacy_training_derivatives WHERE image_id='erase-derivative-1'`).Scan(&promotedAt); err != nil {
		t.Fatal(err)
	}
	derivativeKey := privacyapp.TrainingObjectKey("erase-derivative-1", 1, promotedAt)
	if derivativeKey == "" {
		t.Fatal("empty derivative key")
	}
	if err := h.training.Put(ctx, derivativeKey, []byte("minimized")); err != nil {
		t.Fatalf("seed bytes: %v", err)
	}
	report, err := privacyapp.Erase(ctx, ports, eraseContributorID, privacyapp.EraseDTO{
		ClientSubmissionID: "erase-1", Reason: "owner request",
	})
	if err != nil {
		t.Fatalf("erase = %v", err)
	}
	if !report.IdentityRevoked || report.KeysRevoked != 1 {
		t.Errorf("identity = %+v", report)
	}
	if report.ObsUnlinked != 1 || report.VotesUnlinked != 2 || report.KeysRecomputed != 1 {
		t.Errorf("community = %+v", report)
	}
	if report.SessionsPurged != 1 || report.ObjectsPurged != 1 {
		t.Errorf("evidence = %+v", report)
	}
	if report.TrustUnlinked != 1 {
		t.Errorf("trust = %+v", report)
	}
	if report.TrainingRevoked != 1 || report.TrainingPurged != 1 {
		t.Errorf("training = %+v", report)
	}
	if report.ArchivesPurged != 1 {
		t.Errorf("exports = %+v", report)
	}
	if len(h.deleted) != 2 {
		t.Errorf("storage deletes = %v", h.deleted)
	}
	if len(h.jobs) == 0 {
		t.Error("no recompute/erasure jobs enqueued")
	}

	check, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = check.Rollback(ctx) }()
	// Identity revoked and unlinked.
	if got := queryText(t, ctx, check, `SELECT status FROM identity_contributors WHERE id = $1`, eraseContributorID); got != "deleted" {
		t.Errorf("contributor status = %q", got)
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM identity_contributors WHERE id = $1 AND attribution_token IS NOT NULL`, eraseContributorID); n != 0 {
		t.Error("attribution token survives")
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM identity_keys WHERE contributor_id = $1 AND revoked_at IS NULL`, eraseContributorID); n != 0 {
		t.Error("live keys survive")
	}
	// Community links gone, facts stay.
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM community_observations WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("observation links survive")
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM community_observations WHERE id = $1::uuid`, eraseObservationID); n != 1 {
		t.Error("price fact deleted instead of unlinked")
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM community_confirmations WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("confirmation links survive")
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM community_disputes WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("dispute links survive")
	}
	// Evidence purged.
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM evidence_sessions WHERE contributor_ref = $1 AND status != 'EXPIRED'`, eraseToken); n != 0 {
		t.Error("live sessions survive")
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM evidence_objects o JOIN evidence_sessions se ON se.id = o.session_id WHERE se.contributor_ref = $1 AND o.final_deleted_at IS NULL`, eraseToken); n != 0 {
		t.Error("live objects survive")
	}
	// Trust reads NEW with no linked history.
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM trust_current WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("trust projection survives")
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM trust_decisions WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("trust links survive")
	}
	// Export bytes purged; the purged download reads as expired.
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM privacy_requests WHERE contributor_id = $1 AND archive IS NOT NULL`, eraseContributorID); n != 0 {
		t.Error("export bytes survive")
	}
	// Training consent revoked, derivative tombstoned, bytes gone.
	if got := queryText(t, ctx, check, `SELECT state FROM privacy_training_consents WHERE contributor_id = $1`, eraseContributorID); got != "REVOKED" {
		t.Errorf("consent state = %q", got)
	}
	if got := queryText(t, ctx, check, `SELECT state FROM privacy_training_derivatives WHERE image_id = 'erase-derivative-1'`); got != "REVOKED" {
		t.Errorf("derivative state = %q", got)
	}
	if exists, err := h.training.Exists(ctx, derivativeKey); err != nil || exists {
		t.Errorf("derivative bytes survive: %v, %v", exists, err)
	}
	// Ledger holds one row per scope.
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM privacy_deletion_ledger WHERE contributor_id = $1`, eraseContributorID); n != 6 {
		t.Errorf("ledger rows = %d, want 6", n)
	}
	if err := check.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	// Repeated erasure converges: the completed request replays.
	again, err := privacyapp.Erase(ctx, ports, eraseContributorID, privacyapp.EraseDTO{
		ClientSubmissionID: "erase-1", Reason: "owner request",
	})
	if err != nil {
		t.Fatalf("repeat erase = %v", err)
	}
	if !again.Replayed {
		t.Errorf("completed erasure did not converge: %+v", again)
	}
}

func TestRestoreReappliesDeletion(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	base := time.Now().Truncate(time.Millisecond)

	seed, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seed.Rollback(ctx) }()
	seedErasureFixtures(t, ctx, seed)
	if err := seed.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	h := &eraseHarness{privacy: s, clockTime: base}
	ports := erasePorts(t, h, s, pool)
	if _, err := privacyapp.Erase(ctx, ports, eraseContributorID, privacyapp.EraseDTO{
		ClientSubmissionID: "erase-1", Reason: "owner request",
	}); err != nil {
		t.Fatalf("erase = %v", err)
	}

	// A stale backup restores the pre-erasure bytes over the current
	// rows: links point at the owner again. Traffic stays closed until
	// the ledger replays: replay pending is observable through the
	// unstamped ledger.
	stale, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stale.Rollback(ctx) }()
	restored := func(sql string, args ...any) {
		t.Helper()
		if _, err := stale.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("stale restore: %v", err)
		}
	}
	restored(`UPDATE identity_contributors SET status = 'active', attribution_token = $2, deleted_at = NULL WHERE id = $1`, eraseContributorID, eraseToken)
	restored(`UPDATE identity_keys SET revoked_at = NULL WHERE contributor_id = $1`, eraseContributorID)
	restored(`UPDATE community_observations SET contributor_ref = $2 WHERE id = $1::uuid`, eraseObservationID, eraseToken)
	restored(`UPDATE community_confirmations SET contributor_ref = $2 WHERE id = $1::uuid`, eraseConfirmID, eraseToken)
	restored(`UPDATE community_disputes SET contributor_ref = $2 WHERE id = $1::uuid`, eraseDisputeID, eraseToken)
	restored(`UPDATE evidence_sessions SET status = 'READY', quarantine_deleted_at = NULL WHERE id = $1::uuid`, eraseSessionID)
	restored(`UPDATE evidence_objects SET final_deleted_at = NULL WHERE id = $1::uuid`, eraseObjectID)
	restored(`INSERT INTO trust_current (contributor_ref, tier) VALUES ($1, 'ESTABLISHED')`, eraseToken)
	restored(`UPDATE trust_decisions SET contributor_ref = $2 WHERE id = $1::uuid`, eraseTrustID, eraseToken)
	if err := stale.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	check, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = check.Rollback(ctx) }()
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM community_observations WHERE contributor_ref = $1`, eraseToken); n != 1 {
		t.Fatalf("restored links = %d, want 1", n)
	}
	if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM privacy_deletion_ledger WHERE contributor_id = $1 AND replayed_at IS NULL`, eraseContributorID); n != 6 {
		t.Fatalf("pending replay rows = %d, want 6", n)
	}
	if err := check.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	replayed, err := privacyapp.ReplayLedger(ctx, ports, eraseContributorID)
	if err != nil {
		t.Fatalf("replay = %v", err)
	}
	if replayed.ObsUnlinked != 1 || replayed.TrustUnlinked < 1 {
		t.Errorf("replay report = %+v", replayed)
	}
	verify, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = verify.Rollback(ctx) }()
	if n := queryCount(t, ctx, verify, `SELECT COUNT(*) FROM community_observations WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("restored observation links survive replay")
	}
	if n := queryCount(t, ctx, verify, `SELECT COUNT(*) FROM trust_current WHERE contributor_ref = $1`, eraseToken); n != 0 {
		t.Error("restored trust projection survives replay")
	}
	if n := queryCount(t, ctx, verify, `SELECT COUNT(*) FROM evidence_objects o JOIN evidence_sessions se ON se.id = o.session_id WHERE se.contributor_ref = $1 AND o.final_deleted_at IS NULL`, eraseToken); n != 0 {
		t.Error("restored objects survive replay")
	}
	if n := queryCount(t, ctx, verify, `SELECT COUNT(*) FROM privacy_deletion_ledger WHERE contributor_id = $1 AND replayed_at IS NULL`, eraseContributorID); n != 0 {
		t.Error("replay left unstamped rows")
	}
	// A second replay converges without work.
	if _, err := privacyapp.ReplayLedger(ctx, ports, eraseContributorID); err != nil {
		t.Errorf("second replay = %v", err)
	}
}

// A block outlives the account: prices of a blocked contributor weigh
// nothing after the erasure and after the replay on a restored copy.
func TestErasureKeepsBlockedPricesOutOfConsensus(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	seed, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seed.Rollback(ctx) }()
	seedErasureFixtures(t, ctx, seed)
	for _, sql := range []string{
		`INSERT INTO community_observation_decisions (id, observation_id, sequence, to_state, reason_codes, policy_version, occurred_at, actor_ref)
			VALUES ('c8888888-0000-4000-8000-000000000001', '` + eraseObservationID + `', 1, 'VALIDATED', '{}', 'community-v1', now(), 'worker')`,
		`UPDATE trust_current SET tier = 'BLOCKED'`,
		`UPDATE trust_decisions SET tier = 'BLOCKED', case_refs = '{case-1}'`,
	} {
		if _, err := seed.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	communityStore, trustStore := communityadapters.NewStore(pool), trustadapters.NewStore(pool)
	supporters := func() int {
		t.Helper()
		result, err := communityapp.Recompute(ctx, communityapp.RecomputePorts{
			Store: communityStore, Anchors: communityStore.EligibleAnchors, Confirmations: communityStore.ConfirmationsForAnchors,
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
			Photo: func(context.Context, communitydomain.Observation) (communityapp.PhotoInfo, error) {
				return communityapp.PhotoInfo{}, nil
			},
			Moderation: func(context.Context, communitydomain.PriceKey) (bool, error) { return false, nil },
		}, eraseObservationID)
		if err != nil {
			t.Fatal(err)
		}
		return result.Supporters
	}
	if n := supporters(); n != 0 {
		t.Fatalf("blocked price supports before = %d", n)
	}
	h := &eraseHarness{privacy: s, clockTime: time.Now()}
	ports := erasePorts(t, h, s, pool)
	recomputes := 0
	ports.EnqueueJob = func(ctx context.Context, _ pgx.Tx, kind string, _ []byte, _ string) error {
		if kind != "community-consensus" {
			return nil
		}
		recomputes++
		var blocked int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM trust_current WHERE tier='BLOCKED' AND contributor_ref LIKE 'erased-%'`).Scan(&blocked); err != nil {
			return err
		}
		if blocked != recomputes {
			t.Errorf("recompute %d queued with %d blocks under the opaque references", recomputes, blocked)
		}
		return nil
	}
	if _, err := privacyapp.Erase(ctx, ports, eraseContributorID, privacyapp.EraseDTO{ClientSubmissionID: "erase-blocked", Reason: "owner request"}); err != nil {
		t.Fatal(err)
	}
	if n := supporters(); n != 0 || recomputes != 1 {
		t.Errorf("after erasure = %d supporters, %d recomputes; want 0 and 1", n, recomputes)
	}
	for sql, args := range map[string][]any{
		`UPDATE community_observations SET contributor_ref = $1`:                   {eraseToken},
		`UPDATE community_confirmations SET contributor_ref = $1`:                  {eraseToken},
		`UPDATE trust_decisions SET contributor_ref = $1`:                          {eraseToken},
		`INSERT INTO trust_current (contributor_ref, tier) VALUES ($1, 'BLOCKED')`: {eraseToken},
	} {
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := privacyapp.ReplayLedger(ctx, ports, eraseContributorID); err != nil {
		t.Fatal(err)
	}
	if n := supporters(); n != 0 || recomputes != 2 {
		t.Errorf("after replay = %d supporters, %d recomputes; want 0 and 2", n, recomputes)
	}
}

func TestNoRestoredDataServedBeforeReplay(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	base := time.Now().Truncate(time.Millisecond)

	seed, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = seed.Rollback(ctx) }()
	seedErasureFixtures(t, ctx, seed)
	if err := seed.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	expReq, err := privacydomain.NewRequest(privacydomain.RequestParams{
		ID: "e9999999-0000-4000-8000-000000000001", ContributorID: eraseContributorID,
		ContributorRef: eraseToken, ClientSubmissionID: "export-1",
		Type: privacydomain.TypeExport, RequestedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	var exportJobs int
	if _, _, err := s.RequestExport(ctx, expReq, enqueueOK(&exportJobs)); err != nil {
		t.Fatal(err)
	}
	archive := []byte(`{"format":"privacy-export-v1"}`)
	if err := s.CompleteExport(ctx, expReq.ID, archive, ArchiveSHA256(archive), base); err != nil {
		t.Fatal(err)
	}
	h := &eraseHarness{privacy: s, clockTime: base.Add(time.Hour)}
	ports := erasePorts(t, h, s, pool)
	if _, err := privacyapp.Erase(ctx, ports, eraseContributorID, privacyapp.EraseDTO{
		ClientSubmissionID: "erase-1", Reason: "owner request",
	}); err != nil {
		t.Fatalf("erase = %v", err)
	}
	// The purged READY export refuses downloads: nothing erased is
	// served, before or after any restore.
	dlPorts := privacyapp.Ports{
		Clock: func() time.Time { return base.Add(2 * time.Hour) },
		Store: s,
	}
	if _, err := privacyapp.Download(ctx, dlPorts, privacyapp.Caller{ContributorID: eraseContributorID}, expReq.ID); !isExpired(err) {
		t.Errorf("purged download = %v, want expiry", err)
	}
	// A stale restore brings the receipt row back without bytes; the
	// download still refuses until replay re-purges.
	stale, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stale.Rollback(ctx) }()
	if _, err := stale.Exec(ctx, `INSERT INTO privacy_requests
		(id, contributor_id, contributor_ref, client_submission_id, type, status,
		 requested_at, ready_at, expires_at, completed_at, policy_version)
		VALUES ('e9999999-0000-4000-8000-000000000001', $1, $2, 'export-1', 'EXPORT',
		 'READY', $3::timestamptz, $3::timestamptz, $3::timestamptz + interval '24 hours', $3::timestamptz, 'privacy-v1')
		ON CONFLICT (id) DO UPDATE SET archive = NULL`,
		eraseContributorID, eraseToken, base); err != nil {
		t.Fatalf("stale restore: %v", err)
	}
	if err := stale.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := privacyapp.Download(ctx, dlPorts, privacyapp.Caller{ContributorID: eraseContributorID}, expReq.ID); !isExpired(err) {
		t.Errorf("restored download = %v, want expiry before replay", err)
	}
}

func isExpired(err error) bool {
	return err != nil && strings.Contains(err.Error(), "expired")
}

func TestFailedErasureResumesAllScopesOnSQL(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seedErasureFixtures(t, ctx, tx)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	h := &eraseHarness{privacy: s, clockTime: time.Now().Add(time.Hour)}
	p := erasePorts(t, h, s, pool)
	deleteObject := p.DeleteObject
	p.DeleteObject = func(context.Context, string, string) error { return errors.New("storage unavailable") }
	dto := privacyapp.EraseDTO{ClientSubmissionID: "retry-storage", Reason: "owner request"}
	if _, err := privacyapp.Erase(ctx, p, eraseContributorID, dto); err == nil {
		t.Fatal("expected storage failure")
	}
	var status string
	if err := pool.QueryRow(ctx, "SELECT status FROM privacy_requests WHERE client_submission_id=$1", dto.ClientSubmissionID).Scan(&status); err != nil || status != "FAILED" {
		t.Fatal(status, err)
	}
	// Only the scope without its storage waits for the retry.
	var waiting string
	if err := pool.QueryRow(ctx, `SELECT string_agg(s,',') FROM unnest(ARRAY['IDENTITY','TRUST','COMMUNITY','EVIDENCE','TRAINING','EXPORTS']) s
		WHERE NOT EXISTS (SELECT 1 FROM privacy_deletion_ledger l WHERE l.contributor_id=$1 AND l.scope=s)`, eraseContributorID).Scan(&waiting); err != nil || waiting != "EVIDENCE" {
		t.Fatal("scopes left for the retry", waiting, err)
	}
	p.DeleteObject = deleteObject
	// The production resolver must still work after identity revocation.
	p.Attribution = identityadapters.NewRegistrar(pool).AttributionToken
	report, err := privacyapp.Erase(ctx, p, eraseContributorID, dto)
	if err != nil {
		t.Fatal(err)
	}
	req, err := s.Get(ctx, report.RequestID)
	if err != nil || req.Status != privacydomain.StatusReady {
		t.Fatal(req, err)
	}
	rows, err := s.ListLedger(ctx, eraseContributorID)
	if err != nil || len(rows) != 6 {
		t.Fatal(len(rows), err)
	}
	if report.ObjectsPurged == 0 {
		t.Fatalf("retry skipped failed scopes: %+v", report)
	}
	var stillUnlinked bool
	if err := pool.QueryRow(ctx, "SELECT attribution_token IS NULL FROM identity_contributors WHERE id=$1", eraseContributorID).Scan(&stillUnlinked); err != nil || !stillUnlinked {
		t.Fatal("retry reminted an identity reference", stillUnlinked, err)
	}
	// Concurrent completion is convergent; a stale failure cannot downgrade it.
	if err := s.CompleteDeletionRequest(ctx, report.RequestID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.FailExport(ctx, report.RequestID, time.Now()); !errors.Is(err, privacydomain.ErrBadState) {
		t.Fatal("ready downgraded", err)
	}
}

// Each further deletion of an erased contributor ends READY and creates no
// attribution token: it runs under the reference of the first one or, once that
// receipt no longer names the contributor, under a value that names nobody.
func TestFurtherErasuresOfAnErasedContributorConvergeOnSQL(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { seedErasureFixtures(t, ctx, tx); return nil }); err != nil {
		t.Fatal(err)
	}
	h := &eraseHarness{privacy: s, clockTime: time.Now().Add(time.Hour)}
	p := erasePorts(t, h, s, pool)
	p.NewID, p.Attribution = jobs.NewUUIDv4, identityadapters.NewRegistrar(pool).AttributionToken
	erase := func(key string) (reference string) {
		t.Helper()
		report, err := privacyapp.Erase(ctx, p, eraseContributorID, privacyapp.EraseDTO{ClientSubmissionID: key, Reason: "owner request"})
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		req, err := s.Get(ctx, report.RequestID)
		if err != nil || req.Status != privacydomain.StatusReady {
			t.Fatalf("%s: %+v, %v", key, req, err)
		}
		var cleared bool
		if err := pool.QueryRow(ctx, "SELECT attribution_token IS NULL FROM identity_contributors WHERE id=$1", eraseContributorID).Scan(&cleared); err != nil || !cleared {
			t.Errorf("%s: the erased contributor holds a token again (%v)", key, err)
		}
		return req.ContributorRef
	}
	if first, second := erase("first"), erase("second"); first != eraseToken || second != first {
		t.Errorf("references = %q and %q, want %q", first, second, eraseToken)
	}
	if _, err := s.UnlinkDeletionRequests(ctx, []string{eraseContributorID}, h.clockTime.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if third := erase("third"); third == "" || third == eraseToken {
		t.Errorf("reference without an earlier receipt = %q", third)
	}
	rows, err := s.ListLedger(ctx, eraseContributorID)
	if err != nil || len(rows) != 6 {
		t.Fatal(len(rows), err)
	}
	for _, row := range rows {
		if row.ContributorRef != eraseToken {
			t.Errorf("ledger row of %s names %q", row.Scope, row.ContributorRef)
		}
	}
}

// Whatever revision is stored, the erasure withdraws the consent, removes the
// derivatives, records every scope and ends READY.
func TestErasureRevokesConsentAtAnyStoredRevisionOnSQL(t *testing.T) {
	for _, revision := range []int64{1, int64(privacydomain.MaxConsentRevision), math.MaxInt64 - 1, math.MaxInt64} {
		t.Run(fmt.Sprint(revision), func(t *testing.T) {
			s, pool := freshStore(t)
			ctx := context.Background()
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			seedErasureFixtures(t, ctx, tx)
			if _, err := tx.Exec(ctx, "UPDATE privacy_training_consents SET revision=$1", revision); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "UPDATE privacy_training_derivatives SET consent_revision=$1,object_key=replace(object_key,'-1.jpg','-'||$1::bigint||'.jpg')", revision); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			h := &eraseHarness{privacy: s, clockTime: time.Now().Add(time.Hour)}
			report, err := privacyapp.Erase(ctx, erasePorts(t, h, s, pool), eraseContributorID, privacyapp.EraseDTO{ClientSubmissionID: "erase-revision", Reason: "owner request"})
			if err != nil {
				t.Fatalf("erase = %v", err)
			}
			if req, err := s.Get(ctx, report.RequestID); err != nil || req.Status != privacydomain.StatusReady {
				t.Fatal(req.Status, err)
			}
			check, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = check.Rollback(ctx) }()
			if got := queryText(t, ctx, check, `SELECT state FROM privacy_training_consents WHERE contributor_id = $1`, eraseContributorID); got != "REVOKED" {
				t.Errorf("consent state = %q", got)
			}
			if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM privacy_training_revocations WHERE contributor_id = $1 AND revision >= $2`, eraseContributorID, revision); n != 1 {
				t.Errorf("revocation fences = %d, want 1", n)
			}
			if got := queryText(t, ctx, check, `SELECT state||' '||output_state FROM privacy_training_derivatives`); got != "REVOKED PURGED" {
				t.Errorf("derivative = %q", got)
			}
			if n := queryCount(t, ctx, check, `SELECT COUNT(*) FROM privacy_deletion_ledger WHERE contributor_id = $1`, eraseContributorID); n != 6 {
				t.Errorf("ledger rows = %d, want 6", n)
			}
		})
	}
}
