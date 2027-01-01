package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	budgetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters"
	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fueling"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	reviewapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const reviewTarget = "fueling.review"

// A decision about a pair is not a review step of either record.
const bothValidAction = reviewTarget + ".both_valid"

func reviewAction(kind review.Kind) string { return reviewTarget + "." + strings.ToLower(string(kind)) }

func ReviewAuditDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: reviewAction(review.Open), TargetType: reviewTarget},
		{Action: reviewAction(review.Approve), TargetType: reviewTarget, Reasons: []string{budget.ExceptionReason}},
		{Action: reviewAction(review.Return), TargetType: reviewTarget},
		{Action: reviewAction(review.Reject), TargetType: reviewTarget},
		{Action: bothValidAction, TargetType: reviewTarget},
		{Action: reviewAction(app.Void), TargetType: reviewTarget},
		{Action: reviewAction(app.Amend), TargetType: reviewTarget, Reasons: []string{budget.ExceptionReason}},
		{Action: amendmentProposed, TargetType: reviewTarget},
		{Action: amendmentRefused, TargetType: reviewTarget},
		{Action: amendmentWithdrawn, TargetType: reviewTarget},
		{Action: placeLinkedAction, TargetType: placeTarget},
	}
}

type ReviewAuthority interface {
	CheckOwnFuelingTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string) error
	CheckFuelingReviewTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string, string, bool) error
	// FuelingReviewReachTx proves the read of the queue and returns which
	// fuelings the reviewer may see (B-BR-EMP-700).
	FuelingReviewReachTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string) (permissions.Reach, error)
	// LaterFuelingApprovalTx answers whether the member may approve after the
	// given people (B-BR-EMP-747).
	LaterFuelingApprovalTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling string, people []string) (bool, error)
	CheckFuelingVoidTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string, string, bool) error
	CheckFuelingPlaceTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string, bool) error
}

type ReviewStore struct {
	Prices    app.PriceRecorder
	Trips     tripapp.CostSummary
	Pool      *pgxpool.Pool
	Authority ReviewAuthority
	Audit     auditing.TransactionRunner
	Periods   reviewapp.PeriodGate
	Levels    reviewapp.ApprovalLevels
	// Budgets passes a budget line by an exception. Without it none is passed.
	Budgets budget.Exceptions
	// Notices tells the author about a returned or rejected fueling.
	Notices reviewapp.DecisionNotices
}

func (s ReviewStore) validate(scope kernel.OrgScope, actor organization.CompanyActor, member, fueling string) error {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) || !audit.ValidID(fueling) {
		return app.ErrNotFound
	}
	return nil
}

// ListReviews lists only what the reviewer's own grants reach, never an asset
// or unit picked by the caller. Detail reads keep their own scope.
func (s ReviewStore) ListReviews(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, filter app.ReviewFilter) (app.ReviewPage, error) {
	org := scope.OrgID().String()
	if err := s.validate(scope, actor, member, org); err != nil {
		return app.ReviewPage{}, err
	}
	if filter.Limit < 1 || filter.Limit > 100 || filter.AfterID != "" && !audit.ValidID(filter.AfterID) || filter.TripID != "" && !audit.ValidID(filter.TripID) {
		return app.ReviewPage{}, review.ErrInvalid
	}
	var page app.ReviewPage
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		return access.WithinReach(func() (permissions.Reach, error) {
			return s.Authority.FuelingReviewReachTx(ctx, tx, scope, actor, member)
		}, func(reach permissions.Reach) error {
			rows, err := q.New(tx).FuelingReviewQueue(ctx, q.FuelingReviewQueueParams{
				OrgID: org, AfterID: filter.AfterID, History: filter.History, TripID: filter.TripID,
				ReachAll: reach.All, ReachUnits: reach.Units, ReachCostCentres: reach.CostCentres, ReachAssets: reach.Assets, ReachTeams: reach.Teams, RowLimit: int32(filter.Limit + 1),
			})
			if err != nil {
				return err
			}
			page.Items = make([]app.ReviewItem, 0, min(len(rows), filter.Limit))
			if filter.TripID != "" && filter.History && filter.AfterID == "" {
				page.TripPurchases = []app.TripPurchase{}
				if len(rows) > 0 {
					if err := json.Unmarshal(rows[0].TripPurchases, &page.TripPurchases); err != nil {
						return err
					}
				}
			}
			for i, row := range rows {
				if i == filter.Limit {
					page.NextID = page.Items[i-1].FuelingID
					break
				}
				state, err := app.ParseState(row.State)
				if err != nil {
					return app.ErrUnavailable
				}
				page.Items = append(page.Items, app.ReviewItem{
					ReviewStatus: app.ReviewStatus{Sequence: row.Sequence, State: state},
					FuelingID:    row.FuelingID, AssetID: row.AssetID, ReportingDay: row.ReportingDay, Product: row.Product, Unit: row.Unit,
					Quantity: row.Quantity, PaidCentavos: row.PaidCentavos, AmendmentPending: row.AmendmentPending,
				})
			}
			return nil
		})
	})
	if err != nil {
		return app.ReviewPage{}, err
	}
	return page, nil
}

