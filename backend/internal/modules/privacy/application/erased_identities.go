package application

import (
	"context"
	"time"
)

// ErasedIdentitiesPage bounds the identities of one step.
const ErasedIdentitiesPage = 100

// ErasedIdentity is an identity whose erasure is complete, and since when.
type ErasedIdentity struct {
	ContributorID string
	ErasedAt      time.Time
}

// ErasedIdentityPorts wires the end of the history of erased identities.
type ErasedIdentityPorts struct {
	// RuleSince is when the rule started: an erasure that ended before it is
	// left as it is.
	RuleSince time.Time
	// List pages, by identity, the erasures that ended since the rule and
	// before the cutoff.
	List func(ctx context.Context, ruleSince, before time.Time, after string, limit int) ([]ErasedIdentity, error)
	// Forget removes which account used each identity and answers those it
	// settled. One that an open deletion still needs is not among them.
	Forget func(ctx context.Context, contributorIDs []string, before time.Time) (settled []string, removed int64, err error)
	// Unlink takes the identity out of its deletion receipts.
	Unlink func(ctx context.Context, contributorIDs []string, before time.Time) (int64, error)
}

// ForgetErasedIdentities ends, one backup horizon after the erasure of an
// identity, what still tells which account used it. The history of an identity
// in use stays whatever its age: it keeps the prices of one holder out of the
// document of the next (B-BR-EXP-08). The receipts are what lists the
// identities, so they are unlinked last and an interrupted run starts again.
func ForgetErasedIdentities(ctx context.Context, p ErasedIdentityPorts, now time.Time) (CategoryReport, error) {
	var report CategoryReport
	before, after := now.Add(-LedgerHorizon), ""
	for {
		page, err := p.List(ctx, p.RuleSince, before, after, ErasedIdentitiesPage)
		if err != nil || len(page) == 0 {
			return report, err
		}
		ids := make([]string, len(page))
		for i, identity := range page {
			ids[i] = identity.ContributorID
			if report.OldestOverdue.IsZero() || identity.ErasedAt.Before(report.OldestOverdue) {
				report.OldestOverdue = identity.ErasedAt
			}
		}
		settled, removed, err := p.Forget(ctx, ids, before)
		report.Purged += removed
		if err != nil {
			return report, err
		}
		if len(settled) > 0 {
			unlinked, err := p.Unlink(ctx, settled, before)
			report.Purged += unlinked
			if err != nil {
				return report, err
			}
		}
		after = ids[len(ids)-1]
	}
}
