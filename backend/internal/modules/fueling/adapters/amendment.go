package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fueling"
	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	amend "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// The approval of a proposal is an entry of the review and has its action.
const (
	amendmentProposed  = reviewTarget + ".amendment_proposed"
	amendmentRefused   = reviewTarget + ".amendment_refused"
	amendmentWithdrawn = reviewTarget + ".amendment_withdrawn"
)

// amendmentCommand is what differs between the commands of a proposal. apply
// runs once, under the organization lock that the authority took; result also
// answers a replay.
type amendmentCommand struct {
	action    string
	reason    string
	request   any
	authorize func(context.Context, pgx.Tx) error
	apply     func(context.Context, pgx.Tx, *q.Queries, app.ReviewView, amend.Period) error
	result    func(context.Context, pgx.Tx, *q.Queries) (app.AmendmentStatus, error)
}

func (s ReviewStore) amendment(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string, c amendmentCommand) (app.AmendmentStatus, bool, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return app.AmendmentStatus{}, false, err
	}
	if s.Periods == nil {
		return app.AmendmentStatus{}, false, app.ErrUnavailable
	}
	if !audit.ValidID(operation) {
		return app.AmendmentStatus{}, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, fueling, c.request})
	if err != nil {
		return app.AmendmentStatus{}, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: c.action,
		TargetType: reviewTarget, TargetID: fueling, ReasonCode: c.reason, RequestHash: hex.EncodeToString(hash[:])}
	var status app.AmendmentStatus
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := c.authorize(ctx, tx); err != nil {
			return err
		}
		queries := q.New(tx)
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			_, view, err := reviewContext(ctx, queries, org, fueling)
			if err != nil {
				return err
			}
			if err := readAmendments(ctx, queries, org, member, &view); err != nil {
				return err
			}
			period, err := s.amendmentPeriod(ctx, tx, scope, view.ReportingDay)
			if err != nil {
				return err
			}
			return c.apply(ctx, tx, queries, view, period)
		})
		if err != nil {
			return err
		}
		status, err = c.result(ctx, tx, queries)
		return err
	})
	if err != nil {
		return app.AmendmentStatus{}, false, s.budgetRefusal(ctx, scope, actor, member, fueling, err)
	}
	return status, replayed, nil
}

// amendmentPeriod is the state of the month of the immutable reporting day.
func (s ReviewStore) amendmentPeriod(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, day string) (amend.Period, error) {
	fact, err := s.Periods.StateForDayTx(ctx, tx, scope, day)
	if err != nil || fact.Day != day {
		return amend.Period{}, app.ErrUnavailable
	}
	period, err := fact.Amendment()
	if err != nil {
		return amend.Period{}, app.ErrUnavailable
	}
	return period, nil
}

// readAmendments adds the proposals to a view, the last one first, and for the
// open one what its approver has to answer.
func readAmendments(ctx context.Context, queries *q.Queries, org, member string, view *app.ReviewView) error {
	var err error
	if view.AmountLocked, err = queries.FuelingAmountLocked(ctx, q.FuelingAmountLockedParams{OrgID: org, FuelingID: view.FuelingID}); err != nil {
		return err
	}
	rows, err := queries.FuelingAmendments(ctx, q.FuelingAmendmentsParams{OrgID: org, FuelingID: view.FuelingID, Member: member})
	if err != nil {
		return err
	}
	view.Amendments = make([]app.Amendment, 0, len(rows))
	for _, row := range rows {
		state := app.AmendmentState(row.State)
		if !finite(row.RecordedAt) || finite(row.DecidedAt) == (state == app.AmendmentPending) {
			return app.ErrUnavailable
		}
		item := app.Amendment{ID: row.ID, State: state, Sequence: row.Sequence, Quantity: row.Quantity, PaidCentavos: row.PaidCentavos, Fill: row.Fill,
			Reason: row.Reason, RecordedAt: orgtime.FormatInstant(row.RecordedAt.Time), Mine: row.Mine, DecisionReason: row.DecisionReason, Warnings: []string{}, Similar: []app.ReviewDuplicate{}}
		if state != app.AmendmentPending {
			item.DecidedAt = orgtime.FormatInstant(row.DecidedAt.Time)
			view.Amendments = append(view.Amendments, item)
			continue
		}
		codes, err := queries.FuelingAmendmentWarnings(ctx, q.FuelingAmendmentWarningsParams{OrgID: org, AmendmentID: row.ID})
		if err != nil {
			return err
		}
		item.Warnings = append(item.Warnings, codes...)
		similar, err := queries.FuelingAmendmentSimilar(ctx, q.FuelingAmendmentSimilarParams{OrgID: org, AmendmentID: row.ID, RowLimit: app.DuplicateLimit})
		if err != nil {
			return err
		}
		for _, other := range similar {
			state, err := app.ParseState(other.State)
			if err != nil || !finite(other.OccurredAt) {
				return app.ErrUnavailable
			}
			item.Similar = append(item.Similar, app.ReviewDuplicate{FuelingID: other.OtherID, Revision: other.OtherRevision, State: state,
				OccurredAt: orgtime.FormatInstant(other.OccurredAt.Time), Quantity: other.Quantity, PaidCentavos: other.PaidCentavos})
		}
		view.Amendments = append(view.Amendments, item)
	}
	return nil
}