// ReadOwnReview proves the own-record selector and the stored author in the
// same tenant transaction. Being the responsible employee is not authorship.
func (s ReviewStore) ReadOwnReview(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling string) (app.OwnReview, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return app.OwnReview{}, err
	}
	var result app.OwnReview
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckOwnFuelingTx(ctx, tx, scope, actor, member); err != nil {
			return err
		}
		queries, org := q.New(tx), scope.OrgID().String()
		people, err := queries.FuelingReviewPeople(ctx, q.FuelingReviewPeopleParams{
			OrgID: org, FuelingID: fueling, MembershipID: member, AccountID: actor.AccountID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrNotFound
		}
		if err != nil {
			return err
		}
		if people.AuthorAccount != actor.AccountID || people.AuthorMembership != member ||
			people.AuthorEmployee == "" || people.AuthorEmployee != people.ReviewerEmployee {
			return app.ErrNotFound
		}
		entries, view, err := reviewContext(ctx, queries, org, fueling)
		if err != nil {
			return err
		}
		last := view.History[len(view.History)-1]
		result = app.OwnReview{Values: &app.OwnFuelingValues{Product: view.Product, Unit: view.Unit, Quantity: view.Quantity, PaidCentavos: view.PaidCentavos, Fill: view.Fill}, ReviewStatus: last.ReviewStatus, FuelingID: fueling, Revision: entries[len(entries)-1].Revision,
			RecordedAt: last.RecordedAt, DataMode: "SYNTHETIC"}
		if last.Kind == review.Return || last.Kind == review.Reject || last.Kind == app.Void {
			result.Reason = last.Reason
		}
		// Installed apps know the review states only. To the author a voided
		// fueling is one the company refuses, with the reason.
		if last.State == app.Voided {
			result.State = review.Rejected
		}
		return s.Authority.CheckOwnFuelingTx(ctx, tx, scope, actor, member)
	})
	if err != nil {
		return app.OwnReview{}, err
	}
	return result, nil
}

