package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
)

// Receipt acknowledges a report. Replayed marks the first report of the same
// reporter and photo.
type Receipt struct {
	ID        string
	Reason    string
	CreatedAt time.Time
	Replayed  bool
}

// Report files one report of the photo the alias shows now and opens or joins
// its moderation case in the same transaction (B-BR-DRIVER-PHOTO-02).
func (s Store) Report(ctx context.Context, reporter Owner, alias, reason string) (Receipt, error) {
	var receipt Receipt
	if !domain.ValidAlias(alias) {
		return receipt, pgx.ErrNoRows
	}
	if s.OpenCase == nil {
		return receipt, errors.New("driver photo case opener unconfigured")
	}
	err := s.guarded(ctx, reporter, func(tx pgx.Tx, q *db.Queries, id pgtype.UUID) error {
		shown, err := q.PublicDriverPhoto(ctx, alias)
		if err != nil {
			return err
		}
		var photo pgtype.UUID
		if err := photo.Scan(shown.ObjectID); err != nil {
			return err
		}
		// Hold the photo until commit: a case never opens for an image that
		// was replaced or removed meanwhile.
		published, err := q.LockPublishedDriverPhoto(ctx, photo)
		if err != nil {
			return err
		}
		if published.AccountID == id {
			return ErrOwnPhoto
		}
		first, err := q.DriverPhotoReport(ctx, db.DriverPhotoReportParams{Reporter: id, PhotoID: photo})
		if err == nil {
			receipt = Receipt{ID: first.ReportID, Reason: first.Reason, CreatedAt: first.CreatedAt.Time, Replayed: true}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		now := time.Now().UTC()
		recent, err := q.RecentDriverPhotoReports(ctx, db.RecentDriverPhotoReportsParams{Reporter: id, Since: stamp(now.Add(-domain.ReportQuotaWindow))})
		if err != nil {
			return err
		}
		if wait := domain.ReportRetryAfter(int(recent.Reports), recent.Oldest.Time, now); wait > 0 {
			return &QuotaError{RetryAfterSeconds: wait}
		}
		opened, err := s.OpenCase(ctx, tx, shown.ObjectID, reason)
		if err != nil {
			return err
		}
		var caseID pgtype.UUID
		if err := caseID.Scan(opened); err != nil {
			return err
		}
		receipt = Receipt{Reason: reason, CreatedAt: now.Truncate(time.Second)}
		receipt.ID, err = q.InsertDriverPhotoReport(ctx, db.InsertDriverPhotoReportParams{
			Reporter: id, PhotoID: photo, Reason: reason, ModerationCaseID: caseID, CreatedAt: stamp(receipt.CreatedAt),
		})
		return err
	})
	if err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

// RemoveReportedTx joins the audited moderation action. It unpublishes only
// the reported photo and remembers its digest for this account
// (B-BR-DRIVER-PHOTO-03). Sweep deletes the private object afterwards.
func (s Store) RemoveReportedTx(ctx context.Context, tx pgx.Tx, photoID string) error {
	var photo pgtype.UUID
	if err := photo.Scan(photoID); err != nil {
		return err
	}
	q := db.New(tx)
	published, err := q.LockPublishedDriverPhoto(ctx, photo)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPhotoGone
	}
	if err != nil {
		return err
	}
	if err := q.RecordDriverPhotoRemoval(ctx, db.RecordDriverPhotoRemovalParams{Owner: published.AccountID, Digest: published.Digest}); err != nil {
		return err
	}
	// The lock proves this account's only active photo is the reported one.
	return q.RetireDriverPhotos(ctx, db.RetireDriverPhotosParams{Owner: published.AccountID, Kind: "active"})
}

// PublishedAlias finds where an operator can see a reported photo. It
// returns an empty alias when that photo is no longer public.
func (s Store) PublishedAlias(ctx context.Context, photoID string) (string, error) {
	var photo pgtype.UUID
	if err := photo.Scan(photoID); err != nil {
		return "", err
	}
	alias, err := db.New(s.Pool).PublishedDriverPhotoAlias(ctx, photo)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return alias, err
}

func stamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