func finite(at pgtype.Timestamptz) bool { return at.Valid && at.InfinityModifier == pgtype.Finite }

// amendmentApprovals shows the approvals of each proposal, given and missing.
func (s ReviewStore) amendmentApprovals(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member string, view *app.ReviewView) error {
	for i := range view.Amendments {
		item := &view.Amendments[i]
		if item.Sequence < 1 || item.Sequence > int64(len(view.History)) {
			return app.ErrUnavailable
		}
		var people []string
		var err error
		if item.State == app.AmendmentPending {
			if people, err = q.New(tx).FuelingAmendmentPeople(ctx, q.FuelingAmendmentPeopleParams{OrgID: scope.OrgID().String(), AmendmentID: item.ID, FuelingID: view.FuelingID}); err != nil {
				return err
			}
		}
		source := reviewapp.ApprovalSource{Kind: reviewapp.FuelingAmendmentApproval, ID: item.ID, Revision: view.History[item.Sequence-1].Revision + 1, Sequence: item.Sequence, Amount: item.PaidCentavos}
		if item.Approvals, err = s.Levels.ReadTx(ctx, tx, scope, source, member, item.State == app.AmendmentPending, s.later(ctx, tx, scope, actor, member, view.FuelingID, people...)); err != nil {
			return err
		}
		if item.Approvals != nil && item.Mine {
			item.Approvals.OpenToYou = false
		}
	}
	return nil
}

// ProposeAmendment keeps a corrected version of an approved fueling for
// another person to decide (B-BR-EMP-760). Nothing else changes.
func (s ReviewStore) ProposeAmendment(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string, input app.AmendmentInput) (app.AmendmentStatus, bool, error) {
	return s.amendment(ctx, scope, actor, member, fueling, operation, amendmentCommand{
		action: amendmentProposed, request: input,
		authorize: func(ctx context.Context, tx pgx.Tx) error {
			return s.Authority.CheckFuelingVoidTx(ctx, tx, scope, actor, member, fueling, true)
		},
		apply: func(ctx context.Context, _ pgx.Tx, queries *q.Queries, view app.ReviewView, period amend.Period) error {
			if err := app.CheckProposal(view, period, actor.AccountID, time.Now(), input); err != nil {
				return err
			}
			return queries.InsertFuelingAmendment(ctx, q.InsertFuelingAmendmentParams{OrgID: scope.OrgID().String(), ID: operation, FuelingID: fueling, ReviewSequence: view.Sequence,
				Quantity: input.Quantity, PaidCentavos: input.PaidCentavos, Fill: input.Fill, Reason: input.Reason, Member: member})
		},
		result: func(context.Context, pgx.Tx, *q.Queries) (app.AmendmentStatus, error) {
			return unchanged(operation, input.ExpectedSequence, app.AmendmentPending), nil
		},
	})
}

// unchanged answers a command that left the approved version as it was.
func unchanged(id string, sequence int64, state app.AmendmentState) app.AmendmentStatus {
	return app.AmendmentStatus{ReviewStatus: app.ReviewStatus{Sequence: sequence, State: review.Approved}, AmendmentID: id, AmendmentState: state}
}

