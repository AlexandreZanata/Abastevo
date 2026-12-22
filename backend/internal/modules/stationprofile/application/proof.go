package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	profiledomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

// Proof is one accepted private proof with its lifecycle state.
type Proof struct {
	ID        string
	ClaimID   string
	SHA256    string
	BytesSize int64
	Format    string
	Kind      string
	Status    string
	ExpiresAt time.Time
}

// ProofStore persists proof metadata.
type ProofStore interface {
	CreateProof(ctx context.Context, id, claimID, declarationID, sha, format, kind, objectKey string, bytesSize int64, expiresAt time.Time) (ProofRow, bool, error)
	ProofByHash(ctx context.Context, claimID, sha string) (ProofRow, error)
	GetProof(ctx context.Context, id string) (ProofRow, error)
	ListExpiredProofs(ctx context.Context, limit int) ([]ProofRow, error)
	MarkProofExpired(ctx context.Context, id string) error
	MarkProofDeleted(ctx context.Context, id string) error
	// LiveProofs counts the documents of one account that still hold bytes.
	LiveProofs(ctx context.Context, accountID string) (int, error)
	SetProofStatus(ctx context.Context, id, status string) error
	BumpAttempts(ctx context.Context, declarationID string) (int64, error)
	ConsumeDeclaration(ctx context.Context, declarationID string) error
	ExpireDeclaration(ctx context.Context, declarationID string) error
}

// ProofRow is the stored proof.
type ProofRow struct {
	ID            string
	ClaimID       string
	DeclarationID string
	SHA256        string
	BytesSize     int64
	Format        string
	Kind          string
	ObjectKey     string
	Status        string
	ExpiresAt     time.Time
}

// ProofBytes stores and deletes immutable proof objects behind
// server-generated keys. Without storage intake refuses (never approval
// fallback). No URLs, credentials or personal data cross this port. Put is
// idempotent: a key is bound to its request and content.
type ProofBytes interface {
	Put(ctx context.Context, key string, body []byte) error
	Delete(ctx context.Context, key string) error
}

var (
	ErrProofStorage = errors.New("stationprofile: proof storage not configured")
	ErrProofClaim   = errors.New("stationprofile: claim is not open for proof")
	ErrProofLimit   = errors.New("stationprofile: too many documents of this account")
)

// ProofPorts isolates proof intake and expiry.
type ProofPorts struct {
	Proofs ProofStore
	Claims ClaimStore
	Clock  func() time.Time
	NewID  func() (string, error)
	Bytes  ProofBytes
}

// objectKeyFor mints the server-side immutable object key: claim and
// content bound, no client input, no guessable sequence.
func objectKeyFor(claimID, sha string) string {
	sum := sha256.Sum256([]byte(claimID + "|" + sha))
	return "claims/" + claimID + "/" + hex.EncodeToString(sum[:]) + ".pdf"
}

