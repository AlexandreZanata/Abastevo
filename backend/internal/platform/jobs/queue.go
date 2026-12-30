package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
)

var (
	// ErrStaleLease means another claim already superseded this holder: the
	// effect must not be applied or acknowledged twice.
	ErrStaleLease = errors.New("jobs: stale lease")
	// ErrNoJob means nothing claimable right now, not a failure.
	ErrNoJob = errors.New("jobs: nothing claimable")
	// ErrNotDead means the job does not exist or is not dead right now.
	ErrNotDead = errors.New("jobs: not a dead job")
	// ErrAlreadyAcknowledged means the job's current death already has an
	// acknowledgement.
	ErrAlreadyAcknowledged = errors.New("jobs: dead job already acknowledged")
)

// Job is one unit of durable work.
type Job struct {
	ID          string
	Kind        string
	Payload     []byte
	DedupeKey   string
	Status      string
	Attempts    int32
	MaxAttempts int32
	LeaseToken  int64
	WorkerID    string
	LastError   string
	CreatedAt   time.Time
}

// Queue moves jobs through the owned tables.
type Queue struct {
	busyUntil atomic.Int64
	pool      *pgxpool.Pool
}

// NewQueue wires the owned generated queries to a pool.
func NewQueue(pool *pgxpool.Pool) *Queue {
	return &Queue{pool: pool}
}

// NewUUIDv4 mints identifiers from crypto/rand.
func NewUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	hexed := hex.EncodeToString(b[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32], nil
}

// NewVoucherCode mints one one-time voucher code from crypto/rand
// (EMP-AGREE-004). Only its SHA-256 is ever stored or logged.
func NewVoucherCode() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func mustUUID(text string) (pgtype.UUID, error) {
	raw, err := hex.DecodeString(stripDashes(text))
	if err != nil || len(raw) != 16 {
		return pgtype.UUID{}, errors.New("jobs: malformed UUID")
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

// EnqueueResult reports the platform-owned enqueue outcome. Created is
// false when an identical dedupe key already existed and the call
// converged on the stored job; callers that budget fresh work must not
// charge converged enqueues against that budget. Status is the stored job
// state after the call so callers can act on converged dead work.
type EnqueueResult struct {
	ID      string
	Created bool
	Status  string
}

// Enqueue stores one job, sharing the caller's transaction when given one
// (pass the pool for standalone enqueue). Payload must be valid JSON;
// dedupe constrains repeats only when non-empty. Re-enqueueing an existing
// dedupe key converges on the stored id instead of forking the work.
func Enqueue(ctx context.Context, db platform.DBTX, kind string, payload []byte, dedupeKey string, maxAttempts int32, notBefore time.Time) (EnqueueResult, error) {
	if kind == "" {
		return EnqueueResult{}, errors.New("jobs: empty kind")
	}
	if !json.Valid(payload) {
		return EnqueueResult{}, errors.New("jobs: payload must be JSON")
	}
	if maxAttempts < 1 {
		return EnqueueResult{}, errors.New("jobs: max attempts must be positive")
	}
	id, err := NewUUIDv4()
	if err != nil {
		return EnqueueResult{}, err
	}
	uid, err := mustUUID(id)
	if err != nil {
		return EnqueueResult{}, err
	}
	var dedupe pgtype.Text
	if dedupeKey != "" {
		dedupe = pgtype.Text{String: dedupeKey, Valid: true}
	}
	if notBefore.IsZero() {
		notBefore = time.Now()
	}
	returned, err := platform.New(db).EnqueueJob(ctx, platform.EnqueueJobParams{
		ID:          uid,
		Kind:        kind,
		Payload:     payload,
		DedupeKey:   dedupe,
		MaxAttempts: maxAttempts,
		NotBefore:   pgtype.Timestamptz{Time: notBefore, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// ON CONFLICT DO NOTHING waits for an in-flight conflicting
			// insert, so a visible stored job is already committed.
			existing, rerr := platform.New(db).GetJobByDedupe(ctx, dedupe)
			if rerr != nil {
				return EnqueueResult{}, rerr
			}
			return EnqueueResult{ID: uuidString(existing.ID), Created: false, Status: existing.Status}, nil
		}
		return EnqueueResult{}, err
	}
	return EnqueueResult{ID: uuidString(returned), Created: true, Status: "queued"}, nil
}

// Claim takes the oldest claimable job of a kind ("" for any), fencing it
// with a fresh lease token. Expired leases re-enter the pool automatically.
// After the last attempt that happens once, with Attempts above MaxAttempts,
// so that the handler can settle what the dead worker left; then they park.
func (q *Queue) Claim(ctx context.Context, kind, workerID string, leaseTTL time.Duration) (Job, error) {
	return q.claim(ctx, kind, workerID, leaseTTL, nil)
}

func (q *Queue) claim(ctx context.Context, kind, workerID string, leaseTTL time.Duration, excludedKinds []string) (Job, error) {
	if workerID == "" {
		return Job{}, errors.New("jobs: worker id required")
	}
	if leaseTTL <= 0 {
		return Job{}, errors.New("jobs: positive lease TTL required")
	}
	if excludedKinds == nil {
		excludedKinds = []string{}
	}
	row, err := platform.New(q.pool).ClaimJob(ctx, platform.ClaimJobParams{
		Kind:          kind,
		WorkerID:      workerID,
		LeaseTtl:      interval(leaseTTL),
		ExcludedKinds: excludedKinds,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Job{}, ErrNoJob
		}
		return Job{}, err
	}
	return mapJob(row.ID, row.Kind, row.Payload, row.DedupeKey, row.Status, row.Attempts, row.MaxAttempts, row.LeaseToken, row.WorkerID, row.LastError, row.CreatedAt), nil
}

// Renew extends a held lease from now. ErrStaleLease means the job has a new
// owner or already ended.
func (q *Queue) Renew(ctx context.Context, id string, token int64, leaseTTL time.Duration) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	n, err := platform.New(q.pool).RenewJobLease(ctx, platform.RenewJobLeaseParams{
		ID: uid, LeaseToken: token, LeaseTtl: interval(leaseTTL),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleLease
	}
	return nil
}

func interval(d time.Duration) string {
	return fmt.Sprintf("%d microseconds", d.Microseconds())
}

// Complete acknowledges a held lease. A superseded token fails instead of
// overwriting the new holder.
func (q *Queue) Complete(ctx context.Context, id string, token int64) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	n, err := platform.New(q.pool).CompleteJob(ctx, platform.CompleteJobParams{ID: uid, LeaseToken: token})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleLease
	}
	return nil
}

// Fail records an attempt; capped jobs park in DEAD with the reason kept.
// Stale tokens fail without touching the new holder.
func (q *Queue) Fail(ctx context.Context, id string, token int64, retryDelay time.Duration, reason string) (string, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return "", err
	}
	if retryDelay < 0 {
		retryDelay = 0
	}
	status, err := platform.New(q.pool).FailJob(ctx, platform.FailJobParams{
		ID:         uid,
		LeaseToken: token,
		RetryDelay: interval(retryDelay),
		LastError:  storableText(reason),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrStaleLease
		}
		return "", err
	}
	return status, nil
}