func (s ReviewStore) ReadReview(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling string) (app.ReviewView, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return app.ReviewView{}, err
	}
	var result app.ReviewView
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckFuelingReviewTx(ctx, tx, scope, actor, member, fueling, false); err != nil {
			return err
		}
		queries := q.New(tx)
		entries, view, err := reviewContext(ctx, queries, scope.OrgID().String(), fueling)
		if err != nil {
			return err
		}
		result = view
		if err := readAmendments(ctx, queries, scope.OrgID().String(), member, &result); err != nil {
			return err
		}
		result.AmendmentPending = result.OpenAmendment() != nil
		if s.Trips != nil {
			result.LinkedToTrip, err = s.Trips.HasTripTx(ctx, tx, scope, "fueling", fueling)
			if err != nil {
				return err
			}
		}
		links, err := queries.FuelingReviewAttachments(ctx, q.FuelingReviewAttachmentsParams{OrgID: scope.OrgID().String(), FuelingID: fueling})
		if err != nil {
			return err
		}
		if result.State == review.Approved && !result.AmendmentPending {
			switch err := s.Authority.CheckFuelingVoidTx(ctx, tx, scope, actor, member, fueling, false); {
			case err == nil:
				result.Voidable = true
			case !errors.Is(err, permissions.ErrPermissionDenied):
				return err
			}
		}
		if s.Levels != nil {
			source := reviewapp.ApprovalSource{Kind: reviewapp.FuelingApproval, ID: fueling, Revision: app.ReviewedVersion(entries), Sequence: result.Sequence, Amount: result.PaidCentavos}
			pending := result.State == review.Submitted || result.State == review.InReview
			if result.Approvals, err = s.Levels.ReadTx(ctx, tx, scope, source, member, pending, s.later(ctx, tx, scope, actor, member, fueling)); err != nil {
				return err
			}
			if err := s.amendmentApprovals(ctx, tx, scope, actor, member, &result); err != nil {
				return err
			}
		}
		if result.Place, err = readPlace(ctx, queries, scope.OrgID().String(), fueling); err != nil {
			return err
		}
		switch err := s.Authority.CheckFuelingPlaceTx(ctx, tx, scope, actor, member, false); {
		case err == nil:
			result.PlaceLinkable = true
		case !errors.Is(err, permissions.ErrPermissionDenied):
			return err
		}
		result.Attachments = make([]app.ReviewAttachment, 0, len(links))
		for _, link := range links {
			result.Attachments = append(result.Attachments, app.ReviewAttachment{DocumentID: link.DocumentID, StorageState: link.StorageState})
		}
		if len(links) > 0 {
			matches, err := queries.FuelingReceiptMatches(ctx, q.FuelingReceiptMatchesParams{OrgID: scope.OrgID().String(), FuelingID: fueling, RowLimit: reviewapp.ReceiptMatchLimit})
			if err != nil {
				return err
			}
			for _, m := range matches {
				result.ReceiptMatches = append(result.ReceiptMatches, reviewapp.ReceiptMatch(m))
			}
		}
		return s.Authority.CheckFuelingReviewTx(ctx, tx, scope, actor, member, fueling, false)
	})
	if err != nil {
		return app.ReviewView{}, err
	}
	return result, nil
}

