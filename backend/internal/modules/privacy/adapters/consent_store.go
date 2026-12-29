package adapters

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	dbprivacy "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/privacy"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
)

// ConsentStore persists the training-consent singleton (CS09B): one
// row per contributor holding the current training-derivative
// decision. It implements the CS09A application.ConsentStore port, so
// the domain revision guard holds end to end: the upsert moves state
// only on strictly greater revisions, and the resolve path below
// converges identical retries, conflicts divergent ones and refuses
// stale ones. Reads are owner-scoped by construction: the row key is
// the server-resolved contributor ID, so one contributor can never
// observe another's consent.
type ConsentStore struct {
	pool *pgxpool.Pool
}

// NewConsentStore wires the owned consent queries to a pool.
func NewConsentStore(pool *pgxpool.Pool) *ConsentStore {
	return &ConsentStore{pool: pool}
}

var _ privacyapp.ConsentStore = (*ConsentStore)(nil)

func rowToConsent(row dbprivacy.PrivacyTrainingConsent) domain.Consent {
	return domain.Consent{
		ContributorID: row.ContributorID, ContributorRef: row.ContributorRef,
		Purpose: row.Purpose, TermsVersion: row.TermsVersion, TermsDigest: row.TermsDigest,
		State: row.State, Revision: uint64(row.Revision),
		GrantedAt: row.GrantedAt.Time, RevokedAt: row.RevokedAt.Time,
		DecidedAt: row.DecidedAt.Time,
	}
}

// Get returns one owner's current consent. Absent consent reads as
// not found (default OFF at the application layer), sharing one shape
// so consent existence is never an ownership oracle.
func (s *ConsentStore) Get(ctx context.Context, contributorID string) (domain.Consent, error) {
	row, err := dbprivacy.New(s.pool).GetTrainingConsent(ctx, contributorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Consent{}, domain.ErrNotFound
		}
		return domain.Consent{}, err
	}
	consent := rowToConsent(row)
	if consent.TermsVersion == domain.OCREvaluationTermsV2 && consent.State == domain.StateGranted {
		if consent.Purpose != domain.OCREvaluationPurpose {
			consent.BindingInvalidated = true
			return consent, nil
		}
		current, err := dbprivacy.New(s.pool).OCREvaluationGrantBindingCurrent(ctx, dbprivacy.OCREvaluationGrantBindingCurrentParams{
			ContributorID: consent.ContributorID, Revision: int64(consent.Revision),
		})
		if err != nil {
			return domain.Consent{}, err
		}
		consent.BindingInvalidated = !current
	}
	return consent, nil
}

// Put moves one owner's consent through the revision-guarded upsert.
// Fresh rows and strictly greater revisions store; a no-row upsert
// resolves against the stored row: identical retries converge with
// replayed=true, divergent same-revision writes conflict, and smaller
// revisions refuse as stale — so a racing stale offline ON can never
// undo a revocation. The recorded revocations hold grants back, never
// an OFF.
func (s *ConsentStore) Put(ctx context.Context, c domain.Consent) (bool, bool, error) {
	_, stored, replayed, err := s.persist(ctx, c, privacyapp.Caller{}, "")
	return stored, replayed, err
}

