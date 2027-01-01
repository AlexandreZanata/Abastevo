package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	stationprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
)

// Backoffice decides requests and representations inside the caller's audited
// transaction (B-BR-BO-33..36). Facts of other modules arrive through ports
// that read with the same transaction.
type Backoffice struct {
	Tx            pgx.Tx
	NewID         func() (string, error)
	AccountActive func(ctx context.Context, accountID string) (bool, error)
	Registered    func(ctx context.Context, stationID string) (string, error)
}

// Review is one decision of a person.
type Review struct {
	ClaimID, Reviewer, ReviewerAccount, Decision, Reason string
	Checks                                               domain.ReviewChecks
	// Seen is the snapshot that the reviewer read (BR-CLAIM-015).
	Seen string
}

// Reviewed is what changed.
type Reviewed struct {
	Before, After, GrantID, StationID, CNPJ string
}

// Decide locks the account and the request, checks the live facts and records
// the decision.
// The owner's cancellation takes the same row, so only one of the two wins.
func (b Backoffice) Decide(ctx context.Context, in Review) (Reviewed, error) {
	q := stationprofile.New(b.Tx)
	id, err := mustUUID(in.ClaimID)
	if err != nil {
		return Reviewed{}, application.ErrClaimNotFound
	}
	account, err := q.ClaimAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Reviewed{}, application.ErrClaimNotFound
	}
	if err != nil {
		return Reviewed{}, err
	}
	active, err := b.AccountActive(ctx, uuidString(account))
	if err != nil {
		return Reviewed{}, err
	}
	row, err := q.LockClaim(ctx, id)
	if err != nil {
		return Reviewed{}, err
	}
	claim := mapClaimRow(row)
	facts := domain.ReviewFacts{State: claim.State, RequestedCNPJ: claim.OperatorCNPJ, AccountActive: active,
		OwnRequest: in.ReviewerAccount != "" && in.ReviewerAccount == claim.AccountID}
	if facts.RegisteredCNPJ, err = b.Registered(ctx, claim.StationID); err != nil {
		return Reviewed{}, err
	}
	usable, err := q.UsableProofs(ctx, id)
	if err != nil {
		return Reviewed{}, err
	}
	facts.UsableDocuments = len(usable)
	if err := domain.CheckReview(in.Decision, in.Checks, facts); err != nil {
		return Reviewed{}, err
	}
	if !domain.SameSnapshot(in.Decision, in.Seen, domain.Snapshot(claim.UpdatedAt, claim.OperatorCNPJ, facts.RegisteredCNPJ, usable)) {
		return Reviewed{}, domain.ErrReviewChanged
	}
	if in.Decision == domain.DecisionApproved {
		// Lifting a suspension is its own power (B-BR-BO-36).
		suspended, err := q.HasSuspendedGrant(ctx, stationprofile.HasSuspendedGrantParams{AccountID: account, StationID: row.StationID})
		if err != nil {
			return Reviewed{}, err
		}
		if suspended {
			return Reviewed{}, domain.ErrGrantState
		}
	}
	decision, grant, err := b.records(claim, in, facts.RegisteredCNPJ)
	if err != nil {
		return Reviewed{}, err
	}
	created, err := decideIn(ctx, b.Tx, decision, grant, in.Decision)
	if err != nil {
		return Reviewed{}, err
	}
	done := Reviewed{Before: claim.State, After: in.Decision, StationID: claim.StationID, CNPJ: facts.RegisteredCNPJ}
	switch {
	case grant != nil && !created:
		// The person already represents this station: end that one first.
		return Reviewed{}, domain.ErrGrantState
	case grant != nil:
		done.GrantID = grant.ID
		return done, b.syncOperator(ctx, claim, facts.RegisteredCNPJ)
	case in.Decision == domain.DecisionDenied:
		_, err = q.ShortenProofs(ctx, stationprofile.ShortenProofsParams{ClaimID: id, Until: pgTime(time.Now().Add(domain.ProofRetention))})
	}
	return done, err
}

