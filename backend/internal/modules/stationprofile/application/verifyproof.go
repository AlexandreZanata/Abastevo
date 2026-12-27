package application

import (
	"context"
	"crypto/x509"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/verify"
)

// VerifyPorts isolates proof verification: trust roots, revocation
// knowledge, object bytes and certificate extraction all arrive as
// ports. Missing trust material resolves indeterminate (retry
// allowed), never approval. External validation never holds a DB
// lock: bytes and chains resolve before any state write.
type VerifyPorts struct {
	Proofs  ProofStore
	Claims  ClaimStore
	Tx      Transactions
	Bytes   ProofBytesReader
	Roots   func() (*x509.CertPool, error)
	Revoker verify.RevocationSource
	Clock   func() time.Time
	Certs   func(ctx context.Context, proofID string) ([][]byte, error)
}

// ProofBytesReader fetches immutable proof objects by server key.
type ProofBytesReader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

var ErrVerifyProofClosed = errors.New("stationprofile: proof is no longer verifiable")

// VerifyProof evaluates one received proof against its active
// declaration: exact content binding, chain building, validity and
// revocation. Terminal results (valid/invalid) consume the declaration
// and stamp the proof together; indeterminate bumps attempts without
// consuming, and the last attempt of the frozen cap expires the declaration.
// Attempts never reset: replays cannot manufacture fresh tries. A request,
// declaration or proof that closed meanwhile keeps its state.
func VerifyProof(ctx context.Context, ports VerifyPorts, proofID string) (verify.Result, error) {
	proof, err := ports.Proofs.GetProof(ctx, proofID)
	if err != nil {
		return verify.Result{}, err
	}
	if proof.Status != "received" {
		return verify.Result{}, ErrVerifyProofClosed
	}
	claim, err := ports.Claims.Claim(ctx, proof.ClaimID)
	if err != nil {
		return verify.Result{}, err
	}
	if !domain.ClaimOpen(claim.State) {
		return verify.Result{}, ErrVerifyProofClosed
	}
	declaration, err := ports.Claims.GetDeclaration(ctx, proof.DeclarationID)
	if err != nil {
		return verify.Result{}, ErrVerifyProofClosed
	}
	if declaration.State != "active" || declaration.ClaimID != claim.ID {
		return verify.Result{}, ErrVerifyProofClosed
	}
	if ports.Clock().After(declaration.ExpiresAt) {
		return settle(ctx, ports, proof, verify.Result{Outcome: verify.OutcomeInvalid, Reason: "declaration expired"}, ProofStore.ExpireDeclaration, "rejected")
	}
	doc, err := ports.Bytes.Get(ctx, proof.ObjectKey)
	if err != nil {
		return verify.Result{}, err
	}
	certs, err := ports.Certs(ctx, proof.ID)
	if err != nil {
		return verify.Result{}, err
	}
	roots, err := ports.Roots()
	if err != nil || roots == nil {
		return bumpIndeterminate(ctx, ports, proof, declaration, "trust roots unavailable")
	}
	result := verify.Verify(verify.Input{
		Doc: doc, Declaration: declaration.Declaration,
		ExpectedDigest: declaration.ExpectedDigest, CertPEMs: certs,
		Roots: roots, At: ports.Clock(), Revocation: ports.Revoker,
	})
	switch result.Outcome {
	case verify.OutcomeValid:
		return settle(ctx, ports, proof, result, ProofStore.ConsumeDeclaration, "verified")
	case verify.OutcomeInvalid:
		return settle(ctx, ports, proof, result, ProofStore.ConsumeDeclaration, "rejected")
	default:
		return bumpIndeterminate(ctx, ports, proof, declaration, result.Reason)
	}
}

// whileOpen runs work in one transaction that holds the open request of a proof.
func whileOpen(ctx context.Context, ports VerifyPorts, proof ProofRow, work func(ProofStore) error) error {
	return ports.Tx.LockedClaim(ctx, proof.ClaimID, func(_ ClaimStore, proofs ProofStore, claim ClaimRow) error {
		if !domain.ClaimOpen(claim.State) {
			return ErrVerifyProofClosed
		}
		return work(proofs)
	})
}

// endDeclaration is how a declaration stops being active.
type endDeclaration func(ProofStore, context.Context, string) (int64, error)

func settle(ctx context.Context, ports VerifyPorts, proof ProofRow, result verify.Result, end endDeclaration, status string) (verify.Result, error) {
	err := whileOpen(ctx, ports, proof, func(proofs ProofStore) error { return stamp(ctx, proofs, proof, end, status) })
	if err != nil {
		return verify.Result{}, err
	}
	return result, nil
}

// stamp ends the declaration and marks its proof, or fails when either has
// closed.
func stamp(ctx context.Context, proofs ProofStore, proof ProofRow, end endDeclaration, status string) error {
	ended, err := end(proofs, ctx, proof.DeclarationID)
	if err != nil {
		return err
	}
	marked, err := proofs.SetProofStatus(ctx, proof.ID, status)
	if err != nil {
		return err
	}
	if ended == 0 || marked == 0 {
		return ErrVerifyProofClosed
	}
	return nil
}

func bumpIndeterminate(ctx context.Context, ports VerifyPorts, proof ProofRow, declaration DeclarationRow, reason string) (verify.Result, error) {
	result := verify.Result{Outcome: verify.OutcomeIndeterminate, Reason: reason}
	err := whileOpen(ctx, ports, proof, func(proofs ProofStore) error {
		attempts, err := proofs.BumpAttempts(ctx, declaration.ID)
		if err != nil || attempts < int64(domain.MaxProofAttempts) {
			return err
		}
		result = verify.Result{Outcome: verify.OutcomeInvalid, Reason: "attempt budget exhausted"}
		return stamp(ctx, proofs, proof, ProofStore.ExpireDeclaration, "rejected")
	})
	if err != nil {
		return verify.Result{}, err
	}
	return result, nil
}