func (s ReviewStore) WriteReview(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string,
	input app.ReviewInput,
) (app.ReviewStatus, bool, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return app.ReviewStatus{}, false, err
	}
	if s.Periods == nil {
		return app.ReviewStatus{}, false, app.ErrUnavailable
	}
	if !audit.ValidID(operation) || input.Kind.Role() != review.RoleReviewer {
		return app.ReviewStatus{}, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, fueling, input})
	if err != nil {
		return app.ReviewStatus{}, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: reviewAction(input.Kind),
		TargetType: reviewTarget, TargetID: fueling, RequestHash: hex.EncodeToString(hash[:])}
	exception := input.Exception != nil && input.Kind == review.Approve
	if exception {
		if s.Budgets == nil {
			return app.ReviewStatus{}, false, app.ErrUnavailable
		}
		event.ReasonCode = budget.ExceptionReason
	}
	var status app.ReviewStatus
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckFuelingReviewTx(ctx, tx, scope, actor, member, fueling, true); err != nil {
			return err
		}
		allowed, err := true, error(nil)
		if s.Levels != nil && input.Kind == review.Approve {
			source := reviewapp.ApprovalSource{Kind: reviewapp.FuelingApproval, ID: fueling, Sequence: input.ExpectedSequence}
			if allowed, err = s.Levels.AllowedTx(ctx, tx, scope, source, s.later(ctx, tx, scope, actor, member, fueling)); err != nil {
				return err
			}
		}
		var allowance budget.Allowance
		if exception {
			if allowance, err = s.Budgets.AllowTx(ctx, tx, scope, actor, member, fuelingCost(fueling)); err != nil {
				return err
			}
		}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			return s.applyFuelingReview(ctx, tx, scope, actor, member, fueling, operation, input, allowed, allowance)
		})
		if err != nil {
			return err
		}
		row, err := q.New(tx).ReadFuelingDecision(ctx, q.ReadFuelingDecisionParams{OrgID: org, FuelingID: fueling, OperationID: operation})
		if errors.Is(err, pgx.ErrNoRows) && s.Levels != nil && input.Kind == review.Approve {
			step, err := s.Levels.StepTx(ctx, tx, scope, reviewapp.ApprovalSource{Kind: reviewapp.FuelingApproval, ID: fueling}, operation)
			status = app.ReviewStatus{Sequence: step.Sequence, State: review.InReview, ApprovalStep: step.Step}
			return err
		}
		if err != nil {
			return err
		}
		state, err := app.ParseState(row.State)
		if err != nil {
			return err
		}
		status = app.ReviewStatus{Sequence: row.Sequence, State: state}
		return nil
	})
	if err != nil {
		return app.ReviewStatus{}, false, s.budgetRefusal(ctx, scope, actor, member, fueling, err)
	}
	return status, replayed, nil
}

func fuelingCost(id string) budget.Source {
	return budget.Source{Kind: budget.FuelingSource, ID: id}
}

// budgetRefusal names the refusal of the posting guard of the budget lines,
// and who can act.
func (s ReviewStore) budgetRefusal(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling string, err error) error {
	if err = budgetpg.Refused(err); s.Budgets == nil {
		return err
	}
	return s.Budgets.Explain(ctx, scope, actor, member, fuelingCost(fueling), err)
}

func reviewContext(ctx context.Context, queries *q.Queries, org, fueling string) ([]review.Entry, app.ReviewView, error) {
	rows, err := queries.ListFuelingReviewEntries(ctx, q.ListFuelingReviewEntriesParams{OrgID: org, FuelingID: fueling})
	if err != nil {
		return nil, app.ReviewView{}, err
	}
	if len(rows) == 0 {
		return nil, app.ReviewView{}, app.ErrNotFound
	}
	entries := make([]review.Entry, 0, len(rows))
	history := make([]app.ReviewEntry, 0, len(rows))
	for index, row := range rows {
		var notes map[string]string
		if row.Sequence != int64(index+1) || !row.RecordedAt.Valid || row.RecordedAt.InfinityModifier != pgtype.Finite ||
			json.Unmarshal(row.WarningNotes, &notes) != nil || notes == nil {
			return nil, app.ReviewView{}, app.ErrUnavailable
		}
		entry := app.ReviewEntry{
			RevisionEvidence: app.RevisionEvidence{Revision: row.Revision, Fill: row.Fill, ReceiptDocumentID: row.ReceiptDocumentID, ReadingNeedsCheck: row.ReadingNeedsCheck},
			Quantity:         row.Quantity, PaidCentavos: row.PaidCentavos,
			ReviewStatus: app.ReviewStatus{Sequence: row.Sequence, State: review.State(row.State)}, Kind: review.Kind(row.Kind),
			RecordedAt: orgtime.FormatInstant(row.RecordedAt.Time), Reason: row.Reason, WarningNotes: notes,
		}
		if row.FuelEnteredTank.Valid {
			entry.FuelEnteredTank = &row.FuelEnteredTank.Bool
		}
		history = append(history, entry)
		entries = append(entries, review.Entry{Kind: review.Kind(row.Kind), Revision: row.Revision, State: review.State(row.State), Reason: row.Reason})
	}
	revision, state, err := app.Standing(entries)
	if err != nil {
		return nil, app.ReviewView{}, err
	}
	warnings, err := queries.ListFuelingReviewWarnings(ctx, q.ListFuelingReviewWarningsParams{OrgID: org, FuelingID: fueling, Revision: revision})
	if err != nil {
		return nil, app.ReviewView{}, err
	}
	duplicate, err := queries.FuelingReviewDuplicatePending(ctx, q.FuelingReviewDuplicatePendingParams{OrgID: org, FuelingID: fueling})
	if err != nil {
		return nil, app.ReviewView{}, err
	}
	similar, err := reviewDuplicates(ctx, queries, org, fueling)
	if err != nil {
		return nil, app.ReviewView{}, err
	}
	fact := rows[len(rows)-1]
	return entries, app.ReviewView{
		RevisionEvidence: history[len(history)-1].RevisionEvidence,
		ReviewItem: app.ReviewItem{
			ReviewStatus: app.ReviewStatus{Sequence: int64(len(entries)), State: state},
			FuelingID:    fueling, AssetID: fact.AssetID, ReportingDay: fact.ReportingDay,
			Product: fact.Product, Unit: fact.Unit, Quantity: fact.Quantity, PaidCentavos: fact.PaidCentavos,
		},
		Payer: fact.Payer, PaymentMethod: fact.PaymentMethod, TankNumber: fact.TankNumber, TankReason: fact.TankReason,
		History: history, Duplicates: similar,
		Warnings: append([]string{}, warnings...), SuspectedDuplicate: duplicate,
	}, nil
}

