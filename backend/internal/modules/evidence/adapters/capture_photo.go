package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
)

var (
	// ErrPhotoGone means that the photo expired, was deleted or never existed.
	ErrPhotoGone = errors.New("evidence: photo is gone")
	// ErrPhotoUnverified means that the storage did not return the stored photo.
	ErrPhotoUnverified = errors.New("evidence: photo bytes do not match")
)

// FinalObjects reads one sanitized copy by its server-generated key.
type FinalObjects interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// CapturePhotos reads the photo of a receipt for the audited review of the
// team (B-BR-COIN-11). It never extends the life of a photo.
type CapturePhotos struct {
	Pool    *pgxpool.Pool
	Objects FinalObjects
}

// CapturePhoto returns the sanitized JPEG of one receipt after its bytes
// matched the stored SHA-256.
func (p CapturePhotos) CapturePhoto(ctx context.Context, captureID string) ([]byte, error) {
	id, err := mustUUID(captureID)
	if err != nil {
		return nil, ErrPhotoGone
	}
	stored := func() (evidence.CapturePhotoRow, error) {
		row, err := evidence.New(p.Pool).CapturePhoto(ctx, evidence.CapturePhotoParams{
			CaptureID: id, Now: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return row, ErrPhotoGone
		}
		return row, err
	}
	photo, err := stored()
	if err != nil {
		return nil, err
	}
	body, err := p.Objects.Get(ctx, photo.FinalKey)
	if err != nil {
		// The cleanup may have won the race for the bytes.
		if _, gone := stored(); errors.Is(gone, ErrPhotoGone) {
			return nil, ErrPhotoGone
		}
		return nil, err
	}
	if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != photo.SanitizedSha256 {
		return nil, ErrPhotoUnverified
	}
	return body, nil
}