func (b Backoffice) records(claim application.ClaimRow, in Review, cnpj string) (application.DecisionInput, *application.GrantInput, error) {
	id, err := b.NewID()
	if err != nil {
		return application.DecisionInput{}, nil, err
	}
	decision := application.DecisionInput{ID: id, ClaimID: claim.ID, Reviewer: in.Reviewer, Decision: in.Decision,
		Reason: in.Reason, PolicyVersion: claim.PolicyVersion, OperatorCNPJ: cnpj, Scopes: claim.Scopes}
	if in.Decision != domain.DecisionApproved {
		return decision, nil, nil
	}
	grantID, err := b.NewID()
	return decision, &application.GrantInput{ID: grantID, AccountID: claim.AccountID, StationID: claim.StationID,
		OperatorCNPJ: cnpj, Role: claim.Role, Scopes: claim.Scopes, ClaimID: claim.ID, DecisionID: id}, err
}

// syncOperator records the reviewed company as the station's operator, which is
// what every use of the representation compares with. The public profile that
// shows the badge must exist too: not every station came with one.
func (b Backoffice) syncOperator(ctx context.Context, claim application.ClaimRow, cnpj string) error {
	store := Store{Q: stationprofile.New(b.Tx)}
	if err := store.EnsureUnclaimed(ctx, claim.StationID); err != nil {
		return err
	}
	current, found, err := store.CurrentOperator(ctx, claim.StationID)
	if err != nil || (found && current.CNPJ == cnpj) {
		return err
	}
	if found {
		if _, err := store.CloseOperator(ctx, current.ID); err != nil {
			return err
		}
	}
	id, err := b.NewID()
	if err != nil {
		return err
	}
	return store.RecordOperator(ctx, id, claim.StationID, cnpj, "review", claim.ID)
}

// GrantChange is the recorded move of one representation.
type GrantChange struct {
	Before, After, StationID string
}

// ChangeGrant suspends, returns or ends one representation. A return checks the
// account and the registered company again. The reason stays in the back office;
// the message is what the person reads, and a suspension needs one.
func (b Backoffice) ChangeGrant(ctx context.Context, grantID, action, reason, message, reviewerAccount string) (GrantChange, error) {
	q := stationprofile.New(b.Tx)
	id, err := mustUUID(grantID)
	if err != nil {
		return GrantChange{}, application.ErrClaimNotFound
	}
	owner, err := q.GrantAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return GrantChange{}, application.ErrClaimNotFound
	}
	if err != nil {
		return GrantChange{}, err
	}
	account := uuidString(owner)
	if reviewerAccount != "" && reviewerAccount == account {
		return GrantChange{}, domain.ErrReviewOwn
	}
	live, err := b.AccountActive(ctx, account)
	if err != nil {
		return GrantChange{}, err
	}
	grant, err := q.LockGrant(ctx, id)
	if err != nil {
		return GrantChange{}, err
	}
	station := uuidString(grant.StationID)
	next, err := domain.NextGrantStatus(grant.Status, action)
	if err != nil {
		return GrantChange{}, err
	}
	if next == "suspended" && message == "" {
		return GrantChange{}, domain.ErrReviewMessage
	}
	if next == "active" {
		if !live {
			return GrantChange{}, domain.ErrReviewAccount
		}
		cnpj, err := b.Registered(ctx, station)
		if err != nil {
			return GrantChange{}, err
		}
		if cnpj != grant.OperatorCnpj {
			return GrantChange{}, domain.ErrReviewRegistry
		}
		if _, err := q.ActiveGrant(ctx, stationprofile.ActiveGrantParams{AccountID: grant.AccountID, StationID: grant.StationID}); err == nil {
			return GrantChange{}, domain.ErrGrantState
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return GrantChange{}, err
		}
	}
	err = q.SetGrantStatus(ctx, stationprofile.SetGrantStatusParams{ID: id, Status: next, Reason: reason, Message: message})
	return GrantChange{Before: grant.Status, After: next, StationID: station}, err
}

// EraseAccount ends what a deleted account held (B-BR-BO-38). The documents
// expire now and the document purge removes their bytes.
func EraseAccount(ctx context.Context, tx pgx.Tx, accountID string) error {
	q := stationprofile.New(tx)
	id, err := mustUUID(accountID)
	if err != nil {
		return err
	}
	if _, err := q.EndAccountGrants(ctx, id); err != nil {
		return err
	}
	if _, err := q.CancelAccountClaims(ctx, id); err != nil {
		return err
	}
	_, err = q.ExpireAccountProofs(ctx, id)
	return err
}
