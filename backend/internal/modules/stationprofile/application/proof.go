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
	// ReceivedAt is when the document first arrived.
	ReceivedAt time.Time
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
	// These three change an open row only and tell how many they changed.
	SetProofStatus(ctx context.Context, id, status string) (int64, error)
	ConsumeDeclaration(ctx context.Context, declarationID string) (int64, error)
	ExpireDeclaration(ctx context.Context, declarationID string) (int64, error)
	// RestoreProof gives a rejected document its declaration back, unless
	// another document has it.
	RestoreProof(ctx context.Context, id string) error
	BumpAttempts(ctx context.Context, declarationID string) (int64, error)
	// NoteReceived audits a stored document once, however often it is confirmed.
	NoteReceived(ctx context.Context, id string) error
	// EraseUnusedChallenges erases the expired challenges that no document used.
	EraseUnusedChallenges(ctx context.Context, limit int) (int64, error)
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
	CreatedAt     time.Time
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
	ErrProofLost    = errors.New("stationprofile: the document was not kept, send it again")
)

// ProofPorts isolates proof intake and expiry.
type ProofPorts struct {
	Proofs ProofStore
	Claims ClaimStore
	Tx     Transactions
	Clock  func() time.Time
	NewID  func() (string, error)
	Bytes  ProofBytes
}

// objectKeyFor mints the server-side immutable object key: bound to the claim,
// the content and one row, so deleting the bytes of one row never takes those
// of another. No client input, no guessable sequence.
func objectKeyFor(claimID, proofID, sha string) string {
	sum := sha256.Sum256([]byte(claimID + "|" + proofID + "|" + sha))
	return "claims/" + claimID + "/" + hex.EncodeToString(sum[:]) + ".pdf"
}

// SubmitProof validates, dedups by content hash, records hash-bound metadata
// and stores the bytes under a server-generated key. The row comes first, so
// every stored byte has a row the purge can find, whatever stops this call.
// The documents of one account stay within their limit however many calls run
// at once. Identical redelivery stores the same bytes again and returns the existing
// proof (never a second binding), and no delivery is confirmed after its bytes
// were deleted; foreign/closed claims, expired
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
	var row ProofRow
	created := false
	err = ports.Tx.LockedAccount(ctx, accountID, func(_ ClaimStore, proofs ProofStore) (err error) {
		if row, err = proofs.ProofByHash(ctx, claimID, sha); !errors.Is(err, ErrClaimNotFound) {
			return err
		}
		live, err := proofs.LiveProofs(ctx, accountID)
		if err != nil {
			return err
		}
		if live >= profiledomain.MaxLiveProofs {
			return ErrProofLimit
		}
		id, err := ports.NewID()
		if err != nil {
			return err
		}
		row, created, err = proofs.CreateProof(ctx, id, claimID, declarationID, sha, "application/pdf", kind, objectKeyFor(claimID, id, sha), int64(len(body)), ports.Clock().Add(retention))
		if err == nil && !created {
			// The declaration already has a document. The same one converges,
			// a different one needs a declaration of its own.
			if row, err = proofs.ProofByHash(ctx, claimID, sha); errors.Is(err, ErrClaimNotFound) {
				err = ErrClaimProof
			}
		}
		return err
	})
	if err != nil {
		return Proof{}, false, err
	}
	if row.Status == "expired" {
		// Its bytes are gone and must not return under the same row.
		return Proof{}, false, ErrClaimProof
	}
	if err := ports.Bytes.Put(ctx, row.ObjectKey, body); err != nil {
		if created {
			discard(ctx, ports, claim, row)
		}
		return Proof{}, false, err
	}
	live, err := confirm(ctx, ports, row)
	if err != nil {
		return Proof{}, false, err
	}
	if !live {
		_ = deleteBytes(ctx, ports, row)
		return Proof{}, false, ErrProofLost
	}
	return mapProof(row), created, nil
}

// confirm ends a delivery whose bytes are stored. A document that is still live
// moves its open request to review; a decision or cancellation that came first
// keeps its state.
func confirm(ctx context.Context, ports ProofPorts, row ProofRow) (live bool, err error) {
	err = ports.Tx.LockedClaim(ctx, row.ClaimID, func(claims ClaimStore, proofs ProofStore, claim ClaimRow) error {
		stored, err := proofs.GetProof(ctx, row.ID)
		if err != nil {
			return err
		}
		live = stored.Status == "received" || stored.Status == "verified"
		if !live {
			return nil
		}
		if err := proofs.NoteReceived(ctx, row.ID); err != nil {
			return err
		}
		if !profiledomain.ClaimOpen(claim.State) {
			return nil
		}
		_, err = claims.SetClaimState(ctx, claim.ID, claim.State, "in_review")
		return err
	})
	return live, err
}

// discard takes a document that storage refused off its declaration, deletes
// what storage may have kept and frees the declaration. A request that changed
// since it was read may hold the confirmation of an identical delivery: then
// everything stays. When the bytes cannot be deleted the row returns, the same
// document can be sent again, and the purge deletes it on time.
func discard(ctx context.Context, ports ProofPorts, seen ClaimRow, row ProofRow) {
	ctx = context.WithoutCancel(ctx)
	inTime := func(work func(context.Context) error) error {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return work(ctx)
	}
	var taken int64
	err := inTime(func(ctx context.Context) error {
		return ports.Tx.LockedClaim(ctx, row.ClaimID, func(_ ClaimStore, proofs ProofStore, claim ClaimRow) (err error) {
			if claim.UpdatedAt.Equal(seen.UpdatedAt) {
				taken, err = proofs.SetProofStatus(ctx, row.ID, "rejected")
			}
			return err
		})
	})
	if err != nil || taken == 0 {
		return
	}
	end := ports.Proofs.MarkProofDeleted
	if deleteBytes(ctx, ports, row) != nil {
		end = ports.Proofs.RestoreProof
	}
	_ = inTime(func(ctx context.Context) error { return end(ctx, row.ID) })
}

// deleteBytes goes on when the sender has left.
func deleteBytes(ctx context.Context, ports ProofPorts, row ProofRow) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return ports.Bytes.Delete(ctx, row.ObjectKey)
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
		Status: row.Status, ExpiresAt: row.ExpiresAt, ReceivedAt: row.CreatedAt,
	}
}
