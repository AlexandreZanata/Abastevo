package adapters

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// Community-facing bind errors. The composition root maps them onto the
// community sentinels; this package never imports community code.
var (
	ErrUnknownObject = errors.New("evidence: unknown object")
	ErrNotOwner      = errors.New("evidence: object owned by another contributor")
	ErrAlreadyBound  = errors.New("evidence: object already bound to another observation")
	ErrNoObject      = errors.New("evidence: no verified object for session")
)

// Store persists sessions and verified objects.
type Store struct {
	pool             *pgxpool.Pool
	intakeConfigured bool
	maxPendingPhotos int
	maxInProgress    int
}

// NewStore wires the owned generated queries to a pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// NewIntakeStore is mandatory for production admission. maxPendingPhotos bounds
// the sessions whose copies still wait for deletion; zero keeps photos closed.
func NewIntakeStore(pool *pgxpool.Pool, maxPendingPhotos int) *Store {
	return &Store{pool: pool, intakeConfigured: true, maxPendingPhotos: maxPendingPhotos,
		maxInProgress: min(maxPendingPhotos, maxPhotosInProgress)}
}

// ObjectData carries one verified snapshot for atomic persistence.
// ReceivedAt is the first-receipt instant (the VERIFYING transition);
// the store persists it as the immutable 24 h deadline anchor, and a
// zero value falls back to the row creation time.
type ObjectData struct {
	ID              string
	FinalKey        string
	SourceSHA256    string
	SanitizedSHA256 string
	Width           int
	Height          int
	DHash           uint64
	ReceivedAt      time.Time
}

func mustUUID(text string) (pgtype.UUID, error) {
	raw, err := hex.DecodeString(stripDashes(text))
	if err != nil || len(raw) != 16 {
		return pgtype.UUID{}, errors.New("adapters: malformed UUID")
	}
	var id pgtype.UUID
	copy(id.Bytes[:], raw)
	id.Valid = true
	return id, nil
}

func stripDashes(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '-' {
			out = append(out, s[i])
		}
	}
	return string(out)
}

