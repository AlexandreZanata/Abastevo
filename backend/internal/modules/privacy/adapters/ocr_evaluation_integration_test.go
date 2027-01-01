//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	legal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/legalterms"
)

const (
	evaluationOwner    = "00000000-0000-4000-8000-000000000101"
	evaluationAccount  = "00000000-0000-4000-8000-000000000102"
	evaluationKey      = "00000000-0000-4000-8000-000000000103"
	evaluationStation  = "00000000-0000-4000-8000-000000000104"
	evaluationCapture  = "00000000-0000-4000-8000-000000000105"
	evaluationSession  = "00000000-0000-4000-8000-000000000106"
	evaluationOwnerRef = "synthetic-evaluation-owner"
)

type evaluationTerms struct{}

func (evaluationTerms) CurrentVersion() string { return legal.Version }
func (evaluationTerms) CurrentDigest() string  { return legal.Digest }

func evaluationFixtureExec(t *testing.T, pool *pgxpool.Pool, sql string, values ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, values...); err != nil {
		t.Fatal(err)
	}
}

func evaluationFixture(t *testing.T) (*ConsentStore, *pgxpool.Pool, privacyapp.ConsentPorts) {
	t.Helper()
	_, pool := freshStore(t)
	store := NewConsentStore(pool)
	evaluationFixtureExec(t, pool, `INSERT INTO identity_contributors(id, attribution_token) VALUES ($1, $2)`, evaluationOwner, evaluationOwnerRef)
	evaluationFixtureExec(t, pool, `INSERT INTO identity_keys(id, contributor_id, algorithm, public_jwk, fingerprint)
		VALUES ($1, $2, 'ecdsa-p256-sha512', '{}', 'synthetic-evaluation-key')`, evaluationKey, evaluationOwner)
	evaluationFixtureExec(t, pool, `INSERT INTO accounts(id, alias, status)
		VALUES ($1, 'synthetic-evaluation', 'active')`, evaluationAccount)
	evaluationFixtureExec(t, pool, `INSERT INTO account_contributor_bindings(account_id, contributor_id, key_fingerprint, bound_at)
		VALUES ($1, $2, 'synthetic-evaluation-key', statement_timestamp() - interval '1 day')`, evaluationAccount, evaluationOwner)
	evaluationFixtureExec(t, pool, `INSERT INTO directory_stations(id, display_name)
		VALUES ($1, 'Synthetic OCR evaluation station')`, evaluationStation)
	return store, pool, privacyapp.ConsentPorts{
		Clock:       time.Now,
		Attribution: func(context.Context, string) (string, error) { return evaluationOwnerRef, nil },
		Store:       store,
		Terms:       evaluationTerms{},
	}
}

func evaluationPhoto(t *testing.T, pool *pgxpool.Pool, issued time.Time) {
	t.Helper()
	evaluationFixtureExec(t, pool, `INSERT INTO community_photo_captures
		(id, contributor_ref, key_id, client_capture_id, station_id, issued_at, camera_expires_at, expires_at, policy_version, evidence_session_id, captured_at)
		VALUES ($1, $2, $3, 'synthetic-capture', $4, $5::timestamptz,
			$5::timestamptz + interval '2 minutes', $5::timestamptz + interval '24 hours',
			'photo-capture-community-v2', $6, $5::timestamptz + interval '1 microsecond')`,
		evaluationCapture, evaluationOwnerRef, evaluationKey, evaluationStation, issued, evaluationSession)
	evaluationFixtureExec(t, pool, `INSERT INTO evidence_sessions
		(id, contributor_ref, client_session_id, mime, declared_bytes, claimed_sha256, quarantine_key,
			status, created_at, expires_at, policy_version, photo_capture_id)
		VALUES ($1, $2, 'synthetic-upload', 'image/jpeg', 12, repeat('a', 64), 'q/synthetic-text-fixture',
			'READY', $3::timestamptz + interval '1 microsecond', $3::timestamptz + interval '24 hours', 'evidence-v1', $4)`,
		evaluationSession, evaluationOwnerRef, issued, evaluationCapture)
	evaluationFixtureExec(t, pool, `INSERT INTO evidence_objects
		(id, session_id, final_key, source_sha256, sanitized_sha256, width, height, dhash, bound_capture_id)
		VALUES (gen_random_uuid(), $1, 'f/synthetic-text-fixture', repeat('a', 64), repeat('b', 64), 1, 1, 0, $2)`,
		evaluationSession, evaluationCapture)
	evaluationFixtureExec(t, pool, `INSERT INTO evidence_final_outputs (final_key, session_id, sanitized_sha256, state, deadline_at)
		VALUES ('f/synthetic-text-fixture', $1, repeat('b', 64), 'READY', $2::timestamptz + interval '24 hours')`,
		evaluationSession, issued)
}

