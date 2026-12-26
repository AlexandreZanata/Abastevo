package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
)

// CommunityEvidence is the read-only view consumed by community
// validation (B-BR-010): readiness plus owner, never bytes, keys or URLs.
// Ready says that the bytes can still be used; Validated says that the photo
// was validated, which stays true after retention deletes the bytes and ends
// when its owner is erased.
type CommunityEvidence struct {
	Found          bool
	Ready          bool
	Validated      bool
	OwnerRef       string
	SessionID      string
	PhotoCaptureID string
	ExpiresAt      time.Time
}

// ForCommunity resolves one evidence object for community validation.
// Missing objects report Found=false with no error: the observation waits
// for READY or the 24 h evidence deadline instead of failing. Present
// objects are READY facts by construction (rows appear only in the READY
// transaction), so Ready mirrors Found.
func (s *Store) ForCommunity(ctx context.Context, objectID string) (CommunityEvidence, error) {
	uid, err := mustUUID(objectID)
	if err != nil {
		return CommunityEvidence{}, err
	}
	row, err := evidence.New(s.pool).GetObject(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CommunityEvidence{}, nil
		}
		return CommunityEvidence{}, err
	}
	// Present objects are READY facts by construction; once the
	// sanitized bytes leave storage the fact reads unavailable while
	// its duplicate-signal hashes survive to their bound.
	return CommunityEvidence{
		Found: true, Ready: row.Status == "READY" && !row.FinalDeletedAt.Valid && time.Now().Before(row.ExpiresAt.Time),
		Validated: row.Status == "READY",
		OwnerRef:  row.ContributorRef, SessionID: uuidString(row.SessionID),
		PhotoCaptureID: uuidString(row.PhotoCaptureID), ExpiresAt: row.ExpiresAt.Time,
	}, nil
}

// TryBindObject claims one object for one observation with
// set-if-unbound-or-same semantics: idempotent replay converges, binding
// to a different observation conflicts (no duplicate binding), foreign
// owners and missing objects refuse. Community validation calls this only
// after its own readiness and ownership checks pass; the claim repeats them,
// and a photo that is no longer available stays unbound for the retry to
// reject.
func (s *Store) TryBindObject(ctx context.Context, objectID, observationID, contributorRef string) error {
	uid, err := mustUUID(objectID)
	if err != nil {
		return err
	}
	if _, err := mustUUID(observationID); err != nil {
		return err
	}
	q := evidence.New(s.pool)
	row, err := q.GetObject(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownObject
		}
		return err
	}
	if row.ContributorRef != contributorRef {
		return ErrNotOwner
	}
	if row.BoundCaptureID.Valid || row.PhotoCaptureID.Valid {
		return ErrAlreadyBound
	}
	if row.BoundObservationID.Valid {
		if uuidString(row.BoundObservationID) == observationID {
			return nil
		}
		return ErrAlreadyBound
	}
	obsUUID, err := mustUUID(observationID)
	if err != nil {
		return err
	}
	n, err := q.ClaimObjectBinding(ctx, evidence.ClaimObjectBindingParams{
		ID: uid, ObservationID: obsUUID, ContributorRef: contributorRef, NowAt: pgTime(time.Now()),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return s.convergeBind(ctx, uid, observationID)
	}
	return nil
}

// convergeBind replays a lost bind race with the same set-if-unbound-or-
// same rules instead of forking the claim.
func (s *Store) convergeBind(ctx context.Context, uid pgtype.UUID, observationID string) error {
	row, err := evidence.New(s.pool).GetObject(ctx, uid)
	if err != nil {
		return err
	}
	if !row.BoundObservationID.Valid {
		return errors.New("adapters: photo no longer available to bind")
	}
	if uuidString(row.BoundObservationID) == observationID {
		return nil
	}
	return ErrAlreadyBound
}

// TryBindPhotoObject converges all rows of one proven capture on one object.
// No legacy or foreign object can enter this lane; READY never renews expiry.
func (s *Store) TryBindPhotoObject(ctx context.Context, objectID, captureID, owner string, now time.Time) error {
	id, err := mustUUID(objectID)
	if err != nil {
		return ErrUnknownObject
	}
	capture, err := mustUUID(captureID)
	if err != nil {
		return ErrAlreadyBound
	}
	n, err := evidence.New(s.pool).ClaimPhotoObjectBinding(ctx, evidence.ClaimPhotoObjectBindingParams{
		ID: id, CaptureID: capture, ContributorRef: owner, NowAt: pgTime(now),
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrAlreadyBound
	}
	return nil
}
