package adapters

import (
	"context"
	"errors"
	"time"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

const (
	// MaxPendingPhotos caps the stored copies a deployment may allow: the
	// cleanup deletes FinalCleanupBatch copies a minute, so a full store that
	// comes due at once still leaves within CleanupMargin, before 24 h.
	MaxPendingPhotos = application.FinalCleanupBatch * int(application.CleanupMargin/time.Minute)
	// maxPhotosInProgress bounds photos being sent or verified, whatever the
	// number of stored copies: at most 768 MiB of unverified originals.
	maxPhotosInProgress = 256
	// maxContributorPlaces lets one contributor use two UTC days of
	// reservations inside one retention window, and nothing more.
	maxContributorPlaces = 2 * application.MaxReservesPerDay
)

// contributorPlaces is one contributor's share: never more than a quarter of
// the configured places, so a single account cannot close intake.
func (s *Store) contributorPlaces() int64 {
	return int64(min(maxContributorPlaces, max(1, s.maxPendingPhotos/4)))
}

func (s *Store) BeginSweepObservation(ctx context.Context) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := evidence.New(tx)
	if err := q.LockIntakeAdmission(ctx); err != nil {
		return 0, err
	}
	epoch, err := q.BeginSweepObservation(ctx)
	if err != nil {
		return 0, err
	}
	return epoch, tx.Commit(ctx)
}

func (s *Store) FinishSweepObservation(ctx context.Context, epoch int64, healthy bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := evidence.New(tx)
	if err := q.LockIntakeAdmission(ctx); err != nil {
		return err
	}
	n, err := q.FinishSweepObservation(ctx, evidence.FinishSweepObservationParams{Epoch: epoch, Healthy: healthy})
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.ErrBadTransition
	}
	return tx.Commit(ctx)
}

// CheckIntake precedes quota use: it observes cleanup health only. Places are
// checked when a session is reserved and taken when its bytes start to arrive.
func (s *Store) CheckIntake(ctx context.Context) error {
	if !s.intakeOpen() {
		return application.ErrEnforcementUnhealthy
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := evidence.New(tx)
	if err := q.LockIntakeAdmission(ctx); err != nil {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	if err := s.requireCleanupHealth(ctx, q); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	return nil
}

func (s *Store) intakeOpen() bool {
	return s.intakeConfigured && s.maxPendingPhotos >= 1 && s.maxPendingPhotos <= MaxPendingPhotos
}

// requireIntake runs inside the caller's admission transaction/global lock.
// newCopies is 1 when the caller may add a stored copy and 0 when its session
// already counts as one.
func (s *Store) requireIntake(ctx context.Context, q *evidence.Queries, newCopies int64) error {
	if err := s.requireCleanupHealth(ctx, q); err != nil {
		return err
	}
	stored, err := q.CountPendingPhotoSessions(ctx, int32(s.maxPendingPhotos+1))
	if err != nil || stored+newCopies > int64(s.maxPendingPhotos) {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	working, err := q.CountPhotosInProgress(ctx, int32(s.maxInProgress+1))
	if err != nil || working+1 > int64(s.maxInProgress) {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	return nil
}

// requireCleanupHealth closes intake when the last pass failed, is missing or
// left a copy past its cleanup time plus application.IntakeGrace.
func (s *Store) requireCleanupHealth(ctx context.Context, q *evidence.Queries) error {
	if !s.intakeOpen() {
		return application.ErrEnforcementUnhealthy
	}
	healthy, err := q.IntakeObservationHealthy(ctx)
	if err != nil || !healthy.Valid || !healthy.Bool {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	now := time.Now()
	remaining := application.CleanupMargin - application.IntakeGrace
	cutoff := pgTime(now.Add(remaining - application.CopyRetention))
	originals, err := q.OverdueOriginals(ctx, evidence.OverdueOriginalsParams{Cutoff: cutoff, Batch: 1})
	if err != nil || len(originals) != 0 {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	finals, err := q.OverdueFinals(ctx, evidence.OverdueFinalsParams{Cutoff: cutoff, Batch: 1})
	if err != nil || len(finals) != 0 {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	unconfirmed, err := q.OverdueUnconfirmedFinalOutputs(ctx, evidence.OverdueUnconfirmedFinalOutputsParams{Deadline: pgTime(now.Add(remaining)), Batch: 1})
	if err != nil || len(unconfirmed) != 0 {
		return errors.Join(application.ErrEnforcementUnhealthy, err)
	}
	return nil
}