func reviewDuplicates(ctx context.Context, queries *q.Queries, org, fueling string) ([]app.ReviewDuplicate, error) {
	rows, err := queries.FuelingReviewDuplicates(ctx, q.FuelingReviewDuplicatesParams{OrgID: org, FuelingID: fueling, RowLimit: app.DuplicateLimit})
	if err != nil {
		return nil, err
	}
	similar := make([]app.ReviewDuplicate, 0, len(rows))
	for _, row := range rows {
		state, err := app.ParseState(row.State)
		if err != nil || !row.OccurredAt.Valid || row.OccurredAt.InfinityModifier != pgtype.Finite {
			return nil, app.ErrUnavailable
		}
		similar = append(similar, app.ReviewDuplicate{FuelingID: row.OtherID, Revision: row.OtherRevision, State: state,
			OccurredAt: orgtime.FormatInstant(row.OccurredAt.Time), Quantity: row.Quantity, PaidCentavos: row.PaidCentavos,
			Decided: row.Reason != "", Reason: row.Reason})
	}
	return similar, nil
}

func reviewFacts(ctx context.Context, queries *q.Queries, org, fueling, member, account string) (review.Facts, error) {
	people, err := queries.FuelingReviewPeople(ctx, q.FuelingReviewPeopleParams{
		OrgID: org, FuelingID: fueling, MembershipID: member, AccountID: account,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return review.Facts{}, app.ErrNotFound
	}
	if err != nil || people.AuthorEmployee == "" || people.ResponsibleEmployee == "" {
		return review.Facts{}, app.ErrUnavailable
	}
	return review.Facts{
		Actor:       review.Identity{Accounts: []string{account}, Memberships: []string{member}, Employees: []string{people.ReviewerEmployee}},
		Author:      review.Identity{Accounts: []string{people.AuthorAccount}, Memberships: []string{people.AuthorMembership}, Employees: []string{people.AuthorEmployee}},
		Beneficiary: &review.Identity{Employees: []string{people.ResponsibleEmployee}},
		Permitted:   true,
	}, nil
}

// VoidApproved takes an approved fueling out of costs and indicators with a
// reason (BR-AMD-003). The approved record and its history stay readable.
func (s ReviewStore) VoidApproved(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string,
	input app.VoidInput,
) (app.ReviewStatus, bool, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return app.ReviewStatus{}, false, err
	}
	if s.Periods == nil {
		return app.ReviewStatus{}, false, app.ErrUnavailable
	}
	if !audit.ValidID(operation) {
		return app.ReviewStatus{}, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, fueling, input})
	if err != nil {
		return app.ReviewStatus{}, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: reviewAction(app.Void),
		TargetType: reviewTarget, TargetID: fueling, RequestHash: hex.EncodeToString(hash[:])}
	var status app.ReviewStatus
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckFuelingVoidTx(ctx, tx, scope, actor, member, fueling, true); err != nil {
			return err
		}
		queries := q.New(tx)
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			facts, err := reviewFacts(ctx, queries, org, fueling, member, actor.AccountID)
			if err != nil {
				return err
			}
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
			if err := app.CheckVoid(view, facts, period, actor.AccountID, time.Now(), input); err != nil {
				return err
			}
			return queries.InsertFuelingReviewDecision(ctx, q.InsertFuelingReviewDecisionParams{
				OrgID: org, FuelingID: fueling, ReviewSequence: view.Sequence + 1, Revision: view.Revision, Kind: string(app.Void), State: string(app.Voided),
				Reason: input.Reason, Member: member, OperationID: operation, WarningNotes: []byte("{}"), FuelEnteredTank: pgtype.Bool{Bool: input.FuelEnteredTank, Valid: true},
			})
		})
		if err != nil {
			return err
		}
		row, err := queries.ReadFuelingDecision(ctx, q.ReadFuelingDecisionParams{OrgID: org, FuelingID: fueling, OperationID: operation})
		if err != nil {
			return err
		}
		state, err := app.ParseState(row.State)
		status = app.ReviewStatus{Sequence: row.Sequence, State: state}
		return err
	})
	if err != nil {
		return app.ReviewStatus{}, false, err
	}
	return status, replayed, nil
}