// Postpone returns a held job to the queue with its attempt given back.
// Stale tokens fail without touching the new holder.
func (q *Queue) Postpone(ctx context.Context, id string, token int64, delay time.Duration, reason string) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	n, err := platform.New(q.pool).PostponeJob(ctx, platform.PostponeJobParams{
		ID: uid, LeaseToken: token, Delay: interval(max(delay, 0)), Reason: storableText(reason),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrStaleLease
	}
	return nil
}

// storedReasonLimit bounds the reason kept with a job, in bytes. An error can
// quote a whole answer of another service; its beginning names the cause.
const storedReasonLimit = 8 << 10

// storableText drops what a PostgreSQL text column refuses. An error text can
// quote raw bytes, and a refused reason would leave the job leased and
// repeated forever.
func storableText(text string) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "\uFFFD")
	if len(text) <= storedReasonLimit {
		return text
	}
	cut := storedReasonLimit
	for !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// ReplayDead requeues a DEAD job with an audited reason and a fresh budget.
func (q *Queue) ReplayDead(ctx context.Context, id, reason string) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	if reason == "" {
		return errors.New("jobs: replay needs an audited reason")
	}
	n, err := platform.New(q.pool).ReplayDeadJob(ctx, platform.ReplayDeadJobParams{ID: uid, Reason: reason})
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("jobs: not a dead job")
	}
	return nil
}

// ReplayReasons is the closed list an operator chooses from when a replay is
// written to a company log, so no free text reaches it.
var ReplayReasons = []string{"cause_fixed", "database_fixed", "config_fixed"}

// LockTx reads one job and holds its row until tx ends.
func LockTx(ctx context.Context, tx pgx.Tx, id string) (Job, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return Job{}, err
	}
	r, err := platform.New(tx).LockJob(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNoJob
	}
	if err != nil {
		return Job{}, err
	}
	return mapJob(r.ID, r.Kind, r.Payload, r.DedupeKey, r.Status, r.Attempts, r.MaxAttempts,
		r.LeaseToken, r.WorkerID, r.LastError, r.CreatedAt), nil
}