func TestOCREvaluationRequiresFutureProvenSelectedPhotoWithinOriginalDeadline(t *testing.T) {
	store, pool, ports := evaluationFixture(t)
	ctx := t.Context()
	caller := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
	now := time.Now().UTC().Truncate(time.Microsecond)
	grantAt := now.Add(-15 * time.Minute)
	ports.Clock = func() time.Time { return grantAt }
	evaluationPhoto(t, pool, now.Add(-10*time.Minute))
	eligible := func(want bool) {
		t.Helper()
		ok, err := store.CanEvaluateOCR(ctx, evaluationCapture)
		if err != nil || ok != want {
			t.Fatalf("eligible = %v, want %v, err = %v", ok, want, err)
		}
	}
	eligible(false)
	legacy := privacyapp.GrantDTO{TermsVersion: domain.TrainingTermsV1, TermsDigest: "digest-v1", Revision: 1}
	if _, err := privacyapp.GrantConsent(ctx, ports, caller, legacy); !errors.Is(err, domain.ErrTermsOutdated) {
		t.Fatalf("superseded grant = %v", err)
	}
	evaluationFixtureExec(t, pool, `INSERT INTO privacy_training_consents
		(contributor_id, contributor_ref, state, terms_version, terms_digest, revision, granted_at, decided_at)
		VALUES ($1, $2, 'GRANTED', $3, $4, 1, $5, $5)`,
		evaluationOwner, evaluationOwnerRef, legacy.TermsVersion, legacy.TermsDigest, grantAt)
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions SET ocr_evaluation_consent_revision = 1 WHERE id = $1`, evaluationSession)
	eligible(false)
	if view, err := privacyapp.ReadConsent(ctx, ports, caller); err != nil || view.Granted || !view.NeedsReGrant {
		t.Fatalf("legacy receipt = %+v, %v", view, err)
	}

	current := privacyapp.GrantDTO{TermsVersion: legal.Version, TermsDigest: legal.Digest, Revision: 2}
	saved, err := privacyapp.GrantConsent(ctx, ports, caller, current)
	if err != nil {
		t.Fatal(err)
	}
	eligible(false)
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions SET ocr_evaluation_consent_revision = 2 WHERE id = $1`, evaluationSession)
	eligible(false)
	setEvaluationCaptureTime(t, pool, saved.DecidedAt.Add(-2*time.Second))
	eligible(false)
	setEvaluationCaptureTime(t, pool, saved.DecidedAt)
	eligible(false)
	setEvaluationCaptureTime(t, pool, saved.DecidedAt.Add(time.Microsecond))
	eligible(true)
	evaluationFixtureExec(t, pool, `UPDATE community_photo_captures SET policy_version = 'photo-capture-ui-test-v1' WHERE id = $1`, evaluationCapture)
	eligible(false)
	evaluationFixtureExec(t, pool, `UPDATE community_photo_captures SET policy_version = 'photo-capture-community-v2' WHERE id = $1`, evaluationCapture)
	evaluationFixtureExec(t, pool, `UPDATE evidence_final_outputs SET deadline_at = statement_timestamp() WHERE session_id = $1`, evaluationSession)
	eligible(false)
	evaluationFixtureExec(t, pool, `UPDATE evidence_final_outputs SET deadline_at = statement_timestamp() + interval '1 hour' WHERE session_id = $1`, evaluationSession)
	eligible(true)

	errs := make(chan error, 2)
	start := make(chan struct{})
	go func() {
		<-start
		_, err := privacyapp.RevokeConsent(ctx, ports, caller, privacyapp.RevokeDTO{Revision: 3})
		errs <- err
	}()
	go func() {
		<-start
		_, err := privacyapp.GrantConsent(ctx, ports, caller, current)
		if errors.Is(err, domain.ErrStaleConsent) {
			err = nil
		}
		errs <- err
	}()
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	eligible(false)
	evaluationFixtureExec(t, pool, `UPDATE privacy_training_consents
		SET state = 'GRANTED', revoked_at = NULL, revision = 2,
			ocr_evaluation_binding_id = (SELECT binding_instance_id FROM account_contributor_bindings WHERE contributor_id = $1)
		WHERE contributor_id = $1`, evaluationOwner)
	eligible(false) // A restored grant is still beneath the durable withdrawal fence.

	ports.Clock = func() time.Time { return now.Add(-time.Minute) }
	current.Revision = 4
	if _, err := privacyapp.GrantConsent(ctx, ports, caller, current); err != nil {
		t.Fatal(err)
	}
	eligible(false)
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions SET ocr_evaluation_consent_revision = 4 WHERE id = $1`, evaluationSession)
	eligible(false) // A late upload carrying the latest decision still has an earlier camera authorization.
}

func TestOCREvaluationAccountDeletionWinsAgainstGrantAndSelection(t *testing.T) {
	store, pool, ports := evaluationFixture(t)
	ctx := t.Context()
	caller := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
	now := time.Now().UTC().Truncate(time.Microsecond)
	ports.Clock = func() time.Time { return now.Add(-20 * time.Minute) }
	current := privacyapp.GrantDTO{TermsVersion: legal.Version, TermsDigest: legal.Digest, Revision: 1}
	saved, err := privacyapp.GrantConsent(ctx, ports, caller, current)
	if err != nil {
		t.Fatal(err)
	}
	evaluationPhoto(t, pool, saved.DecidedAt.Add(time.Microsecond))
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions SET ocr_evaluation_consent_revision = 1 WHERE id = $1`, evaluationSession)
	if ok, err := store.CanEvaluateOCR(ctx, evaluationCapture); err != nil || !ok {
		t.Fatalf("initial eligibility = %v, %v", ok, err)
	}
	current.Revision = 2
	grantResult := make(chan error, 1)
	start := make(chan struct{})
	go func() {
		<-start
		_, err := privacyapp.GrantConsent(ctx, ports, caller, current)
		grantResult <- err
	}()
	close(start)
	if _, err := accountpg.NewPGStore(pool).DeleteAccount(ctx, evaluationAccount, now.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := <-grantResult; err != nil && !errors.Is(err, privacyapp.ErrUnauthorized) {
		t.Fatalf("racing grant = %v", err)
	}
	if ok, err := store.CanEvaluateOCR(ctx, evaluationCapture); err != nil || ok {
		t.Fatalf("erasure intent left selection open: %v, %v", ok, err)
	}
	current.Revision = 9
	if _, err := privacyapp.GrantConsent(ctx, ports, caller, current); !errors.Is(err, privacyapp.ErrUnauthorized) {
		t.Fatalf("erased account grant = %v", err)
	}
}

