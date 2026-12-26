package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
)

var (
	ErrUnauthorized = errors.New("driver proof refused")
	ErrSuperseded   = errors.New("driver photo superseded")
	ErrStorage      = errors.New("driver photo storage unavailable")
	ErrOwnPhoto     = errors.New("driver cannot report the own photo")
	// ErrRemovedByModeration refuses an image moderation already removed
	// from this account.
	ErrRemovedByModeration = errors.New("driver photo removed by moderation")
	// ErrPhotoGone tells the operator that the reported photo is no longer
	// the published one. Nothing was removed.
	ErrPhotoGone = errors.New("the reported driver photo is no longer published: close the case with RESOLVE")
)

// QuotaError refuses a new report or upload until the account regains a slot.
type QuotaError struct{ RetryAfterSeconds int }

func (e *QuotaError) Error() string { return "driver photo quota exceeded" }

// Photos uses private objects with server-generated keys. The signed
// transport and the API both keep storage identifiers out of responses.
type Photos interface {
	Put(context.Context, string, []byte) error
	Get(context.Context, string) ([]byte, error)
	Delete(context.Context, string) error
}

// CaseOpener opens or joins the single open moderation case of a photo in
// the report's own transaction.
type CaseOpener func(ctx context.Context, tx pgx.Tx, photoID, reason string) (caseID string, err error)

type Store struct {
	Pool     *pgxpool.Pool
	Photos   Photos
	OpenCase CaseOpener
	// StrongCompression stores new photos smaller (B-BR-M08).
	StrongCompression bool
}

type Owner struct {
	ID    string
	Guard func(context.Context, pgx.Tx) error
}

func profile(ctx context.Context, q *db.Queries, alias string) (db.DriverStatsRow, error) {
	if !domain.ValidAlias(alias) {
		return db.DriverStatsRow{}, pgx.ErrNoRows
	}
	rows, err := q.DriverStats(ctx, db.DriverStatsParams{PublicAlias: alias, MaxRows: 1})
	if err != nil {
		return db.DriverStatsRow{}, err
	}
	if len(rows) == 0 {
		return db.DriverStatsRow{}, pgx.ErrNoRows
	}
	return rows[0], nil
}

// Recheck the session, contributor binding and current signing key inside
// the transaction, including after the storage transfer.
func (s Store) guarded(ctx context.Context, o Owner, fn func(pgx.Tx, *db.Queries, pgtype.UUID) error) error {
	var id pgtype.UUID
	if id.Scan(o.ID) != nil || o.Guard == nil {
		return ErrUnauthorized
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.LockDriver(ctx, o.ID); err != nil {
			return err
		}
		if err := o.Guard(ctx, tx); err != nil {
			return err
		}
		return fn(tx, q, id)
	})
}

func (s Store) Me(ctx context.Context, o Owner, remove bool) (db.DriverStatsRow, error) {
	var row db.DriverStatsRow
	err := s.guarded(ctx, o, func(_ pgx.Tx, q *db.Queries, id pgtype.UUID) error {
		if remove {
			if err := q.RetireDriverPhotos(ctx, db.RetireDriverPhotosParams{Owner: id, Kind: "all"}); err != nil {
				return err
			}
		}
		alias, err := q.DriverAlias(ctx, id)
		if err != nil {
			return err
		}
		row, err = profile(ctx, q, alias)
		return err
	})
	return row, err
}

// A new upload supersedes an older pending upload, never the published
// one. Removal cancels both. Failures leave an expiring cleanup ticket.
func (s Store) Publish(ctx context.Context, o Owner, raw []byte) (db.DriverStatsRow, error) {
	var row db.DriverStatsRow
	photo, err := application.SanitizeJPEG(raw)
	if err != nil {
		return row, err
	}
	// Moderation remembers the stored bytes of a removed photo, which depend on
	// the switch of that day: both copies of the image are looked up, always.
	small := media.CompactDriverPhoto(photo)
	copies := [][sha256.Size]byte{sha256.Sum256(photo), sha256.Sum256(small)}
	if s.StrongCompression {
		photo = small
	}
	digest := sha256.Sum256(photo)
	var object pgtype.UUID
	err = s.guarded(ctx, o, func(_ pgx.Tx, q *db.Queries, id pgtype.UUID) error {
		if err := q.RetireDriverPhotos(ctx, db.RetireDriverPhotosParams{Owner: id, Kind: "pending"}); err != nil {
			return err
		}
		if err := refuseRemoved(ctx, q, id, copies); err != nil {
			return err
		}
		key, err := q.ReserveDriverPhoto(ctx, db.ReserveDriverPhotoParams{Owner: id, Digest: digest[:]})
		if err != nil {
			return err
		}
		return object.Scan(key)
	})
	if err != nil {
		return row, err
	}

	transfer, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if s.Photos == nil || s.Photos.Put(transfer, object.String(), photo) != nil {
		return row, ErrStorage
	}

	err = s.guarded(ctx, o, func(_ pgx.Tx, q *db.Queries, id pgtype.UUID) error {
		if err := q.RetireDriverPhotos(ctx, db.RetireDriverPhotosParams{Owner: id, Kind: "active"}); err != nil {
			return err
		}
		// Retiring the active photo waited for a removal in flight. Check
		// again, so the same image cannot return during the transfer.
		if err := refuseRemoved(ctx, q, id, copies); err != nil {
			return err
		}
		n, err := q.PublishDriverPhoto(ctx, db.PublishDriverPhotoParams{Owner: id, ObjectID: object})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrSuperseded
		}
		alias, err := q.DriverAlias(ctx, id)
		if err != nil {
			return err
		}
		row, err = profile(ctx, q, alias)
		return err
	})
	return row, err
}

func refuseRemoved(ctx context.Context, q *db.Queries, owner pgtype.UUID, copies [][sha256.Size]byte) error {
	for _, digest := range copies {
		removed, err := q.DriverPhotoWasRemoved(ctx, db.DriverPhotoWasRemovedParams{Owner: owner, Digest: digest[:]})
		if err != nil {
			return err
		}
		if removed {
			return ErrRemovedByModeration
		}
	}
	return nil
}

func (s Store) Photo(ctx context.Context, alias string) ([]byte, error) {
	if !domain.ValidAlias(alias) {
		return nil, pgx.ErrNoRows
	}
	q := db.New(s.Pool)
	p, err := q.PublicDriverPhoto(ctx, alias)
	if err != nil {
		return nil, err
	}
	if s.Photos == nil {
		return nil, ErrStorage
	}
	transfer, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	body, err := s.Photos.Get(transfer, p.ObjectID)
	if err != nil {
		return nil, ErrStorage
	}
	digest := sha256.Sum256(body)
	if !bytes.Equal(digest[:], p.Digest) {
		return nil, ErrStorage
	}
	// Removal, suspension or replacement while GET was in flight wins.
	latest, err := q.PublicDriverPhoto(ctx, alias)
	if err != nil {
		return nil, err
	}
	if latest.ObjectID != p.ObjectID {
		return nil, pgx.ErrNoRows
	}
	return body, nil
}

func (s Store) Sweep(ctx context.Context) error {
	q := db.New(s.Pool)
	keys, err := q.ClaimDriverPhotoCleanup(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, key := range keys {
		var id pgtype.UUID
		if err := id.Scan(key); err != nil {
			return err
		}
		if s.Photos == nil || s.Photos.Delete(ctx, key) != nil {
			failed = ErrStorage
			continue
		}
		if err := q.FinishDriverPhotoCleanup(ctx, id); err != nil {
			return err
		}
	}
	return failed
}
