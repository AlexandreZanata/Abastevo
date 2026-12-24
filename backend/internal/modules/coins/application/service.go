package application

import (
	"context"
	"crypto/rand"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// Page and batch bounds.
const (
	MaxPage  = 101
	MaxBatch = 500
)

// Service is the only entry point of the program for other packages.
type Service struct {
	Store Store
	// Enabled is ANPFUEL_COINS_ENABLED (B-BR-COIN-19). Off stops joining,
	// exchanging and new visits; pending visits still finish.
	Enabled bool
	// TermsVersion is the version of the program terms now in force. Joining
	// accepts exactly this one.
	TermsVersion string
	Clock        func() time.Time
	NewID        func() (string, error)
	// Sampled draws the 1-in-10 review sample (B-BR-COIN-10). Nil uses the
	// operating system's random source.
	Sampled func() bool
	// Distance measures from a station pin of any quality to a position, or
	// says that there is no pin. Only Presence needs it.
	Distance func(ctx context.Context, stationID string, latitude, longitude float64) (meters float64, pinned bool, err error)
}

// On reports whether drivers can join, earn and exchange now.
func (s *Service) On() bool {
	return s != nil && s.Enabled && s.Store != nil && domain.ValidTermsVersion(s.TermsVersion)
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) ready() bool { return s != nil && s.Store != nil }

// Wallet reads the owner's state. It works with the program off and before
// the account joined.
func (s *Service) Wallet(ctx context.Context, p Principal) (Wallet, error) {
	if !p.session() {
		return Wallet{}, domain.ErrUnauthorized
	}
	if !s.ready() {
		return Wallet{}, domain.ErrUnavailable
	}
	wallet, err := s.Store.Wallet(ctx, p, s.now(), s.On())
	if err != nil {
		return Wallet{}, err
	}
	wallet.TermsVersion = s.TermsVersion
	return wallet, nil
}

// Ledger reads balance entries newest first, older than the sequence before;
// zero starts with the newest.
func (s *Service) Ledger(ctx context.Context, p Principal, before int64, limit int) ([]LedgerEntry, error) {
	if !p.session() {
		return nil, domain.ErrUnauthorized
	}
	if before < 0 || limit < 1 || limit > MaxPage {
		return nil, domain.ErrInvalid
	}
	if !s.ready() {
		return nil, domain.ErrUnavailable
	}
	return s.Store.LedgerPage(ctx, p, before, limit)
}

// Visits reads visits newest first; the account's data export uses it
// (B-BR-COIN-20).
func (s *Service) Visits(ctx context.Context, p Principal, after VisitCursor, limit int) ([]VisitView, error) {
	if !p.session() {
		return nil, domain.ErrUnauthorized
	}
	if after.At.IsZero() != (after.ID == "") || (after.ID != "" && !domain.ValidID(after.ID)) || limit < 1 || limit > MaxPage {
		return nil, domain.ErrInvalid
	}
	if !s.ready() {
		return nil, domain.ErrUnavailable
	}
	return s.Store.VisitPage(ctx, p, after, limit)
}

// Join puts a signed account in the program (B-BR-COIN-01, -02).
func (s *Service) Join(ctx context.Context, p Principal, installationID, termsVersion string) (Membership, error) {
	if !p.signed() {
		return Membership{}, domain.ErrUnauthorized
	}
	digest := domain.InstallationDigest(installationID)
	if digest == "" || !domain.ValidTermsVersion(termsVersion) {
		return Membership{}, domain.ErrInvalid
	}
	if !s.On() {
		return Membership{}, domain.ErrOff
	}
	if termsVersion != s.TermsVersion {
		return Membership{}, domain.ErrTermsOutdated
	}
	return s.Store.Join(ctx, p, digest, termsVersion, s.now())
}

// Leave stops earning at once and keeps the balance. It works with the
// program off, and repeating it changes nothing.
func (s *Service) Leave(ctx context.Context, p Principal) (Membership, error) {
	if !p.signed() {
		return Membership{}, domain.ErrUnauthorized
	}
	if !s.ready() {
		return Membership{}, domain.ErrUnavailable
	}
	return s.Store.Leave(ctx, p, s.now())
}

// SetGuardian turns the public guardian title on or off (B-BR-COIN-24).
func (s *Service) SetGuardian(ctx context.Context, p Principal, show bool) (Membership, error) {
	if !p.signed() {
		return Membership{}, domain.ErrUnauthorized
	}
	if !s.ready() {
		return Membership{}, domain.ErrUnavailable
	}
	return s.Store.SetGuardian(ctx, p, show, s.now())
}

// Redeem exchanges one offer for Premium time (B-BR-COIN-15, -16).
func (s *Service) Redeem(ctx context.Context, p Principal, operationID, offerID string) (Redemption, error) {
	if !p.signed() {
		return Redemption{}, domain.ErrUnauthorized
	}
	offer, ok := domain.FindOffer(offerID)
	if !ok || !domain.ValidID(operationID) {
		return Redemption{}, domain.ErrInvalid
	}
	if !s.On() {
		return Redemption{}, domain.ErrOff
	}
	return s.Store.Redeem(ctx, p, operationID, offer, s.now())
}

// RecordValidated creates or keeps the visit behind a validated price. It
// runs inside the transaction that validates the price and reports whether a
// visit was created. It does nothing while the program is off or when the
// account had not joined. A failure is contained in a savepoint: the caller's
// transaction stays usable, so the caller chooses between keeping the price
// without a visit and retrying both.
func (s *Service) RecordValidated(ctx context.Context, tx pgx.Tx, observationID string) (bool, error) {
	if !s.On() {
		return false, nil
	}
	return s.RecordPostponed(ctx, tx, observationID)
}

// RecordPostponed is RecordValidated for a price that was validated while the
// program was on and whose first recording failed. Switching the program off
// meanwhile does not take the visit away, as with every visit already made
// (B-BR-COIN-19).
func (s *Service) RecordPostponed(ctx context.Context, tx pgx.Tx, observationID string) (bool, error) {
	if !s.ready() {
		return false, domain.ErrUnavailable
	}
	if tx == nil || !domain.ValidID(observationID) || s.NewID == nil {
		return false, domain.ErrInvalid
	}
	id, err := s.NewID()
	if err != nil || !domain.ValidID(id) {
		return false, domain.ErrUnavailable
	}
	return s.Store.RecordValidated(ctx, tx, observationID, id, s.now())
}

// Decide applies one decision of the team in the caller's transaction, so
// that the audit commits with it (B-BR-COIN-13). It works with the program
// off.
func (s *Service) Decide(ctx context.Context, tx pgx.Tx, d Decision) (DecisionResult, error) {
	if !s.ready() || tx == nil {
		return DecisionResult{}, domain.ErrUnavailable
	}
	switch d.Action {
	case Approve, Reject, Fraud:
	default:
		return DecisionResult{}, domain.ErrInvalid
	}
	if !domain.ValidID(d.VisitID) || d.Reviewer == "" || len(d.Reviewer) > 200 ||
		(d.ReviewerAccountID != "" && !domain.ValidID(d.ReviewerAccountID)) ||
		d.SuspendDays < 0 || d.SuspendDays > MaxSuspensionDays || (d.Action != Fraud && d.SuspendDays != 0) {
		return DecisionResult{}, domain.ErrInvalid
	}
	return s.Store.Decide(ctx, tx, d, s.now())
}

// SetSuspension suspends the earning and exchanging of an account, or lifts
// it, in the caller's transaction. A new suspension replaces the one in force,
// and a lifted one ends now.
func (s *Service) SetSuspension(ctx context.Context, tx pgx.Tx, c SuspensionChange) error {
	if !s.ready() || tx == nil {
		return domain.ErrUnavailable
	}
	if !domain.ValidID(c.AccountID) || (c.ReviewerAccountID != "" && !domain.ValidID(c.ReviewerAccountID)) ||
		c.Days < 0 || c.Days > MaxSuspensionDays || (c.Lift && c.Days != 0) {
		return domain.ErrInvalid
	}
	return s.Store.SetSuspension(ctx, tx, c, s.now())
}

// Settle decides the visits whose ten minutes passed and returns how many.
// It and the other sweeps run with the program off, so that visits already
// made still finish (B-BR-COIN-19).
func (s *Service) Settle(ctx context.Context, batch int) (int, error) {
	if !s.ready() {
		return 0, domain.ErrUnavailable
	}
	if batch < 1 || batch > MaxBatch {
		return 0, domain.ErrInvalid
	}
	sampled := s.Sampled
	if sampled == nil {
		sampled = randomSample
	}
	return s.Store.Settle(ctx, s.now(), batch, sampled)
}

// Release credits or closes pending visits (B-BR-COIN-11, -12).
func (s *Service) Release(ctx context.Context, batch int) (ReleaseResult, error) {
	if !s.ready() {
		return ReleaseResult{}, domain.ErrUnavailable
	}
	if batch < 1 || batch > MaxBatch {
		return ReleaseResult{}, domain.ErrInvalid
	}
	return s.Store.Release(ctx, s.now(), batch)
}

// Forget removes station and receipt from visits older than 90 days
// (B-BR-COIN-20) and returns how many.
func (s *Service) Forget(ctx context.Context, batch int) (int, error) {
	if !s.ready() {
		return 0, domain.ErrUnavailable
	}
	if batch < 1 || batch > MaxBatch {
		return 0, domain.ErrInvalid
	}
	return s.Store.Forget(ctx, s.now(), batch)
}

// randomSample is true once in SampleOneIn draws. Without a random source it
// asks for the review.
func randomSample() bool {
	n, err := rand.Int(rand.Reader, big.NewInt(domain.SampleOneIn))
	return err != nil || n.Sign() == 0
}