func TestOCREvaluationSurvivesSameBindingProofButRequiresFreshGrantAfterRealRebind(t *testing.T) {
	store, pool, ports := evaluationFixture(t)
	ctx := t.Context()
	caller := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
	accounts := accountpg.NewPGStore(pool)
	now := time.Now().UTC().Truncate(time.Second)
	grantAt := now.Add(-20 * time.Minute)
	ports.Clock = func() time.Time { return grantAt }
	grant := privacyapp.GrantDTO{TermsVersion: legal.Version, TermsDigest: legal.Digest, Revision: 1}
	saved, err := privacyapp.GrantConsent(ctx, ports, caller, grant)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Purpose != domain.OCREvaluationPurpose {
		t.Fatalf("persisted purpose = %q", saved.Purpose)
	}
	evaluationPhoto(t, pool, saved.DecidedAt.Add(time.Microsecond))
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions SET ocr_evaluation_consent_revision = 1 WHERE id = $1`, evaluationSession)
	check := func(want bool) {
		t.Helper()
		if ok, err := store.CanEvaluateOCR(ctx, evaluationCapture); err != nil || ok != want {
			t.Fatalf("eligibility = %v, want %v: %v", ok, want, err)
		}
		view, err := privacyapp.ReadConsent(ctx, ports, caller)
		if err != nil || view.Granted != want || view.NeedsReGrant == want || view.Revision != 1 {
			t.Fatalf("status = %+v, want effective grant %v at revision 1: %v", view, want, err)
		}
	}
	check(true)
	binding := accountdomain.ContributorBinding{
		AccountID: evaluationAccount, ContributorID: evaluationOwner,
		KeyFingerprint: "synthetic-evaluation-key", BoundAt: now.Unix(),
	}
	rebound, err := accounts.BindContributor(ctx, binding, "00000000-0000-4000-8000-000000000120")
	if err != nil {
		t.Fatal(err)
	}
	if rebound.BoundAt >= binding.BoundAt {
		t.Fatalf("repeated proof replaced the original timestamp: %d", rebound.BoundAt)
	}
	check(true)
	// Same-second unbind/rebind with the same fingerprint is a new binding.
	if err := accounts.UnbindContributor(ctx, evaluationAccount, evaluationOwner, "00000000-0000-4000-8000-000000000121", saved.DecidedAt.Unix()); err != nil {
		t.Fatal(err)
	}
	binding.BoundAt = saved.DecidedAt.Unix()
	if _, err := accounts.BindContributor(ctx, binding, "00000000-0000-4000-8000-000000000122"); err != nil {
		t.Fatal(err)
	}
	check(false)
	if _, err := privacyapp.GrantConsent(ctx, ports, caller, grant); !errors.Is(err, domain.ErrStaleConsent) {
		t.Fatalf("old grant replay under a new binding: %v", err)
	}
	grant.Revision = 2
	if _, err := privacyapp.GrantConsent(ctx, ports, caller, grant); err != nil {
		t.Fatal(err)
	}
	if view, err := privacyapp.ReadConsent(ctx, ports, caller); err != nil || !view.Granted || view.NeedsReGrant || view.Revision != 2 {
		t.Fatalf("re-grant status = %+v: %v", view, err)
	}
	if ok, err := store.CanEvaluateOCR(ctx, evaluationCapture); err != nil || ok {
		t.Fatalf("new grant revived earlier selection: %v, %v", ok, err)
	}
	binding.KeyFingerprint = "synthetic-rotated-key"
	if _, err := accounts.BindContributor(ctx, binding, "00000000-0000-4000-8000-000000000123"); err != nil {
		t.Fatal(err)
	}
	binding.KeyFingerprint = "synthetic-evaluation-key"
	if _, err := accounts.BindContributor(ctx, binding, "00000000-0000-4000-8000-000000000124"); err != nil {
		t.Fatal(err)
	}
	if view, err := privacyapp.ReadConsent(ctx, ports, caller); err != nil || view.Granted || !view.NeedsReGrant || view.Revision != 2 {
		t.Fatalf("rotating back revived the grant: %+v, %v", view, err)
	}
}

func setEvaluationCaptureTime(t *testing.T, pool *pgxpool.Pool, issuedAt time.Time) {
	t.Helper()
	evaluationFixtureExec(t, pool, `UPDATE community_photo_captures
		SET issued_at = $2, camera_expires_at = $2::timestamptz + interval '2 minutes',
			captured_at = $2::timestamptz + interval '1 microsecond', expires_at = $2::timestamptz + interval '24 hours'
		WHERE id = $1`, evaluationCapture, issuedAt)
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions
		SET created_at = $2::timestamptz + interval '1 microsecond', expires_at = $2::timestamptz + interval '24 hours'
		WHERE id = $1`, evaluationSession, issuedAt)
}