// DecideAmendment refuses a proposal, or approves it as the next version of
// the fueling (B-BR-EMP-761..763). An approval that is not the last one of the
// amount is a step of the proposal.
func (s ReviewStore) DecideAmendment(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string, input app.AmendmentDecision) (app.AmendmentStatus, bool, error) {
	if !audit.ValidID(input.ID) {
		return app.AmendmentStatus{}, false, review.ErrInvalid
	}
	org, approve := scope.OrgID().String(), input.Decision == app.ApproveAmendment
	action, reason, allowed := amendmentRefused, "", true
	var allowance budget.Allowance
	if approve {
		action = reviewAction(app.Amend)
	}
	exception := approve && input.Exception != nil
	if exception {
		if s.Budgets == nil {
			return app.AmendmentStatus{}, false, app.ErrUnavailable
		}
		reason = budget.ExceptionReason
	}
	source := reviewapp.ApprovalSource{Kind: reviewapp.FuelingAmendmentApproval, ID: input.ID, Sequence: input.ExpectedSequence}
	var people []string
	return s.amendment(ctx, scope, actor, member, fueling, operation, amendmentCommand{
		action: action, reason: reason, request: input,
		authorize: func(ctx context.Context, tx pgx.Tx) error {
			if err := s.Authority.CheckFuelingReviewTx(ctx, tx, scope, actor, member, fueling, true); err != nil {
				return err
			}
			var err error
			if people, err = q.New(tx).FuelingAmendmentPeople(ctx, q.FuelingAmendmentPeopleParams{OrgID: org, AmendmentID: input.ID, FuelingID: fueling}); err != nil {
				return err
			}
			free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, fueling, people...)
			if err != nil {
				return err
			}
			if !free {
				return permissions.DenyPermission(app.ReviewPolicy(true).Permission)
			}
			if s.Levels != nil && approve {
				if allowed, err = s.Levels.AllowedTx(ctx, tx, scope, source, s.later(ctx, tx, scope, actor, member, fueling, people...)); err != nil {
					return err
				}
			}
			if exception {
				allowance, err = s.Budgets.AllowTx(ctx, tx, scope, actor, member, fuelingCost(fueling))
			}
			return err
		},
		apply: func(ctx context.Context, tx pgx.Tx, queries *q.Queries, view app.ReviewView, period amend.Period) error {
			facts, err := reviewFacts(ctx, queries, org, fueling, member, actor.AccountID)
			if err != nil {
				return err
			}
			open, err := app.CheckAmendmentDecision(view, facts, people, period, time.Now(), input)
			if err != nil {
				return err
			}
			if !approve {
				return queries.EndFuelingAmendment(ctx, q.EndFuelingAmendmentParams{OrgID: org, AmendmentID: open.ID, Outcome: string(app.AmendmentRefused), Reason: input.Reason, Member: member, OperationID: operation})
			}
			notes := []byte("{}")
			if len(input.WarningNotes) != 0 {
				if notes, err = json.Marshal(input.WarningNotes); err != nil {
					return app.ErrUnavailable
				}
			}
			source.Revision, source.Amount = view.Revision+1, open.PaidCentavos
			if s.Levels != nil {
				if last, err := s.Levels.ApproveTx(ctx, tx, scope, source, member, operation, input.Reason, notes, allowed); err != nil || !last {
					if err == nil && exception {
						return budget.ErrExceptionUnneeded
					}
					return err
				}
			}
			if exception {
				if err := s.Budgets.RecordTx(ctx, tx, scope, member, operation, allowance, fuelingCost(fueling), view.Sequence+1, *input.Exception); err != nil {
					return err
				}
			}
			// The database takes the values from the open proposal.
			if err := queries.InsertFuelingReviewDecision(ctx, q.InsertFuelingReviewDecisionParams{OrgID: org, FuelingID: fueling, ReviewSequence: view.Sequence + 1, Revision: view.Revision + 1,
				Kind: string(app.Amend), State: string(review.Approved), Reason: input.Reason, Member: member, OperationID: operation, WarningNotes: notes}); err != nil {
				return err
			}
			if s.Prices == nil {
				return nil
			}
			return s.Prices.CaptureTx(ctx, tx, scope, app.PriceBasis{ID: fueling, Revision: view.Revision + 1, Quantity: open.Quantity, Paid: open.PaidCentavos})
		},
		result: func(ctx context.Context, tx pgx.Tx, queries *q.Queries) (app.AmendmentStatus, error) {
			if !approve {
				return unchanged(input.ID, input.ExpectedSequence, app.AmendmentRefused), nil
			}
			row, err := queries.ReadFuelingDecision(ctx, q.ReadFuelingDecisionParams{OrgID: org, FuelingID: fueling, OperationID: operation})
			if err == nil {
				return unchanged(input.ID, row.Sequence, app.AmendmentApproved), nil
			}
			if !errors.Is(err, pgx.ErrNoRows) || s.Levels == nil {
				return app.AmendmentStatus{}, err
			}
			step, err := s.Levels.StepTx(ctx, tx, scope, source, operation)
			status := unchanged(input.ID, step.Sequence, app.AmendmentPending)
			status.ApprovalStep = step.Step
			return status, err
		},
	})
}

// WithdrawAmendment ends a proposal by who made it. Nothing else changes.
func (s ReviewStore) WithdrawAmendment(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation, amendment string, sequence int64) (app.AmendmentStatus, bool, error) {
	if !audit.ValidID(amendment) {
		return app.AmendmentStatus{}, false, review.ErrInvalid
	}
	return s.amendment(ctx, scope, actor, member, fueling, operation, amendmentCommand{
		action: amendmentWithdrawn, request: []any{amendment, sequence},
		authorize: func(ctx context.Context, tx pgx.Tx) error {
			return s.Authority.CheckFuelingVoidTx(ctx, tx, scope, actor, member, fueling, true)
		},
		apply: func(ctx context.Context, _ pgx.Tx, queries *q.Queries, view app.ReviewView, period amend.Period) error {
			if err := app.CheckWithdrawal(view, period, amendment, sequence); err != nil {
				return err
			}
			return queries.EndFuelingAmendment(ctx, q.EndFuelingAmendmentParams{OrgID: scope.OrgID().String(), AmendmentID: amendment, Outcome: string(app.AmendmentWithdrawn), Member: member, OperationID: operation})
		},
		result: func(context.Context, pgx.Tx, *q.Queries) (app.AmendmentStatus, error) {
			return unchanged(amendment, sequence, app.AmendmentWithdrawn), nil
		},
	})
}
