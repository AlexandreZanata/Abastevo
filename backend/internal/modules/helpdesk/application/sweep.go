package application

import (
	"context"
	"fmt"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

// sweepBatch bounds the rows of one kind that one sweep touches, so that a
// backlog is spread over the following sweeps.
const sweepBatch = 200

// ExpiredUpload is a reservation that nothing used in time.
type ExpiredUpload struct {
	ID    string
	Bytes int64
}

// SweepStore is the retention side of the store.
type SweepStore interface {
	CloseQuiet(ctx context.Context, now time.Time, batch int) (int64, error)
	// RemoveFiles drops the bytes of files that are too old or whose report
	// closed long enough ago; the rows stay and say REMOVED.
	RemoveFiles(ctx context.Context, uploadedBefore, closedBefore time.Time, batch int) (int64, error)
	DeleteReports(ctx context.Context, closedBefore time.Time, batch int) (int64, error)
	ExpireUploads(ctx context.Context, createdBefore time.Time, batch int) ([]ExpiredUpload, error)
	// ReleaseLapsedUploads forgets the parts of reservations that lapsed and
	// answers which to delete.
	ReleaseLapsedUploads(ctx context.Context, now time.Time, batch int) ([]ExpiredUpload, error)
	DeleteExpiredAccess(ctx context.Context, now time.Time) error
	DuePurge(ctx context.Context, now time.Time, batch int) ([]string, error)
	ForgetPurge(ctx context.Context, key string) error
}

// Sweeper applies the retention of B-BR-HELP-06 and -10. Every step is
// idempotent, so a sweep may run again at any point.
type Sweeper struct {
	Store SweepStore
	// Objects is nil while private storage is not configured; the queued
	// keys then wait.
	Objects Objects
	Clock   func() time.Time
}

// Sweep runs every retention step once.
func (s Sweeper) Sweep(ctx context.Context) error {
	now := time.Now()
	if s.Clock != nil {
		now = s.Clock()
	}
	if _, err := s.Store.CloseQuiet(ctx, now, sweepBatch); err != nil {
		return fmt.Errorf("helpdesk: close quiet reports: %w", err)
	}
	if _, err := s.Store.RemoveFiles(ctx, now.Add(-domain.FilesKeptAtMost), now.Add(-domain.FilesKeptAfter), sweepBatch); err != nil {
		return fmt.Errorf("helpdesk: remove old files: %w", err)
	}
	if _, err := s.Store.DeleteReports(ctx, now.Add(-domain.TextKeptAfter), sweepBatch); err != nil {
		return fmt.Errorf("helpdesk: delete old reports: %w", err)
	}
	expired, err := s.Store.ExpireUploads(ctx, now.Add(-domain.UnfinishedExpires), sweepBatch)
	if err != nil {
		return fmt.Errorf("helpdesk: expire uploads: %w", err)
	}
	if s.Objects != nil {
		lapsed, err := s.Store.ReleaseLapsedUploads(ctx, now, sweepBatch)
		if err != nil {
			return fmt.Errorf("helpdesk: release lapsed uploads: %w", err)
		}
		for _, upload := range append(expired, lapsed...) {
			for index := range domain.PartCount(upload.Bytes) {
				// The storage expires leftover parts after a day.
				if s.Objects.DeletePart(ctx, upload.ID, index) != nil {
					break
				}
			}
		}
	}
	if err := s.Store.DeleteExpiredAccess(ctx, now); err != nil {
		return fmt.Errorf("helpdesk: delete expired access: %w", err)
	}
	return s.purge(ctx, now)
}

// purge deletes the queued objects. A key leaves the queue only once its
// object is confirmed gone.
func (s Sweeper) purge(ctx context.Context, now time.Time) error {
	if s.Objects == nil {
		return nil
	}
	keys, err := s.Store.DuePurge(ctx, now, sweepBatch)
	if err != nil {
		return fmt.Errorf("helpdesk: read purge queue: %w", err)
	}
	var failed int
	var first error
	for _, key := range keys {
		if err := s.Objects.Delete(ctx, key); err != nil {
			failed++
			if first == nil {
				first = err
			}
			continue
		}
		if err := s.Store.ForgetPurge(ctx, key); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("helpdesk: %d of %d objects not removed: %w", failed, len(keys), first)
	}
	return nil
}
