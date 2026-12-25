package application

import "context"

// Transactions runs work in one transaction, over stores that belong to it.
// Nothing stays when work returns an error. A transaction holds a connection:
// work reads and writes only through these stores and waits for nothing else.
type Transactions interface {
	// LockedClaim gives work the claim as it is now. Until work ends, no other
	// LockedClaim, decision or state change of the same claim goes on.
	LockedClaim(ctx context.Context, claimID string, work func(claims ClaimStore, proofs ProofStore, claim ClaimRow) error) error
	// LockedAccount keeps a count of one account and the row that it allows
	// together: until work ends, no other LockedAccount of the account goes on.
	LockedAccount(ctx context.Context, accountID string, work func(claims ClaimStore, proofs ProofStore) error) error
}