// KeepBoth records that the opened fueling and one similar fueling are both
// real (BR-FUEL-020). The reviewer covers both records and wrote neither.
func (s ReviewStore) KeepBoth(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string,
	input app.DuplicateInput,
) (app.ReviewStatus, bool, error) {
	if err := s.validate(scope, actor, member, fueling); err != nil {
		return app.ReviewStatus{}, false, err
	}
	if !audit.ValidID(operation) || !audit.ValidID(input.OtherID) {
		return app.ReviewStatus{}, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	request, err := json.Marshal([]any{1, org, fueling, input})
	if err != nil {
		return app.ReviewStatus{}, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(request)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: bothValidAction,
		TargetType: reviewTarget, TargetID: fueling, RequestHash: hex.EncodeToString(hash[:])}
	var status app.ReviewStatus
	var replayed bool
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		for _, target := range []string{fueling, input.OtherID} {
			if err := s.Authority.CheckFuelingReviewTx(ctx, tx, scope, actor, member, target, true); err != nil {
				return err
			}
		}
		queries := q.New(tx)
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, _ pgx.Tx) error {
			var people [2]review.Facts
			for i, target := range []string{fueling, input.OtherID} {
				var err error
				if people[i], err = reviewFacts(ctx, queries, org, target, member, actor.AccountID); err != nil {
					return err
				}
			}
			_, view, err := reviewContext(ctx, queries, org, fueling)
			if err != nil {
				return err
			}
			if err := app.CheckKeepBoth(view, people[0], people[1], input); err != nil {
				return err
			}
			count, err := queries.InsertFuelingDuplicateDecision(ctx, q.InsertFuelingDuplicateDecisionParams{
				OrgID: org, FuelingID: fueling, OtherID: input.OtherID, OtherRevision: input.OtherRevision,
				OpenedSequence: input.ExpectedSequence, OperationID: operation, Member: member, Reason: input.Reason,
			})
			if err == nil && count != 1 {
				return review.ErrConflict
			}
			return err
		})
		if err != nil {
			return err
		}
		row, err := queries.ReadFuelingDuplicateDecision(ctx, q.ReadFuelingDuplicateDecisionParams{OrgID: org, FuelingID: fueling, OperationID: operation})
		if err != nil {
			return err
		}
		state, err := app.ParseState(row.State)
		if err != nil {
			return err
		}
		status = app.ReviewStatus{Sequence: row.Sequence, State: state}
		return nil
	})
	if err != nil {
		return app.ReviewStatus{}, false, err
	}
	return status, replayed, nil
}

