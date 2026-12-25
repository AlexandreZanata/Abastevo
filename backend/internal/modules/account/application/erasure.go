package application

import (
	"context"
	"errors"
	"time"
)

var ErrErasurePending = errors.New("account: erasure has remaining scopes")

// ErasureClaim is one session-independent repair unit. One contributor per
// claim bounds expansion even if historical accounts exceed binding limits.
type ErasureClaim struct {
	AccountID, ContributorID, Nonce string
	// RequestedAt is when the account was deleted.
	RequestedAt time.Time
	// ContributorErased records that the claimed contributor is done although
	// another scope keeps the request open.
	ContributorErased bool
}
type ErasureRecoveryStore interface {
	ClaimErasure(context.Context, string, int64) (ErasureClaim, bool, error)
	FinishErasure(context.Context, ErasureClaim, bool, int64) error
}
type ErasureRecovery struct {
	Store            ErasureRecoveryStore
	NewNonce         func() (string, error)
	Now              func() time.Time
	EraseFeedback    func(context.Context, string) error
	EraseContributor func(context.Context, string, string) error
	// ErasePrivate is the account's private data scope. It runs whatever the
	// other scopes answer, and none of them waits for it. Optional.
	ErasePrivate func(context.Context, ErasureClaim) error
}

// Reconcile repairs the oldest request due. One that does not end is postponed
// and the run goes on to the next, so it never takes the turn of another
// account. The run ends with the first request it advances, or with the one
// that was running when its minute passed. Lost hints and dead queue jobs
// cannot lose intent: the recurring scheduler reclaims due requests
// independently.
func (r ErasureRecovery) Reconcile(ctx context.Context) error {
	if r.Store == nil || r.NewNonce == nil || r.Now == nil || r.EraseFeedback == nil || r.EraseContributor == nil {
		return errors.New("account: erasure recovery not configured")
	}
	run, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var unfinished error
	for {
		nonce, err := r.NewNonce()
		if err != nil {
			return joinScopes(unfinished, err)
		}
		claim, found, err := r.Store.ClaimErasure(ctx, nonce, r.Now().Unix())
		if err != nil || !found {
			return joinScopes(unfinished, err)
		}
		erase, finish := r.repair(ctx, claim)
		unfinished = joinScopes(unfinished, joinScopes(erase, finish))
		if erase == nil || finish != nil || run.Err() != nil {
			return unfinished
		}
	}
}

// repair runs the scopes of one claim with a one-minute execution budget, below
// the durable two-minute lease, and acknowledges the result.
func (r ErasureRecovery) repair(ctx context.Context, claim ErasureClaim) (erase, finish error) {
	work, cancel := context.WithTimeout(ctx, time.Minute)
	erase = r.EraseFeedback(work, claim.AccountID)
	if erase == nil && claim.ContributorID != "" {
		erase = r.EraseContributor(work, claim.AccountID, claim.ContributorID)
		claim.ContributorErased = erase == nil
	}
	if r.ErasePrivate != nil {
		erase = joinScopes(erase, r.ErasePrivate(work, claim))
	}
	cancel()
	// A bounded acknowledgement survives cancellation of execution. Lost
	// acknowledgements are harmless: scope execution is idempotent.
	ack, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	return erase, r.Store.FinishErasure(ack, claim, erase == nil, r.Now().Unix())
}

// joinScopes joins two results. ErrErasurePending means only unfinished work,
// so it never travels with a real failure, which a caller must not overlook.
func joinScopes(first, second error) error {
	switch {
	case second == nil:
		return first
	case first == nil || errors.Is(first, ErrErasurePending):
		return second
	case errors.Is(second, ErrErasurePending):
		return first
	}
	return errors.Join(first, second)
}
