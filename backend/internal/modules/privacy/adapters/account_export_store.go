package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
)

// AccountExportStore persists account exports and their parts. Every write
// locks the account first, so deletion either waits for it or refuses it.
type AccountExportStore struct{ Pool *pgxpool.Pool }

const accountExportColumns = `id::text, account_id::text, status, COALESCE(attempt::text, ''), sha256, size_bytes, chunk_count,
	requested_at, ready_at, expires_at`

func scanAccountExport(row pgx.Row) (domain.AccountExport, error) {
	var e domain.AccountExport
	var ready, expires *time.Time
	err := row.Scan(&e.ID, &e.AccountID, &e.Status, &e.Attempt, &e.SHA256, &e.SizeBytes, &e.Chunks, &e.RequestedAt, &ready, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AccountExport{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.AccountExport{}, err
	}
	if ready != nil {
		e.ReadyAt = *ready
	}
	if expires != nil {
		e.ExpiresAt = *expires
	}
	return e, nil
}

// lockActive takes the account row for the transaction. A missing or inactive
// account accepts no export bytes.
func lockActive(ctx context.Context, tx pgx.Tx, accountID, strength string) error {
	var active bool
	err := tx.QueryRow(ctx, `SELECT status = 'active' FROM accounts WHERE id = $1 `+strength, accountID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !active {
		return domain.ErrExportGone
	}
	return err
}

// Create implements the request step (EXP-02, EXP-03) in one transaction.
func (s AccountExportStore) Create(ctx context.Context, r domain.AccountExport, now time.Time, enqueue func(context.Context, pgx.Tx) error) (domain.AccountExport, bool, error) {
	replayed := false
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockActive(ctx, tx, r.AccountID, "FOR NO KEY UPDATE"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `WITH stale AS (
				UPDATE account_export_requests SET status = 'FAILED'
				WHERE account_id = $1 AND status = 'REQUESTED' AND requested_at <= $2 RETURNING id)
			DELETE FROM account_export_chunks WHERE request_id IN (SELECT id FROM stale)`,
			r.AccountID, now.Add(-domain.AccountExportStale)); err != nil {
			return err
		}
		open, err := scanAccountExport(tx.QueryRow(ctx, `SELECT `+accountExportColumns+`
			FROM account_export_requests WHERE account_id = $1 AND status = 'REQUESTED'`, r.AccountID))
		if err == nil {
			r, replayed = open, true
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		var count int
		var oldest *time.Time
		if err := tx.QueryRow(ctx, `SELECT count(*), min(requested_at) FROM account_export_requests
			WHERE account_id = $1 AND requested_at > $2 AND (status <> 'FAILED' OR expires_at IS NOT NULL)`, r.AccountID, now.Add(-domain.AccountExportWindow)).Scan(&count, &oldest); err != nil {
			return err
		}
		if count >= domain.AccountExportDailyLimit {
			return domain.ExportLimitError{RetryAfter: oldest.Add(domain.AccountExportWindow).Sub(now)}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO account_export_requests (id, account_id, status, requested_at)
			VALUES ($1, $2, 'REQUESTED', $3)`, r.ID, r.AccountID, r.RequestedAt); err != nil {
			return err
		}
		return enqueue(ctx, tx)
	})
	if err != nil {
		return domain.AccountExport{}, false, err
	}
	return r, replayed, nil
}

// Load is the worker read by job identity; owner traffic uses Find.
func (s AccountExportStore) Load(ctx context.Context, id string) (domain.AccountExport, error) {
	return scanAccountExport(s.Pool.QueryRow(ctx, `SELECT `+accountExportColumns+` FROM account_export_requests WHERE id = $1`, id))
}

// Find reads one export of an owner, "" meaning the latest.
func (s AccountExportStore) Find(ctx context.Context, accountID, id string) (domain.AccountExport, error) {
	return scanAccountExport(s.Pool.QueryRow(ctx, `SELECT `+accountExportColumns+` FROM account_export_requests
		WHERE account_id = $1 AND ($2 = '' OR id::text = $2) ORDER BY requested_at DESC, id DESC LIMIT 1`, accountID, id))
}

// whileOpen runs one write while the account is active and the request open.
func (s AccountExportStore) whileOpen(ctx context.Context, r domain.AccountExport, write func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := lockActive(ctx, tx, r.AccountID, "FOR SHARE"); err != nil {
			return err
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM account_export_requests WHERE id = $1 AND account_id = $2 FOR NO KEY UPDATE`, r.ID, r.AccountID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && status != domain.StatusRequested {
			return domain.ErrExportGone
		}
		if err != nil {
			return err
		}
		return write(tx)
	})
}

// Append stores one part of one delivery.
func (s AccountExportStore) Append(ctx context.Context, r domain.AccountExport, attempt string, seq int, body []byte) error {
	return s.whileOpen(ctx, r, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO account_export_chunks (request_id, attempt, seq, body) VALUES ($1, $2, $3, $4)`, r.ID, attempt, seq, body)
		return err
	})
}

// Finish publishes the parts of r.Attempt and removes every other part of the
// account, so at most one document per account is stored.
func (s AccountExportStore) Finish(ctx context.Context, r domain.AccountExport) error {
	return s.whileOpen(ctx, r, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE account_export_requests SET status = 'READY', attempt = $2, sha256 = $3,
			size_bytes = $4, chunk_count = $5, ready_at = $6, expires_at = $7 WHERE id = $1`,
			r.ID, r.Attempt, r.SHA256, r.SizeBytes, r.Chunks, r.ReadyAt, r.ExpiresAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM account_export_chunks WHERE request_id = $1 AND attempt <> $2`, r.ID, r.Attempt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `WITH older AS (
				UPDATE account_export_requests SET chunk_count = 0 WHERE account_id = $1 AND id <> $2 AND chunk_count > 0 RETURNING id)
			DELETE FROM account_export_chunks WHERE request_id IN (SELECT id FROM older)`, r.AccountID, r.ID)
		return err
	})
}

// Discard drops the parts of a delivery that did not publish them.
func (s AccountExportStore) Discard(ctx context.Context, id, attempt string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM account_export_chunks c WHERE c.request_id = $1 AND c.attempt = $2
		AND NOT EXISTS (SELECT 1 FROM account_export_requests r WHERE r.id = c.request_id AND r.attempt = c.attempt)`, id, attempt)
	return err
}

// Chunk reads one published part for its owner.
func (s AccountExportStore) Chunk(ctx context.Context, r domain.AccountExport, seq int) ([]byte, error) {
	var body []byte
	err := s.Pool.QueryRow(ctx, `SELECT c.body FROM account_export_chunks c
		JOIN account_export_requests q ON q.id = c.request_id AND q.attempt = c.attempt
		WHERE q.id = $1 AND q.account_id = $2 AND c.seq = $3`, r.ID, r.AccountID, seq).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrExpired
	}
	return body, err
}

// PurgeAccountExports is the daily retention (EXP-05): abandoned builds fail,
// expired bytes go and old request rows are removed. It reports the oldest
// expiry found with bytes still stored.
func (s AccountExportStore) PurgeAccountExports(ctx context.Context, now time.Time, batch int32) (purged int64, oldest time.Time, err error) {
	var found *time.Time
	if err := s.Pool.QueryRow(ctx, `SELECT min(expires_at) FROM account_export_requests
		WHERE status = 'READY' AND chunk_count > 0 AND expires_at <= $1`, now).Scan(&found); err != nil {
		return 0, time.Time{}, err
	}
	if found != nil {
		oldest = *found
	}
	steps := []struct {
		query  string
		cutoff time.Time
	}{
		{`WITH due AS (SELECT id FROM account_export_requests WHERE status = 'REQUESTED' AND requested_at <= $1 LIMIT $2 FOR UPDATE SKIP LOCKED),
			failed AS (UPDATE account_export_requests SET status = 'FAILED' WHERE id IN (SELECT id FROM due) RETURNING id),
			gone AS (DELETE FROM account_export_chunks WHERE request_id IN (SELECT id FROM failed))
			SELECT count(*) FROM failed`, now.Add(-domain.AccountExportStale)},
		{`WITH due AS (SELECT id FROM account_export_requests WHERE status = 'READY' AND chunk_count > 0 AND expires_at <= $1 LIMIT $2 FOR UPDATE SKIP LOCKED),
			emptied AS (UPDATE account_export_requests SET chunk_count = 0 WHERE id IN (SELECT id FROM due) RETURNING id),
			gone AS (DELETE FROM account_export_chunks WHERE request_id IN (SELECT id FROM emptied))
			SELECT count(*) FROM emptied`, now},
		{`WITH due AS (SELECT id FROM account_export_requests WHERE requested_at <= $1 LIMIT $2 FOR UPDATE SKIP LOCKED),
			gone AS (DELETE FROM account_export_requests WHERE id IN (SELECT id FROM due) RETURNING id)
			SELECT count(*) FROM gone`, now.Add(-domain.AccountExportRowTTL)},
	}
	for _, step := range steps {
		for {
			var n int64
			if err := s.Pool.QueryRow(ctx, step.query, step.cutoff, batch).Scan(&n); err != nil {
				return purged, oldest, err
			}
			purged += n
			if n < int64(batch) {
				break
			}
		}
	}
	return purged, oldest, nil
}