func uuidString(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	hexed := hex.EncodeToString(id.Bytes[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32]
}

func pgTime(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// ReserveSession persists one reservation with atomic admission
// (SEC03-A, B-BR-005): replay-first natural-key lookup, then the
// daily count plus live-byte budgets, then insert — all in one
// transaction under a per-contributor advisory lock, so parallel
// floods cannot overshoot. Identical retries converge on the winner
// without consuming budget (readable even at full quota);
// divergent payloads conflict with domain.ErrConflict; over-budget
// fresh rows refuse with domain.ErrQuotaDenied. It returns the
// stored row — the winner on convergence — so callers presign from
// persisted facts, never from loser intent.
func (s *Store) ReserveSession(ctx context.Context, sess domain.Session, budget domain.ReserveBudget) (stored domain.Session, replayed bool, err error) {
	if s.intakeConfigured {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	defer func() {
		if s.intakeConfigured && err != nil && !errors.Is(err, domain.ErrConflict) && !errors.Is(err, domain.ErrQuotaDenied) {
			err = errors.Join(application.ErrEnforcementUnhealthy, err)
		}
	}()
	uid, err := mustUUID(sess.ID)
	if err != nil {
		return domain.Session{}, false, err
	}
	var captureID pgtype.UUID
	if sess.PhotoCaptureID != "" {
		captureID, err = mustUUID(sess.PhotoCaptureID)
		if err != nil {
			return domain.Session{}, false, err
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Session{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('reserve:' || $1))`, sess.ContributorRef); err != nil {
		return domain.Session{}, false, err
	}
	tq := evidence.New(tx)
	if row, err := tq.GetSessionByNaturalKey(ctx, evidence.GetSessionByNaturalKeyParams{
		ContributorRef: sess.ContributorRef, ClientSessionID: sess.ClientSessionID,
	}); err == nil {
		if row.Mime != sess.MIME || row.DeclaredBytes != sess.DeclaredBytes ||
			!strings.EqualFold(row.ClaimedSha256, sess.ClaimedSHA256) || uuidString(row.PhotoCaptureID) != sess.PhotoCaptureID {
			return domain.Session{}, false, domain.ErrConflict
		}
		if sess.OCREvaluationConsentRevision == 0 && row.OcrEvaluationConsentRevision.Valid {
			if err := tq.ClearSessionOCREvaluationConsent(ctx, row.ID); err != nil {
				return domain.Session{}, false, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.Session{}, false, err
		}
		return mapSession(row.ID, row.ContributorRef, row.ClientSessionID, row.Mime, row.DeclaredBytes, row.ClaimedSha256, row.QuarantineKey, row.Status, row.CreatedAt, row.ExpiresAt, row.UpdatedAt, row.PolicyVersion, row.PhotoCaptureID), true, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Session{}, false, err
	}
	dayCount, err := tq.CountSessionsSince(ctx, evidence.CountSessionsSinceParams{
		ContributorRef: sess.ContributorRef, Since: pgTime(budget.DayStart),
	})
	if err != nil {
		return domain.Session{}, false, err
	}
	liveBytes, err := tq.SumLiveBytesSince(ctx, evidence.SumLiveBytesSinceParams{
		ContributorRef: sess.ContributorRef, Since: pgTime(budget.DayStart), Now: pgTime(budget.Now),
	})
	if err != nil {
		return domain.Session{}, false, err
	}
	if int(dayCount) >= budget.MaxCount || liveBytes+sess.DeclaredBytes > budget.MaxBytes {
		return domain.Session{}, false, domain.ErrQuotaDenied
	}
	if s.intakeConfigured {
		if err := tq.LockIntakeAdmission(ctx); err != nil {
			return domain.Session{}, false, err
		}
		// A reservation holds no shared place until its bytes start to
		// arrive (ClaimUpload); a full store still refuses it early.
		if err := s.requireIntake(ctx, tq, 1); err != nil {
			return domain.Session{}, false, err
		}
		places, err := tq.CountContributorPhotoPlaces(ctx, sess.ContributorRef)
		if err != nil {
			return domain.Session{}, false, err
		}
		if places >= s.contributorPlaces() {
			return domain.Session{}, false, domain.ErrQuotaDenied
		}
	}
	inserted, err := tq.InsertSession(ctx, evidence.InsertSessionParams{
		ID: uid, ContributorRef: sess.ContributorRef,
		ClientSessionID: sess.ClientSessionID, Mime: sess.MIME,
		DeclaredBytes: sess.DeclaredBytes, ClaimedSha256: sess.ClaimedSHA256,
		QuarantineKey: sess.QuarantineKey, Status: sess.Status,
		CreatedAt: pgTime(sess.CreatedAt), ExpiresAt: pgTime(sess.ExpiresAt),
		PolicyVersion: sess.PolicyVersion, PhotoCaptureID: captureID,
		OcrEvaluationConsentRevision: pgtype.Int8{Int64: sess.OCREvaluationConsentRevision, Valid: sess.OCREvaluationConsentRevision > 0},
	})
	_ = inserted
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			return s.resolveConflict(ctx, sess)
		}
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return domain.Session{}, false, domain.ErrConflict
		}
		return domain.Session{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Session{}, false, err
	}
	return sess, false, nil
}

// resolveConflict compares a retried reservation against the stored row:
// identical replays converge on the winner, divergent payloads conflict.
func (s *Store) resolveConflict(ctx context.Context, sess domain.Session) (domain.Session, bool, error) {
	row, err := evidence.New(s.pool).GetSessionByNaturalKey(ctx, evidence.GetSessionByNaturalKeyParams{
		ContributorRef: sess.ContributorRef, ClientSessionID: sess.ClientSessionID,
	})
	if err != nil {
		return domain.Session{}, false, err
	}
	if row.Mime != sess.MIME || row.DeclaredBytes != sess.DeclaredBytes ||
		!strings.EqualFold(row.ClaimedSha256, sess.ClaimedSHA256) || uuidString(row.PhotoCaptureID) != sess.PhotoCaptureID {
		return domain.Session{}, false, domain.ErrConflict
	}
	if sess.OCREvaluationConsentRevision == 0 && row.OcrEvaluationConsentRevision.Valid {
		if err := evidence.New(s.pool).ClearSessionOCREvaluationConsent(ctx, row.ID); err != nil {
			return domain.Session{}, false, err
		}
	}
	return mapSession(row.ID, row.ContributorRef, row.ClientSessionID, row.Mime, row.DeclaredBytes, row.ClaimedSha256, row.QuarantineKey, row.Status, row.CreatedAt, row.ExpiresAt, row.UpdatedAt, row.PolicyVersion, row.PhotoCaptureID), true, nil
}

// CompleteSession claims ISSUED→VERIFYING and enqueues the verify job in
// one transaction: no accepted completion waits without work. An already
// VERIFYING session converges (its job dedupe converges too); any other
// state refuses.
func (s *Store) CompleteSession(ctx context.Context, sessionID string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) error {
	uid, err := mustUUID(sessionID)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := evidence.New(tx)
	n, err := tq.ClaimVerifying(ctx, uid)
	if err != nil {
		return err
	}
	if n == 0 {
		_ = tx.Rollback(ctx)
		return s.convergeComplete(ctx, uid, sessionID, enqueue)
	}
	payload, _ := json.Marshal(map[string]any{"version": 1, "upload_id": sessionID})
	if err := enqueue(ctx, tx, "verify-evidence", payload, "verify:"+sessionID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// convergeComplete handles a lost claim race: VERIFYING converges with a
// (deduplicated) job, terminal states refuse.
func (s *Store) convergeComplete(ctx context.Context, uid pgtype.UUID, sessionID string, enqueue func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error) error {
	row, err := evidence.New(s.pool).GetSession(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("adapters: unknown session")
		}
		return err
	}
	if row.Status != domain.StateVerifying {
		return domain.ErrBadTransition
	}
	payload, _ := json.Marshal(map[string]any{"version": 1, "upload_id": sessionID})
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := enqueue(ctx, tx, "verify-evidence", payload, "verify:"+sessionID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RecordVerified persists VERIFYING→READY with its object row atomically:
// the DB points at the final object only together with the READY state.
// It returns the object id (fresh or converged): a concurrent terminal
// converges when it already holds this outcome; the uploaded final bytes
// stay referenced exactly once. This internal metadata compatibility method
// grants no byte-write authority; production jobs use RecordVerifiedGuarded
// and inventory the output before invoking private storage.
func (s *Store) RecordVerified(ctx context.Context, sessionID string, obj ObjectData) (string, error) {
	sessionUUID, err := mustUUID(sessionID)
	if err != nil {
		return "", err
	}
	objectUUID, err := mustUUID(obj.ID)
	if err != nil {
		return "", err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tq := evidence.New(tx)
	n, err := tq.MarkSessionReady(ctx, sessionUUID)
	if err != nil {
		return "", err
	}
	if n == 0 {
		_ = tx.Rollback(ctx)
		return s.convergeVerified(ctx, sessionUUID, obj)
	}
	if _, err := tq.InsertObject(ctx, evidence.InsertObjectParams{
		ID: objectUUID, SessionID: sessionUUID, FinalKey: obj.FinalKey,
		SourceSha256: obj.SourceSHA256, SanitizedSha256: obj.SanitizedSHA256,
		Width: int32(obj.Width), Height: int32(obj.Height),
		Dhash: int64(obj.DHash), CreatedAt: pgTime(time.Now()),
		ReceivedAt: pgTime(obj.ReceivedAt),
	}); err != nil {
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			_ = tx.Rollback(ctx)
			return s.convergeDuplicate(ctx, sessionUUID, obj)
		}
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return obj.ID, nil
}

// convergeDuplicate replays a byte-identical resubmission: the content
// key already exists, so this session converges on the existing object
// instead of dying toward DEAD on the unique constraint. Anything else
// refuses instead of forking history. Downstream capture binding still
// decides per capture, so a reused photo cannot double-count support.
func (s *Store) convergeDuplicate(ctx context.Context, sessionUUID pgtype.UUID, obj ObjectData) (string, error) {
	q := evidence.New(s.pool)
	row, err := q.GetObjectByFinalKey(ctx, obj.FinalKey)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrBadTransition
		}
		return "", err
	}
	if !strings.EqualFold(row.SourceSha256, obj.SourceSHA256) {
		return "", domain.ErrBadTransition
	}
	n, err := q.MarkSessionReady(ctx, sessionUUID)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return s.convergeVerified(ctx, sessionUUID, obj)
	}
	return uuidString(row.ID), nil
}

// convergeVerified replays a lost READY race: same outcome converges with
// the existing object id, anything else refuses instead of forking
// history.
func (s *Store) convergeVerified(ctx context.Context, sessionUUID pgtype.UUID, obj ObjectData) (string, error) {
	q := evidence.New(s.pool)
	row, err := q.GetObjectBySession(ctx, sessionUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrBadTransition
		}
		return "", err
	}
	if row.FinalKey != obj.FinalKey || row.SourceSha256 != obj.SourceSHA256 {
		return "", domain.ErrBadTransition
	}
	return uuidString(row.ID), nil
}

// RecordRejected persists VERIFYING→REJECTED with stable reason codes.
func (s *Store) RecordRejected(ctx context.Context, sessionID string, reasons []string) error {
	uid, err := mustUUID(sessionID)
	if err != nil {
		return err
	}
	n, err := evidence.New(s.pool).MarkSessionRejected(ctx, evidence.MarkSessionRejectedParams{
		ID: uid, ReasonCodes: append([]string{}, reasons...),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrBadTransition
	}
	return nil
}

// Session loads one reservation by ID.
func (s *Store) Session(ctx context.Context, id string) (domain.Session, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return domain.Session{}, err
	}
	row, err := evidence.New(s.pool).GetSession(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Session{}, errors.New("adapters: unknown session")
		}
		return domain.Session{}, err
	}
	return mapSession(row.ID, row.ContributorRef, row.ClientSessionID, row.Mime, row.DeclaredBytes, row.ClaimedSha256, row.QuarantineKey, row.Status, row.CreatedAt, row.ExpiresAt, row.UpdatedAt, row.PolicyVersion, row.PhotoCaptureID), nil
}

// SessionByNaturalKey loads one reservation by its retry key.
func (s *Store) SessionByNaturalKey(ctx context.Context, ref, client string) (domain.Session, error) {
	row, err := evidence.New(s.pool).GetSessionByNaturalKey(ctx, evidence.GetSessionByNaturalKeyParams{
		ContributorRef: ref, ClientSessionID: client,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Session{}, errors.New("adapters: unknown session")
		}
		return domain.Session{}, err
	}
	return mapSession(row.ID, row.ContributorRef, row.ClientSessionID, row.Mime, row.DeclaredBytes, row.ClaimedSha256, row.QuarantineKey, row.Status, row.CreatedAt, row.ExpiresAt, row.UpdatedAt, row.PolicyVersion, row.PhotoCaptureID), nil
}

// ObjectSignals resolves one object's duplicate-detection signals for
// consensus input derivation: the perceptual hash plus the owner the
// community port already trusts. Missing objects report ErrNoObject;
// purged payloads keep their hashes by design (bounded signals).
func (s *Store) ObjectSignals(ctx context.Context, objectID string) (dhash uint64, ownerRef string, err error) {
	uid, err := mustUUID(objectID)
	if err != nil {
		return 0, "", err
	}
	row, err := evidence.New(s.pool).GetObject(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", ErrNoObject
		}
		return 0, "", err
	}
	return uint64(row.Dhash), row.ContributorRef, nil
}

// ObjectIDBySession resolves the verified object of one session for
// owner status reads. Sessions without an object (never READY) report
// ErrNoObject instead of an empty id.
func (s *Store) ObjectIDBySession(ctx context.Context, sessionID string) (string, error) {
	uid, err := mustUUID(sessionID)
	if err != nil {
		return "", err
	}
	row, err := evidence.New(s.pool).GetObjectBySession(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNoObject
		}
		return "", err
	}
	return uuidString(row.ID), nil
}

// CountSince counts reservations by one contributor since a bound: the
// daily photo cap input for the reservation use-case.
func (s *Store) CountSince(ctx context.Context, ref string, since time.Time) (int, error) {
	n, err := evidence.New(s.pool).CountSessionsSince(ctx, evidence.CountSessionsSinceParams{
		ContributorRef: ref, Since: pgTime(since),
	})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func checkBatch(batch int) (int32, error) {
	if batch < 1 {
		return 0, errors.New("adapters: sweep batch must be positive")
	}
	return int32(batch), nil
}

// ExpireIdleSessions closes ISSUED admission at expiry or the earlier cleanup
// boundary. Actual writer leases remain protected by the disposal check.
func (s *Store) ExpireIdleSessions(ctx context.Context, now time.Time, batch int) ([]domain.SessionRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).ExpireIdleSessions(ctx, evidence.ExpireIdleSessionsParams{
		Now: pgTime(now), CleanupCutoff: pgTime(now.Add(-application.CopyRetention + application.CleanupMargin)), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.SessionRef{ID: uuidString(row.ID), QuarantineKey: row.QuarantineKey})
	}
	return out, nil
}

// ReleaseUnusedReservations closes due reservations that never started a
// transfer. They hold no bytes, so no storage call is needed. One that turns
// out to have a transfer stays with the ordinary original cleanup.
func (s *Store) ReleaseUnusedReservations(ctx context.Context, now time.Time, batch int) (int64, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return 0, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := evidence.New(tx)
	ids, err := q.ExpireUnusedReservations(ctx, evidence.ExpireUnusedReservationsParams{
		Now: pgTime(now), CleanupCutoff: pgTime(now.Add(-application.CopyRetention + application.CleanupMargin)), Batch: n,
	})
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	released, err := q.ConfirmUnusedReservations(ctx, ids)
	if err != nil {
		return 0, err
	}
	return released, tx.Commit(ctx)
}

// ListStuckVerifying lists VERIFYING sessions older than the cutoff: the
// sweeper expires the ones without a live job and requeues the young
// ones it cannot see a job for.
func (s *Store) ListStuckVerifying(ctx context.Context, cutoff time.Time, batch int) ([]domain.SessionRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).ListStuckVerifying(ctx, evidence.ListStuckVerifyingParams{
		Cutoff: pgTime(cutoff), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.SessionRef{
			ID: uuidString(row.ID), QuarantineKey: row.QuarantineKey,
			Status: domain.StateVerifying, CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

// ListYoungVerifying lists recent VERIFYING sessions for live-job
// reconciliation: missing jobs are requeued, never deleted.
func (s *Store) ListYoungVerifying(ctx context.Context, cutoff time.Time, batch int) ([]domain.SessionRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).ListYoungVerifying(ctx, evidence.ListYoungVerifyingParams{
		Cutoff: pgTime(cutoff), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.SessionRef{
			ID: uuidString(row.ID), QuarantineKey: row.QuarantineKey,
			Status: domain.StateVerifying, CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

// ExpireStuckSession closes a stuck VERIFYING session at the cleanup boundary.
// A queued job cannot extend retention; actual writer leases guard disposal.
// The age cutoff rides in
// the guarded statement itself, so a young session can never expire
// through this path even if a caller skips the list step.
func (s *Store) ExpireStuckSession(ctx context.Context, id string, cutoff time.Time) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	n, err := evidence.New(s.pool).ExpireStuckSession(ctx, evidence.ExpireStuckSessionParams{
		ID: uid, Cutoff: pgTime(cutoff),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrBadTransition
	}
	return nil
}

// MarkQuarantineDeleted records a removed original upload. Set-if-unset
// converges repeated runs; unknown ids surface as errors.
func (s *Store) MarkQuarantineDeleted(ctx context.Context, id string) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	if _, err := evidence.New(s.pool).MarkQuarantineDeleted(ctx, uid); err != nil {
		return err
	}
	return nil
}

// QuarantineCandidates lists sessions whose originals may leave storage:
// terminal or older-than-cap sessions with no deletion marker yet.
// VERIFYING sessions only appear here past the hard cap, after the stuck
// pass already expired the jobless ones.
func (s *Store) QuarantineCandidates(ctx context.Context, oldCutoff time.Time, batch int) ([]domain.SessionRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).QuarantineCandidates(ctx, evidence.QuarantineCandidatesParams{
		OldCutoff: pgTime(oldCutoff), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.SessionRef{
			ID: uuidString(row.ID), QuarantineKey: row.QuarantineKey,
			Status: row.Status, CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

// StaleFinalCandidates lists sanitized objects past the copy deadline
// cutoff for policy evaluation in Go. The SQL preselects on first
// receipt (received_at, falling back to created_at); the caller
// passes the predeadline cleanup cutoff.
func (s *Store) StaleFinalCandidates(ctx context.Context, youngCutoff time.Time, batch int) ([]domain.ObjectRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).StaleFinalCandidates(ctx, evidence.StaleFinalCandidatesParams{
		YoungCutoff: pgTime(youngCutoff), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.ObjectRef, 0, len(rows))
	for _, row := range rows {
		obj := domain.ObjectRef{
			ID: uuidString(row.ID), FinalKey: row.FinalKey,
			CreatedAt:    row.CreatedAt.Time,
			ReceivedAt:   row.ReceivedAt.Time,
			HasExtension: row.RetentionExtendedUntil.Valid,
		}
		if obj.HasExtension {
			obj.ExtendedUntil = row.RetentionExtendedUntil.Time
		}
		out = append(out, obj)
	}
	return out, nil
}

// OverdueFinals lists copies past their 24 h deadline whose bytes may
// still be present: the failing-policy signal for the intake circuit
// breaker and the overdue audit. Bounded oldest-first; the caller
// passes now minus 24 h as the cutoff.
func (s *Store) OverdueFinals(ctx context.Context, cutoff time.Time, batch int) ([]domain.ObjectRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).OverdueFinals(ctx, evidence.OverdueFinalsParams{
		Cutoff: pgTime(cutoff), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.ObjectRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.ObjectRef{
			ID: uuidString(row.ID), FinalKey: row.FinalKey,
			CreatedAt:  row.CreatedAt.Time,
			ReceivedAt: row.ReceivedAt.Time,
		})
	}
	pending, err := evidence.New(s.pool).OverdueUnconfirmedFinalOutputs(ctx, evidence.OverdueUnconfirmedFinalOutputsParams{Deadline: pgTime(cutoff.Add(application.CopyRetention)), Batch: n})
	if err != nil {
		return nil, err
	}
	for _, row := range pending {
		out = append(out, domain.ObjectRef{ID: uuidString(row.ID), FinalKey: row.FinalKey, CreatedAt: row.CreatedAt.Time, ReceivedAt: row.ReceivedAt.Time})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].ReceivedOrCreated(), out[j].ReceivedOrCreated()
		if a.Equal(b) {
			return out[i].FinalKey < out[j].FinalKey
		}
		return a.Before(b)
	})
	if len(out) > int(n) {
		out = out[:int(n)]
	}
	return out, nil
}

// OverdueOriginals lists quarantine originals past their deadline
// with bytes possibly present (SEC05-A): the originals half of the
// failing-policy signal. Bounded oldest-first.
func (s *Store) OverdueOriginals(ctx context.Context, cutoff time.Time, batch int) ([]domain.SessionRef, error) {
	n, err := checkBatch(batch)
	if err != nil {
		return nil, err
	}
	rows, err := evidence.New(s.pool).OverdueOriginals(ctx, evidence.OverdueOriginalsParams{
		Cutoff: pgTime(cutoff), Batch: n,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.SessionRef{
			ID: uuidString(row.ID), QuarantineKey: row.QuarantineKey,
			Status: row.Status, CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

// MarkFinalDeleted records removed sanitized bytes, keeping the row with
// its duplicate-signal hashes to the 90-day bound. Convergent on repeat.
func (s *Store) MarkFinalDeleted(ctx context.Context, id string) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	if _, err := evidence.New(s.pool).MarkFinalDeleted(ctx, uid); err != nil {
		return err
	}
	return nil
}

// PurgeObjectsBefore deletes at most 100 old hash rows with both confirmed
// byte-deletion receipts. Uncertain destinations retain recovery inventory.
func (s *Store) PurgeObjectsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return evidence.New(s.pool).PurgeObjectsBefore(ctx, pgTime(cutoff))
}

// IntakeHealth reports the bounded intake posture for monitoring
// (SEC03-D): live reserved buckets, today decided buckets and the
// oldest incomplete reservation. Counts, declared-byte sums and one
// timestamp only — never keys, hashes or payloads.
func (s *Store) IntakeHealth(ctx context.Context, since, now time.Time) (application.IntakeHealth, error) {
	q := evidence.New(s.pool)
	var rep application.IntakeHealth
	reserved, err := q.SumReservedSessions(ctx, pgTime(now))
	if err != nil {
		return rep, err
	}
	rep.ReservedSessions, rep.ReservedBytes = int(reserved.N), reserved.Bytes
	decided, err := q.SumDecidedSessions(ctx, pgTime(since))
	if err != nil {
		return rep, err
	}
	for _, row := range decided {
		switch row.Status {
		case domain.StateReady:
			rep.AcceptedToday, rep.AcceptedBytes = int(row.N), row.Bytes
		case domain.StateRejected:
			rep.RejectedToday, rep.RejectedBytes = int(row.N), row.Bytes
		}
	}
	oldest, err := q.OldestIncompleteSession(ctx)
	if err != nil {
		return rep, err
	}
	if oldest.Valid {
		rep.OldestIncomplete = oldest.Time
	}
	return rep, nil
}

// FindByDHash resolves recent objects sharing one perceptual hash: the
// bounded duplicate-media signal for independence checks downstream.
func (s *Store) FindByDHash(ctx context.Context, dhash uint64, since time.Time) ([]domain.ObjectRef, error) {
	rows, err := evidence.New(s.pool).FindByDHash(ctx, evidence.FindByDHashParams{
		Dhash: int64(dhash), Since: pgTime(since),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.ObjectRef, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.ObjectRef{
			ID: uuidString(row.ID), SessionID: uuidString(row.SessionID),
			FinalKey: row.FinalKey, CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

func mapSession(id pgtype.UUID, contributorRef, clientSessionID, mime string, declaredBytes int64, claimedSha256, quarantineKey, status string, createdAt, expiresAt, updatedAt pgtype.Timestamptz, policyVersion string, captureID pgtype.UUID) domain.Session {
	return domain.Session{
		ID: uuidString(id), ContributorRef: contributorRef,
		ClientSessionID: clientSessionID, PhotoCaptureID: uuidString(captureID), MIME: mime,
		DeclaredBytes: declaredBytes, MaxBytes: domain.MaxUploadBytes,
		ClaimedSHA256: claimedSha256, QuarantineKey: quarantineKey,
		Status: status, CreatedAt: createdAt.Time,
		ExpiresAt: expiresAt.Time, UpdatedAt: updatedAt.Time,
		PolicyVersion: policyVersion,
	}
}