// SubmitProof validates, dedups by content hash, records hash-bound metadata
// and stores the bytes under a server-generated key. The row comes first, so
// every stored byte has a row the purge can find, whatever stops this call.
// Identical redelivery stores the same bytes again and returns the existing
// proof (never a second binding); foreign/closed claims, expired
// declarations, oversize/unsafe bytes and missing storage all fail without
// approval fallback.
func SubmitProof(ctx context.Context, ports ProofPorts, accountID, claimID, declarationID, filename, contentType, kind string, body []byte) (Proof, bool, error) {
	if accountID == "" || claimID == "" || declarationID == "" {
		return Proof{}, false, ErrClaimNotFound
	}
	claim, err := ownedOpenClaim(ctx, ports.Claims, accountID, claimID)
	if err != nil {
		return Proof{}, false, err
	}
	declaration, err := ports.Claims.ActiveDeclaration(ctx, claim.ID)
	if err != nil {
		return Proof{}, false, ErrClaimProof
	}
	if declaration.ID != declarationID {
		// Proof binds the single active declaration: stale or foreign
		// versions never accept bytes.
		return Proof{}, false, ErrClaimProof
	}
	if !ports.Clock().Before(declaration.ExpiresAt) {
		return Proof{}, false, ErrClaimProof
	}
	retention := profiledomain.ExpiryForKind(kind)
	if retention <= 0 {
		return Proof{}, false, profiledomain.ErrProofFormat
	}
	if err := profiledomain.ValidateProofBytes(filename, contentType, body); err != nil {
		return Proof{}, false, err
	}
	if ports.Bytes == nil {
		return Proof{}, false, ErrProofStorage
	}
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	key := objectKeyFor(claimID, sha)
	row, err := ports.Proofs.ProofByHash(ctx, claimID, sha)
	created := false
	if errors.Is(err, ErrClaimNotFound) {
		live, liveErr := ports.Proofs.LiveProofs(ctx, accountID)
		if liveErr != nil {
			return Proof{}, false, liveErr
		}
		if live >= profiledomain.MaxLiveProofs {
			return Proof{}, false, ErrProofLimit
		}
		id, idErr := ports.NewID()
		if idErr != nil {
			return Proof{}, false, idErr
		}
		row, created, err = ports.Proofs.CreateProof(ctx, id, claimID, declarationID, sha, "application/pdf", kind, key, int64(len(body)), ports.Clock().Add(retention))
		if err == nil && !created {
			// Another delivery won: the same document converges, a different
			// one needs its own declaration.
			if row, err = ports.Proofs.ProofByHash(ctx, claimID, sha); errors.Is(err, ErrClaimNotFound) {
				err = ErrClaimProof
			}
		}
	}
	if err != nil {
		return Proof{}, false, err
	}
	if row.Status == "expired" {
		// Its bytes are gone and must not return under the same row.
		return Proof{}, false, ErrClaimProof
	}
	if err := ports.Bytes.Put(ctx, key, body); err != nil {
		if created {
			discard(ctx, ports, row)
		}
		return Proof{}, false, err
	}
	// A decision or cancellation that came first keeps its state.
	if _, err := ports.Claims.SetClaimState(ctx, claim.ID, claim.State, "in_review"); err != nil {
		return Proof{}, false, err
	}
	return mapProof(row), created, nil
}

// discard frees the declaration only after the bytes are surely gone: storage
// may keep an object whose answer was lost. Otherwise the row stays, the same
// document can be sent again, and the purge deletes it on time.
func discard(ctx context.Context, ports ProofPorts, row ProofRow) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if ports.Bytes.Delete(ctx, row.ObjectKey) == nil {
		_ = ports.Proofs.MarkProofDeleted(ctx, row.ID)
	}
}

// ownedOpenClaim resolves the owner's open claim for proof binding:
// foreign owners see not-found, terminal records are closed.
func ownedOpenClaim(ctx context.Context, store ClaimStore, accountID, claimID string) (ClaimRow, error) {
	row, err := ownedClaim(ctx, store, accountID, claimID)
	if err != nil {
		return ClaimRow{}, err
	}
	if !profiledomain.ClaimOpen(row.State) {
		return ClaimRow{}, ErrClaimClosed
	}
	return row, nil
}

// PurgeExpired deletes the bytes of due proofs and then marks them expired, so
// a failed deletion is tried again and never holds back the others. Rows stay
// as audit; bytes purge physically. Restore replays this ledger before
// reads/writes (privacy-owned) so expired proof never revives.
func PurgeExpired(ctx context.Context, ports ProofPorts, limit int) (int64, error) {
	if ports.Bytes == nil {
		return 0, ErrProofStorage
	}
	rows, err := ports.Proofs.ListExpiredProofs(ctx, limit)
	if err != nil {
		return 0, err
	}
	var purged int64
	var failed error
	for _, row := range rows {
		err := ports.Bytes.Delete(ctx, row.ObjectKey)
		if err == nil {
			err = ports.Proofs.MarkProofExpired(ctx, row.ID)
		}
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		purged++
	}
	return purged, failed
}

func mapProof(row ProofRow) Proof {
	return Proof{
		ID: row.ID, ClaimID: row.ClaimID, SHA256: row.SHA256,
		BytesSize: row.BytesSize, Format: row.Format, Kind: row.Kind,
		Status: row.Status, ExpiresAt: row.ExpiresAt,
	}
}