// EvaluationBinding resolves the active binding of the verified signing key.
func (s *ConsentStore) EvaluationBinding(ctx context.Context, caller privacyapp.Caller) (string, error) {
	var owner pgtype.UUID
	if err := owner.Scan(caller.ContributorID); err != nil || !owner.Valid || caller.KeyFingerprint == "" {
		return "", privacyapp.ErrUnauthorized
	}
	id, err := dbprivacy.New(s.pool).OCREvaluationBinding(ctx, dbprivacy.OCREvaluationBindingParams{
		ContributorID: owner, KeyFingerprint: caller.KeyFingerprint,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", privacyapp.ErrUnauthorized
	}
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// EvaluationGrantCurrent checks effective status for the verified key.
func (s *ConsentStore) EvaluationGrantCurrent(ctx context.Context, caller privacyapp.Caller, revision uint64) (bool, error) {
	if caller.KeyFingerprint == "" {
		return false, nil
	}
	return dbprivacy.New(s.pool).OCREvaluationGrantBindingCurrent(ctx, dbprivacy.OCREvaluationGrantBindingCurrentParams{
		ContributorID: caller.ContributorID, Revision: int64(revision),
		KeyFingerprint: pgtype.Text{String: caller.KeyFingerprint, Valid: true},
	})
}

// PutEvaluationGrant returns the persisted decision, including the database
// timestamp taken while the contributor, key and binding are locked.
func (s *ConsentStore) PutEvaluationGrant(ctx context.Context, c domain.Consent, caller privacyapp.Caller, bindingID string) (domain.Consent, bool, error) {
	saved, _, replayed, err := s.persist(ctx, c, caller, bindingID)
	return saved, replayed, err
}

func (s *ConsentStore) persist(ctx context.Context, c domain.Consent, caller privacyapp.Caller, expectedBinding string) (domain.Consent, bool, bool, error) {
	if c.Revision > math.MaxInt64 {
		return domain.Consent{}, false, false, domain.ErrInvalidRequest
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Consent{}, false, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := dbprivacy.New(tx)
	if err := q.LockTrainingOwner(ctx, c.ContributorID); err != nil {
		return domain.Consent{}, false, false, err
	}
	var bindingID pgtype.UUID
	if c.State == domain.StateGranted && c.Purpose == domain.OCREvaluationPurpose {
		var owner, expected pgtype.UUID
		if caller.ContributorID != c.ContributorID || caller.KeyFingerprint == "" ||
			owner.Scan(c.ContributorID) != nil || !owner.Valid ||
			expected.Scan(expectedBinding) != nil || !expected.Valid {
			return domain.Consent{}, false, false, privacyapp.ErrUnauthorized
		}
		bindingID, err = q.LockOCREvaluationOwner(ctx, dbprivacy.LockOCREvaluationOwnerParams{
			ContributorID: owner, ContributorRef: pgtype.Text{String: c.ContributorRef, Valid: true},
			BindingInstanceID: expected, KeyFingerprint: caller.KeyFingerprint,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Consent{}, false, false, privacyapp.ErrUnauthorized
		}
		if err != nil {
			return domain.Consent{}, false, false, err
		}
	}
	fence, fenceErr := q.GetTrainingRevocation(ctx, c.ContributorID)
	if fenceErr != nil && !errors.Is(fenceErr, pgx.ErrNoRows) {
		return domain.Consent{}, false, false, fenceErr
	}
	if fenceErr == nil && c.State == domain.StateGranted && c.Revision <= uint64(fence.Revision) {
		return domain.Consent{}, false, false, domain.ErrStaleConsent
	}
	if bindingID.Valid {
		at, err := q.OCREvaluationDecisionAt(ctx)
		if err != nil {
			return domain.Consent{}, false, false, err
		}
		c.GrantedAt, c.DecidedAt = at.Time, at.Time
	}
	row, err := q.UpsertTrainingConsent(ctx, dbprivacy.UpsertTrainingConsentParams{
		ContributorID: c.ContributorID, ContributorRef: c.ContributorRef,
		Purpose: c.Purpose, TermsVersion: c.TermsVersion, TermsDigest: c.TermsDigest,
		State: c.State, Revision: int64(c.Revision),
		GrantedAt: pgTime(c.GrantedAt), RevokedAt: pgTime(c.RevokedAt),
		OcrEvaluationBindingID: bindingID,
		DecidedAt:              pgTime(c.DecidedAt), LastClientRevision: int64(domain.MaxConsentRevision),
	})
	stored, replayed := true, false
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return domain.Consent{}, false, false, err
		}
		current, loadErr := q.GetTrainingConsent(ctx, c.ContributorID)
		if loadErr != nil {
			return domain.Consent{}, false, false, loadErr
		}
		if c.Revision == uint64(current.Revision) && bindingID.Valid && current.OcrEvaluationBindingID != bindingID {
			return domain.Consent{}, false, false, domain.ErrStaleConsent
		}
		stored, replayed, err = resolveConsentConflict(c, rowToConsent(current))
		row = current
		if err != nil {
			return domain.Consent{}, false, false, err
		}
	}
	if c.State == domain.StateRevoked {
		if err := q.RecordTrainingRevocation(ctx, dbprivacy.RecordTrainingRevocationParams{ContributorID: c.ContributorID, Revision: int64(c.Revision), RevokedAt: pgTime(c.RevokedAt)}); err != nil {
			return domain.Consent{}, false, false, err
		}
		if _, err := q.TombstoneOwnerTrainingBatch(ctx, c.ContributorID); err != nil {
			return domain.Consent{}, false, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Consent{}, false, false, err
	}
	return rowToConsent(row), stored, replayed, nil
}

// resolveConsentConflict compares a guarded-out write against the
// stored row. Identical retries converge on the stored row regardless
// of the race; divergent same-revision payloads conflict instead of
// forking the singleton; smaller revisions are stale.
func resolveConsentConflict(c, stored domain.Consent) (bool, bool, error) {
	if c.Revision < stored.Revision {
		return false, false, domain.ErrStaleConsent
	}
	if c.Revision == stored.Revision {
		if consentEqual(c, stored) {
			return false, true, nil
		}
		if stored.State == domain.StateRevoked && c.State == domain.StateGranted {
			return false, false, domain.ErrStaleConsent
		}
		return false, false, domain.ErrConflict
	}
	// Unreachable: the guarded upsert writes every strictly greater
	// revision, so a no-row write with a greater revision means the
	// row changed under us. Fail closed instead of forking history.
	return false, false, domain.ErrConflict
}

// consentEqual compares two consent rows decision by decision.
// Attempt instants are excluded: the revision is the decision
// identity and writers stamp server time per attempt, so racing
// identical retries carry different instants but stay the same
// decision (CS09C e2e correction — a live clock must still converge).
func consentEqual(a, b domain.Consent) bool {
	return a.ContributorID == b.ContributorID &&
		a.ContributorRef == b.ContributorRef &&
		a.Purpose == b.Purpose &&
		a.TermsVersion == b.TermsVersion &&
		a.TermsDigest == b.TermsDigest &&
		a.State == b.State &&
		a.Revision == b.Revision
}
