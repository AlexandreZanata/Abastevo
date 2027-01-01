package adapters

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	stationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
)

// ReviewDecisions implements application.DecisionStore in one
// transaction: audited decision + optional narrow grant + claim-state
// transition commit together, so concurrent approvals converge on the
// open-state guard and the active-grant key instead of duplicating
// authority or forking state.
type ReviewDecisions struct {
	Pool *pgxpool.Pool
}

func (d ReviewDecisions) DecideAtomically(ctx context.Context, decision application.DecisionInput, grant *application.GrantInput, newState string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := decideIn(ctx, tx, decision, grant, newState); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// decideIn writes the decision, the optional grant and the new state. It tells
// whether the grant is new: an active one for the same person stays.
func decideIn(ctx context.Context, tx pgx.Tx, decision application.DecisionInput, grant *application.GrantInput, newState string) (created bool, err error) {
	q := stationprofile.New(tx)
	decisionID, err := mustUUID(decision.ID)
	if err != nil {
		return false, err
	}
	claimID, err := mustUUID(decision.ClaimID)
	if err != nil {
		return false, err
	}
	decisionRow, err := q.CreateClaimDecision(ctx, stationprofile.CreateClaimDecisionParams{
		ID: decisionID, ClaimID: claimID,
		Reviewer: decision.Reviewer, Decision: decision.Decision, Reason: decision.Reason,
		PolicyVersion: decision.PolicyVersion, ProofVersion: 0,
		OperatorCnpj: decision.OperatorCNPJ, Scopes: joinScopes(decision.Scopes),
	})
	if err != nil {
		return false, err
	}
	if grant != nil {
		grantID, err := mustUUID(grant.ID)
		if err != nil {
			return false, err
		}
		accountID, err := mustUUID(grant.AccountID)
		if err != nil {
			return false, err
		}
		stationID, err := mustUUID(grant.StationID)
		if err != nil {
			return false, err
		}
		if _, err := q.CreateGrant(ctx, stationprofile.CreateGrantParams{
			ID: grantID, AccountID: accountID, StationID: stationID,
			OperatorCnpj: grant.OperatorCNPJ, Role: grant.Role,
			Scopes: joinScopes(grant.Scopes), Version: 1,
			ClaimID: claimID, DecisionID: decisionRow.ID,
		}); err != nil {
			// ON CONFLICT DO NOTHING returns no rows when the active
			// grant already exists: convergence, not failure. The
			// open-state guard below still arbitrates the winner.
			if !isNoRows(err) {
				return false, err
			}
		} else {
			created = true
		}
	}
	affected, err := q.SetClaimReviewState(ctx, stationprofile.SetClaimReviewStateParams{
		ID: claimID, State: newState,
	})
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, application.ErrVerifyClosed
	}
	return created, nil
}

func joinScopes(scopes []string) string {
	return strings.Join(scopes, ",")
}

func (d ReviewDecisions) ActiveGrant(ctx context.Context, accountID, stationID string) (application.GrantRow, bool, error) {
	accountUID, err := mustUUID(accountID)
	if err != nil {
		return application.GrantRow{}, false, err
	}
	stationUID, err := mustUUID(stationID)
	if err != nil {
		return application.GrantRow{}, false, err
	}
	row, err := stationprofile.New(d.Pool).ActiveGrant(ctx, stationprofile.ActiveGrantParams{
		AccountID: accountUID, StationID: stationUID,
	})
	if err != nil {
		if isNoRows(err) {
			return application.GrantRow{}, false, nil
		}
		return application.GrantRow{}, false, err
	}
	return application.GrantRow{
		ID: uuidString(row.ID), AccountID: uuidString(row.AccountID),
		StationID: uuidString(row.StationID), OperatorCNPJ: row.OperatorCnpj,
		Role: row.Role, Scopes: splitScopes(row.Scopes),
		Status: row.Status, Version: int(row.Version),
	}, true, nil
}

func splitScopes(scopes string) []string {
	if scopes == "" {
		return nil
	}
	return strings.Split(scopes, ",")
}

// HasRepresentation exposes one boolean only. Grant pages are bounded; account
// liveness and the open station come through composition ports, never
// cross-module table reads. A station that the catalog no longer lists has none
// (BR-CLAIM-021).
// A two-second deadline returns unavailable, never guessed representation.
func (d ReviewDecisions) HasRepresentation(ctx context.Context, stationID, operatorCNPJ string, stationOpen application.StationOpen, accountLive func(context.Context, string) (bool, error)) (bool, error) {
	if operatorCNPJ == "" || stationOpen == nil || accountLive == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if open, err := stationOpen(ctx, stationID); err != nil || !open {
		return false, err
	}
	station, err := mustUUID(stationID)
	if err != nil {
		return false, err
	}
	after, _ := mustUUID("00000000-0000-0000-0000-000000000000")
	queries := stationprofile.New(d.Pool)
	for {
		candidates, err := queries.RepresentationCandidates(ctx, stationprofile.RepresentationCandidatesParams{
			StationID: station, OperatorCnpj: operatorCNPJ, AfterID: after,
		})
		if err != nil {
			return false, err
		}
		for _, candidate := range candidates {
			live, err := accountLive(ctx, uuidString(candidate.AccountID))
			if err != nil {
				return false, err
			}
			if live {
				return true, nil
			}
			after = candidate.ID
		}
		if len(candidates) < 50 {
			return false, nil
		}
	}
}