func TestOCREvaluationGrantDoesNotCoverCaptureIssuedWhileTheGrantWasBlocked(t *testing.T) {
	store, pool, ports := evaluationFixture(t)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('privacy-training:' || $1::text, 0))`, evaluationOwner); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	ports.Clock = func() time.Time {
		close(started)
		return time.Now().Add(-time.Minute)
	}
	type result struct {
		receipt privacyapp.ConsentResult
		err     error
	}
	grantResult := make(chan result, 1)
	go func() {
		caller := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
		grant := privacyapp.GrantDTO{TermsVersion: legal.Version, TermsDigest: legal.Digest, Revision: 1}
		receipt, err := privacyapp.GrantConsent(ctx, ports, caller, grant)
		grantResult <- result{receipt, err}
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("grant did not start")
	}
	issuedAt := time.Now().UTC().Truncate(time.Microsecond)
	evaluationPhoto(t, pool, issuedAt)
	evaluationFixtureExec(t, pool, `UPDATE evidence_sessions SET ocr_evaluation_consent_revision = 1 WHERE id = $1`, evaluationSession)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	saved := <-grantResult
	if saved.err != nil || !saved.receipt.DecidedAt.After(issuedAt) {
		t.Fatalf("persisted grant = %+v, capture issued %s, err = %v", saved.receipt, issuedAt, saved.err)
	}
	if ok, err := store.CanEvaluateOCR(ctx, evaluationCapture); err != nil || ok {
		t.Fatalf("grant covered capture issued during its wait: %v, %v", ok, err)
	}
}

func TestOCREvaluationGrantRejectsBindingChangeDuringRequest(t *testing.T) {
	_, pool, ports := evaluationFixture(t)
	accounts := accountpg.NewPGStore(pool)
	caller := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
	ports.Attribution = func(ctx context.Context, _ string) (string, error) {
		at := time.Now().Unix()
		if err := accounts.UnbindContributor(ctx, evaluationAccount, evaluationOwner, "00000000-0000-4000-8000-000000000131", at); err != nil {
			return "", err
		}
		binding := accountdomain.ContributorBinding{
			AccountID: evaluationAccount, ContributorID: evaluationOwner,
			KeyFingerprint: "synthetic-evaluation-key", BoundAt: at,
		}
		if _, err := accounts.BindContributor(ctx, binding, "00000000-0000-4000-8000-000000000132"); err != nil {
			return "", err
		}
		return evaluationOwnerRef, nil
	}
	grant := privacyapp.GrantDTO{TermsVersion: legal.Version, TermsDigest: legal.Digest, Revision: 1}
	if _, err := privacyapp.GrantConsent(t.Context(), ports, caller, grant); !errors.Is(err, privacyapp.ErrUnauthorized) {
		t.Fatalf("grant spanning a binding change: %v", err)
	}
}

func TestOCREvaluationGrantRequiresCurrentBindingKeyButWithdrawalDoesNot(t *testing.T) {
	_, pool, ports := evaluationFixture(t)
	ctx := t.Context()
	current := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
	other := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-other-evaluation-key"}
	evaluationFixtureExec(t, pool, `INSERT INTO identity_keys (id, contributor_id, algorithm, public_jwk, fingerprint)
		VALUES (gen_random_uuid(), $1, 'ecdsa-p256-sha512', '{}', $2)`, evaluationOwner, other.KeyFingerprint)
	grant := privacyapp.GrantDTO{TermsVersion: legal.Version, TermsDigest: legal.Digest, Revision: 1}

	if _, err := privacyapp.GrantConsent(ctx, ports, other, grant); !errors.Is(err, privacyapp.ErrUnauthorized) {
		t.Fatalf("unbound signing key grant: %v", err)
	}
	first, err := privacyapp.GrantConsent(ctx, ports, current, grant)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := privacyapp.GrantConsent(ctx, ports, current, grant)
	if err != nil || !replay.Replayed || !replay.DecidedAt.Equal(first.DecidedAt) {
		t.Fatalf("same-binding replay = %+v, %v", replay, err)
	}
	if _, err := privacyapp.GrantConsent(ctx, ports, other, grant); !errors.Is(err, privacyapp.ErrUnauthorized) {
		t.Fatalf("unbound signing key replay: %v", err)
	}
	if view, err := privacyapp.ReadConsent(ctx, ports, other); err != nil ||
		view.Granted || !view.NeedsReGrant || view.Revision != grant.Revision {
		t.Fatalf("unbound signing key status = %+v, %v", view, err)
	}
	if _, err := privacyapp.RevokeConsent(ctx, ports, other, privacyapp.RevokeDTO{Revision: 2}); err != nil {
		t.Fatalf("withdrawal on unbound signing key: %v", err)
	}
	if view, err := privacyapp.ReadConsent(ctx, ports, current); err != nil || view.Granted || view.State != domain.StateRevoked {
		t.Fatalf("withdrawn status = %+v, %v", view, err)
	}
}

// The app counts the next revision from the status it reads, so a text that
// never arrived, a lost reply and a late copy must all end in the last decision.
func TestOCREvaluationGrantFollowsTheRevisionOfTheStatusAfterAnUnansweredOne(t *testing.T) {
	store, pool, ports := evaluationFixture(t)
	ctx := t.Context()
	caller := privacyapp.Caller{ContributorID: evaluationOwner, KeyFingerprint: "synthetic-evaluation-key"}
	grant := func(version, digest string, revision uint64) error {
		_, err := privacyapp.GrantConsent(ctx, ports, caller, privacyapp.GrantDTO{TermsVersion: version, TermsDigest: digest, Revision: revision})
		return err
	}
	status := func(revision uint64, granted bool) {
		t.Helper()
		view, err := privacyapp.ReadConsent(ctx, ports, caller)
		if err != nil || view.Revision != revision || view.Granted != granted {
			t.Fatalf("status = %+v, %v, want revision %d and granted %v", view, err, revision, granted)
		}
	}
	older := func(revision uint64) error { return grant(domain.TrainingTermsV1, legal.PreviousDigest, revision) }
	current := func(revision uint64) error { return grant(legal.Version, legal.Digest, revision) }

	if err := older(1); !errors.Is(err, domain.ErrTermsOutdated) {
		t.Fatalf("grant of the replaced text = %v", err)
	}
	status(0, false)
	if err := current(1); err != nil {
		t.Fatalf("current text at the revision of the refused one: %v", err)
	}
	status(1, true)

	// The previous server stored the older text and its reply was lost.
	if _, err := pool.Exec(ctx, `UPDATE privacy_training_consents SET terms_version = $2, terms_digest = $3,
		purpose = 'TRAINING', ocr_evaluation_binding_id = NULL WHERE contributor_id = $1`,
		evaluationOwner, domain.TrainingTermsV1, legal.PreviousDigest); err != nil {
		t.Fatal(err)
	}
	status(1, false)
	if err := current(1); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("current text over the stored older one: %v", err)
	}
	status(1, false)
	if err := current(2); err != nil {
		t.Fatal(err)
	}
	status(2, true)
	if _, err := privacyapp.RevokeConsent(ctx, ports, caller, privacyapp.RevokeDTO{Revision: 3}); err != nil {
		t.Fatal(err)
	}
	for revision := uint64(1); revision <= 3; revision++ {
		if err := current(revision); !errors.Is(err, domain.ErrStaleConsent) {
			t.Fatalf("late grant %d after the withdrawal: %v", revision, err)
		}
		if err := older(revision); !errors.Is(err, domain.ErrTermsOutdated) {
			t.Fatalf("late older grant %d after the withdrawal: %v", revision, err)
		}
	}
	if row, err := store.Get(ctx, evaluationOwner); err != nil || row.State != domain.StateRevoked || row.Revision != 3 {
		t.Fatalf("stored decision = %+v, %v", row, err)
	}
}