// ReplayDeadTx is ReplayDead inside the caller's transaction, so the requeue
// commits with the record of who asked for it.
func ReplayDeadTx(ctx context.Context, tx pgx.Tx, id, reason string) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	if reason == "" {
		return errors.New("jobs: replay needs an audited reason")
	}
	n, err := platform.New(tx).ReplayDeadJob(ctx, platform.ReplayDeadJobParams{ID: uid, Reason: reason})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotDead
	}
	return nil
}

// DeadJob is one dead job awaiting replay or acknowledgement.
type DeadJob struct {
	ID        string
	Kind      string
	Attempts  int32
	LastError string
	CreatedAt time.Time
	// OrgID is set only for the kinds replayed per company.
	OrgID string
}

// ListDead returns up to limit dead jobs whose current death has no
// acknowledgement, oldest first.
func (q *Queue) ListDead(ctx context.Context, limit int32) ([]DeadJob, error) {
	if limit <= 0 {
		return nil, errors.New("jobs: list limit must be positive")
	}
	rows, err := platform.New(q.pool).ListUnacknowledgedDeadJobs(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]DeadJob, 0, len(rows))
	for _, r := range rows {
		out = append(out, DeadJob{
			ID: idString(r.ID), Kind: r.Kind, Attempts: r.Attempts,
			LastError: r.LastError, CreatedAt: r.CreatedAt.Time, OrgID: r.OrgID,
		})
	}
	return out, nil
}

// AcknowledgeDead records that an operator reviewed the job's current death
// and will not replay it, so it stops counting toward jobs_dead. The job row
// is untouched and stays replayable; a later death needs its own
// acknowledgement. Reason and operator are mandatory audit fields.
func (q *Queue) AcknowledgeDead(ctx context.Context, id, reason, operatorID string) error {
	uid, err := mustUUID(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" || strings.TrimSpace(operatorID) == "" {
		return errors.New("jobs: acknowledgement needs an audited reason and operator")
	}
	queries := platform.New(q.pool)
	n, err := queries.AcknowledgeDeadJob(ctx, platform.AcknowledgeDeadJobParams{
		ID: uid, Reason: reason, OperatorID: operatorID,
	})
	if err != nil {
		return err
	}
	if n == 1 {
		return nil
	}
	state, err := queries.DeadJobAcknowledgementState(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotDead
	}
	if err != nil {
		return err
	}
	if state.Status == "dead" && state.Acknowledged {
		return ErrAlreadyAcknowledged
	}
	return ErrNotDead
}

// Backlog reports queue depth, the unacknowledged dead-letter count and the
// oldest queued job for backlog alerts (P08-T05), without payload reads.
// Zero oldest with no error means an empty queue.
func (q *Queue) Backlog(ctx context.Context) (queued, dead int64, oldest time.Time, err error) {
	row, err := platform.New(q.pool).JobBacklog(ctx)
	if err != nil {
		return 0, 0, time.Time{}, err
	}
	if row.OldestQueued.Valid {
		oldest = row.OldestQueued.Time
	}
	return row.Queued, row.Dead, oldest, nil
}

// Retrying counts the queued jobs of one kind that already failed minAttempts
// times or more, for alerts on a kind whose retries last for hours. A running,
// finished or dead job does not count.
func (q *Queue) Retrying(ctx context.Context, kind string, minAttempts int32) (int64, error) {
	return platform.New(q.pool).CountRetryingJobs(ctx, platform.CountRetryingJobsParams{Kind: kind, MinAttempts: minAttempts})
}

func mapJob(id pgtype.UUID, kind string, payload []byte, dedupe pgtype.Text, status string, attempts, maxAttempts int32, token int64, worker, lastErr string, created pgtype.Timestamptz) Job {
	return Job{
		ID: idString(id), Kind: kind, Payload: payload,
		DedupeKey: dedupe.String, Status: status,
		Attempts: attempts, MaxAttempts: maxAttempts,
		LeaseToken: token, WorkerID: worker, LastError: lastErr,
		CreatedAt: created.Time,
	}
}

func idString(id pgtype.UUID) string { return uuidString(id) }

// DedupePrefixStats returns aggregate operational state without job payloads.
// Like Enqueue, it can share a caller-owned transaction for a consistent view.
func DedupePrefixStats(ctx context.Context, db platform.DBTX, prefix string) (map[string]int64, error) {
	rows, err := platform.New(db).JobDedupePrefixStats(ctx, prefix)
	if err != nil {
		return nil, err
	}
	stats := map[string]int64{}
	for _, row := range rows {
		stats[row.Status] = row.Total
	}
	return stats, nil
}