// later proves the right to approve after somebody else (B-BR-EMP-747). parties
// are more people whose delegations do not count.
func (s ReviewStore) later(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling string, parties ...string) reviewapp.LaterApproval {
	return func(people []string) (bool, error) {
		return s.Authority.LaterFuelingApprovalTx(ctx, tx, scope, actor, member, fueling, slices.Concat(people, parties))
	}
}

func (s ReviewStore) applyFuelingReview(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member, fueling, operation string, input app.ReviewInput, allowed bool, allowance budget.Allowance) error {
	queries, org := q.New(tx), scope.OrgID().String()
	facts, err := reviewFacts(ctx, queries, org, fueling, member, actor.AccountID)
	if err != nil {
		return err
	}
	history, view, err := reviewContext(ctx, queries, org, fueling)
	if err != nil {
		return err
	}
	entry, err := app.ApplyReview(history, facts, view.Warnings, view.SuspectedDuplicate, input)
	if err != nil {
		return err
	}
	// Use the expense's immutable reporting day, never a browser date, a
	// later device offset or the current unit zone. Replays bypass this
	// callback, retaining their original result after a period closes.
	if view.ReportingDay == "" {
		return app.ErrUnavailable
	}
	period, err := s.Periods.StateForDayTx(ctx, tx, scope, view.ReportingDay)
	if err != nil || period.Day != view.ReportingDay || period.Validate() != nil {
		return app.ErrUnavailable
	}
	if !period.Writable() {
		return app.ErrPeriodLocked
	}
	notes := []byte("{}")
	if len(input.WarningNotes) != 0 {
		notes, err = json.Marshal(input.WarningNotes)
		if err != nil {
			return app.ErrUnavailable
		}
	}
	if entry.Kind == review.Approve && s.Levels != nil {
		source := reviewapp.ApprovalSource{Kind: reviewapp.FuelingApproval, ID: fueling, Revision: entry.Revision, Sequence: view.Sequence, Amount: view.PaidCentavos}
		if last, err := s.Levels.ApproveTx(ctx, tx, scope, source, member, operation, entry.Reason, notes, allowed); err != nil || !last {
			if err == nil && input.Exception != nil {
				return budget.ErrExceptionUnneeded
			}
			return err
		}
	}
	if input.Exception != nil {
		if err := s.Budgets.RecordTx(ctx, tx, scope, member, operation, allowance, fuelingCost(fueling), view.Sequence+1, *input.Exception); err != nil {
			return err
		}
	}
	var entered pgtype.Bool
	if input.FuelEnteredTank != nil {
		entered = pgtype.Bool{Bool: *input.FuelEnteredTank, Valid: true}
	}
	if err := queries.InsertFuelingReviewDecision(ctx, q.InsertFuelingReviewDecisionParams{
		OrgID: org, FuelingID: fueling, ReviewSequence: view.Sequence + 1, Revision: entry.Revision, Kind: string(entry.Kind), State: string(entry.State),
		Reason: entry.Reason, Member: member, OperationID: operation, WarningNotes: notes, FuelEnteredTank: entered,
	}); err != nil {
		return err
	}
	return reviewapp.TellDecisionTx(ctx, tx, scope, s.Notices, reviewapp.Decision{Record: reviewapp.FuelingApproval, ID: fueling, Author: facts.Author.Memberships[0], Operation: operation, Sequence: view.Sequence + 1, Kind: entry.Kind})
}
