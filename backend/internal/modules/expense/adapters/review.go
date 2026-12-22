package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	budgetpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/adapters"
	budget "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"strconv"
	"strings"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/expense"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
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

const reviewTarget = "expense.review"

func reviewAction(kind review.Kind) string { return reviewTarget + "." + strings.ToLower(string(kind)) }

func ReviewAuditDefinitions() []audit.Definition {
	var definitions []audit.Definition
	for _, kind := range []review.Kind{review.Open, review.Approve, review.Return, review.Reject, review.Resubmit} {
		definition := audit.Definition{Action: reviewAction(kind), TargetType: reviewTarget}
		if kind == review.Approve {
			definition.Reasons = []string{budget.ExceptionReason}
		}
		definitions = append(definitions, definition)
	}
	return definitions
}

type ReviewAuthority interface {
	CheckExpenseReviewTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string, string, app.ReviewAction) error
	// CheckWholeExpenseReviewTx proves it over the whole company, which a split
	// needs (B-BR-EMP-800).
	CheckWholeExpenseReviewTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string, app.ReviewAction) error
	// CheckExpenseCategoriesTx proves the right to the categories of the
	// company (B-BR-EMP-810).
	CheckExpenseCategoriesTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member string, write bool) error
	// ExpenseReviewReachTx proves the read of the queue and returns which
	// direct costs the reviewer may see (B-BR-EMP-700).
	ExpenseReviewReachTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string) (permissions.Reach, error)
	// LaterExpenseApprovalTx answers whether the member may approve after the
	// given people (B-BR-EMP-747).
	LaterExpenseApprovalTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member, id string, people []string) (bool, error)
}

type ReviewStore struct {
	Trips     tripapp.CostSummary
	Pool      *pgxpool.Pool
	Authority ReviewAuthority
	Audit     auditing.TransactionRunner
	Periods   reviewapp.PeriodGate
	Levels    reviewapp.ApprovalLevels
	// Budgets passes a budget line by an exception. Without it none is passed.
	Budgets budget.Exceptions
	// Notices tells the author about a returned or rejected expense.
	Notices reviewapp.DecisionNotices
}

func (s ReviewStore) ready(scope kernel.OrgScope, actor organization.CompanyActor, member, target string, action app.ReviewAction) error {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil || s.Periods == nil || app.ReviewPolicy(action).Permission == "" {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) || !audit.ValidID(target) {
		return app.ErrNotFound
	}
	return nil
}

// Own endpoints first prove the member's own selector. The source query
// also demands exact authorship, including before an idempotent replay.
func (s ReviewStore) transaction(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, target string, action app.ReviewAction, run func(pgx.Tx, *q.Queries) error) error {
	if err := s.ready(scope, actor, member, target, action); err != nil {
		return err
	}
	if action.Own() {
		target = member
	}
	return database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		check := func() error { return s.Authority.CheckExpenseReviewTx(ctx, tx, scope, actor, member, target, action) }
		if err := check(); err != nil {
			return err
		}
		if err := run(tx, q.New(tx)); err != nil {
			return err
		}
		if !action.Write() {
			return check()
		}
		return nil
	})
}

func (s ReviewStore) ListReviews(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, action app.ReviewAction, filter app.ReviewFilter) (app.ReviewPage, error) {
	if action.Write() || filter.Limit < 1 || filter.Limit > 100 || filter.AfterID != "" && !audit.ValidID(filter.AfterID) ||
		action.Own() && (filter.State != "" || filter.TripID != "") || filter.TripID != "" && !audit.ValidID(filter.TripID) {
		return app.ReviewPage{}, review.ErrInvalid
	}
	if filter.State != "" {
		if _, err := review.ParseState(string(filter.State)); err != nil {
			return app.ReviewPage{}, review.ErrInvalid
		}
	}
	org := scope.OrgID().String()
	var page app.ReviewPage
	list := func(queries *q.Queries, reach permissions.Reach) error {
		rows, err := queries.ExpenseReviewQueue(ctx, q.ExpenseReviewQueueParams{OrgID: org, AfterID: filter.AfterID, Mine: action.Own(), Member: member, History: filter.History, State: string(filter.State), TripID: filter.TripID,
			ReachAll: reach.All, ReachUnits: reach.Units, ReachCostCentres: reach.CostCentres, ReachAssets: reach.Assets, ReachTeams: reach.Teams, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		page.Items = make([]app.ReviewItem, 0, min(len(rows), filter.Limit))
		for i, r := range rows {
			if i == filter.Limit {
				page.NextID = page.Items[i-1].ExpenseID
				break
			}
			state, err := review.ParseState(r.State)
			if err != nil {
				return app.ErrUnavailable
			}
			page.Items = append(page.Items, app.ReviewItem{
				ReviewStatus: app.ReviewStatus{Sequence: r.Sequence, Revision: r.Revision, State: state},
				Amounts:      app.Amounts{Category: r.Category, Payer: r.Payer, Paid: r.PaidCentavos, Company: r.CompanyCentavos},
				Approved:     r.ApprovedCentavos, ExpenseID: r.ExpenseID, AssetID: r.AssetID, ReportingDay: r.ReportingDay,
			})
		}
		return nil
	}
	var err error
	if action.Own() {
		// The author's own costs: the exact authorship filter is the scope.
		err = s.transaction(ctx, scope, actor, member, org, action, func(_ pgx.Tx, queries *q.Queries) error {
			return list(queries, permissions.Reach{All: true})
		})
	} else if err = s.ready(scope, actor, member, org, action); err == nil {
		err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
			return access.WithinReach(func() (permissions.Reach, error) {
				return s.Authority.ExpenseReviewReachTx(ctx, tx, scope, actor, member)
			},
				func(reach permissions.Reach) error { return list(q.New(tx), reach) })
		})
	}
	if err != nil {
		return app.ReviewPage{}, err
	}
	return page, nil
}

func reviewSource(ctx context.Context, queries *q.Queries, scope kernel.OrgScope, actor organization.CompanyActor, member, id string, action app.ReviewAction) (q.ExpenseReviewSourceRow, error) {
	source, err := queries.ExpenseReviewSource(ctx, q.ExpenseReviewSourceParams{OrgID: scope.OrgID().String(), AccountID: actor.AccountID, Member: member, ExpenseID: id, Mine: action.Own()})
	if errors.Is(err, pgx.ErrNoRows) {
		return source, app.ErrNotFound
	}
	if err != nil {
		return source, err
	}
	if !source.ReceivedAt.Valid || source.ReceivedAt.InfinityModifier != pgtype.Finite || !audit.ValidID(source.AuthorEmployee) || !audit.ValidID(source.AuthorAccount) {
		return source, app.ErrUnavailable
	}
	if action.Own() && (source.AuthorAccount != actor.AccountID || source.AuthorMembership != member || source.AuthorEmployee != source.ActorEmployee) {
		return source, app.ErrNotFound
	}
	return source, nil
}

func reviewHistory(ctx context.Context, queries *q.Queries, org, id string, source q.ExpenseReviewSourceRow) ([]app.ReviewEntry, error) {
	rows, err := queries.ExpenseReviewHistory(ctx, q.ExpenseReviewHistoryParams{OrgID: org, ExpenseID: id})
	if err != nil {
		return nil, err
	}
	entries := make([]app.ReviewEntry, 1, len(rows)+1)
	entries[0] = app.ReviewEntry{
		ReviewStatus: app.ReviewStatus{Sequence: 1, Revision: 1, State: review.Submitted},
		Amounts:      app.Amounts{Category: source.Category, Payer: source.Payer, Paid: source.PaidCentavos, Company: source.CompanyCentavos},
		Kind:         review.Submit, RecordedAt: orgtime.FormatInstant(source.ReceivedAt.Time),
	}
	for _, r := range rows {
		if !r.RecordedAt.Valid || r.RecordedAt.InfinityModifier != pgtype.Finite {
			return nil, app.ErrUnavailable
		}
		entry := app.ReviewEntry{
			ReviewStatus: app.ReviewStatus{Sequence: r.Sequence, Revision: r.Revision, State: review.State(r.State)},
			Amounts:      app.Amounts{Category: r.Category, Payer: r.Payer, Paid: r.PaidCentavos, Company: r.CompanyCentavos},
			Kind:         review.Kind(r.Kind), Reason: r.Reason, RecordedAt: orgtime.FormatInstant(r.RecordedAt.Time),
		}
		// The row of an approval stores what it accepted. The share that it
		// judged is in the entry before it.
		if submitted := entries[len(entries)-1].Company; entry.Kind == review.Approve && entry.Company != submitted {
			entry.Approved, entry.Company = entry.Company, submitted
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (s ReviewStore) ReadReview(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, action app.ReviewAction, id string) (app.ReviewView, error) {
	if action.Write() {
		return app.ReviewView{}, review.ErrInvalid
	}
	var view app.ReviewView
	org := scope.OrgID().String()
	err := s.transaction(ctx, scope, actor, member, id, action, func(tx pgx.Tx, queries *q.Queries) error {
		source, err := reviewSource(ctx, queries, scope, actor, member, id, action)
		if err != nil {
			return err
		}
		history, err := reviewHistory(ctx, queries, org, id, source)
		if err != nil {
			return err
		}
		if _, err = app.ReplayReview(history); err != nil {
			return err
		}
		head := history[len(history)-1]
		view.ReviewItem = app.ReviewItem{ReviewStatus: head.ReviewStatus, Amounts: head.Amounts, Approved: head.Approved, ExpenseID: id, AssetID: source.AssetID, ReportingDay: source.ReportingDay}
		view.History = history
		if s.Trips != nil && !action.Own() {
			view.LinkedToTrip, err = s.Trips.HasTripTx(ctx, tx, scope, "expense", id)
			if err != nil {
				return err
			}
		}
		if s.Levels != nil && !action.Own() {
			levels, err := approvalSource(id, head)
			if err != nil {
				return err
			}
			pending := head.State == review.Submitted || head.State == review.InReview
			if view.Approvals, err = s.Levels.ReadTx(ctx, tx, scope, levels, member, pending, s.later(ctx, tx, scope, actor, member, id)); err != nil {
				return err
			}
		}
		links, err := queries.ExpenseReviewAttachments(ctx, q.ExpenseReviewAttachmentsParams{OrgID: org, ExpenseID: id})
		if err != nil {
			return err
		}
		view.Attachments = make([]app.ReviewAttachment, 0, len(links))
		for _, link := range links {
			view.Attachments = append(view.Attachments, app.ReviewAttachment{DocumentID: link.DocumentID, StorageState: link.StorageState})
		}
		if len(links) > 0 && !action.Own() {
			matches, err := queries.ExpenseReceiptMatches(ctx, q.ExpenseReceiptMatchesParams{OrgID: org, ExpenseID: id, RowLimit: reviewapp.ReceiptMatchLimit})
			if err != nil {
				return err
			}
			for _, m := range matches {
				view.ReceiptMatches = append(view.ReceiptMatches, reviewapp.ReceiptMatch(m))
			}
		}
		return nil
	})
	if err != nil {
		return app.ReviewView{}, err
	}
	return view, nil
}

// approvalSource is one version of an expense: the company's limits judge the
// share that its author submitted, whatever an approval accepts of it.
func approvalSource(id string, entry app.ReviewEntry) (reviewapp.ApprovalSource, error) {
	source := reviewapp.ApprovalSource{Kind: reviewapp.ExpenseApproval, ID: id, Revision: entry.Revision, Sequence: entry.Sequence}
	var err error
	if source.Amount, err = strconv.ParseInt(entry.Company, 10, 64); err != nil {
		return source, app.ErrUnavailable
	}
	if entry.Approved != "" {
		if source.Approved, err = strconv.ParseInt(entry.Approved, 10, 64); err != nil {
			return source, app.ErrUnavailable
		}
	}
	return source, nil
}

// later proves the right to approve after somebody else (B-BR-EMP-747).
func (s ReviewStore) later(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) reviewapp.LaterApproval {
	return func(people []string) (bool, error) {
		return s.Authority.LaterExpenseApprovalTx(ctx, tx, scope, actor, member, id, people)
	}
}

func (s ReviewStore) WriteReview(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, action app.ReviewAction, id, operation string, input app.ReviewInput) (app.ReviewStatus, bool, error) {
	if !audit.ValidID(operation) || !action.Write() || action == app.OwnResubmit && input.Decision != review.Resubmit || action == app.ReviewDecide && input.Decision.Role() != review.RoleReviewer {
		return app.ReviewStatus{}, false, review.ErrInvalid
	}
	org := scope.OrgID().String()
	data, err := json.Marshal([]any{1, org, id, member, input})
	if err != nil {
		return app.ReviewStatus{}, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(data)
	event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: reviewAction(input.Decision), TargetType: reviewTarget, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
	exception, cost := input.Exception != nil && input.Decision == review.Approve, budget.Source{Kind: budget.ExpenseSource, ID: id}
	if exception {
		if s.Budgets == nil {
			return app.ReviewStatus{}, false, app.ErrUnavailable
		}
		event.ReasonCode = budget.ExceptionReason
	}
	var result app.ReviewStatus
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, id, action, func(tx pgx.Tx, queries *q.Queries) error {
		source, err := reviewSource(ctx, queries, scope, actor, member, id, action)
		if err != nil {
			return err
		}
		allowed := true
		if s.Levels != nil && input.Decision == review.Approve {
			levels := reviewapp.ApprovalSource{Kind: reviewapp.ExpenseApproval, ID: id, Sequence: input.ExpectedSequence}
			if allowed, err = s.Levels.AllowedTx(ctx, tx, scope, levels, s.later(ctx, tx, scope, actor, member, id)); err != nil {
				return err
			}
		}
		var allowance budget.Allowance
		if exception {
			if allowance, err = s.Budgets.AllowTx(ctx, tx, scope, actor, member, cost); err != nil {
				return err
			}
		}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			history, err := reviewHistory(ctx, queries, org, id, source)
			if err != nil {
				return err
			}
			// An employee-paid DIRECT expense has no beneficiary other than
			// its author. Both identities use the current merged employee.
			author := review.Identity{Accounts: []string{source.AuthorAccount}, Memberships: []string{source.AuthorMembership}, Employees: []string{source.AuthorEmployee}}
			facts := review.Facts{Actor: review.Identity{Accounts: []string{actor.AccountID}, Memberships: []string{member}, Employees: []string{source.ActorEmployee}}, Author: author, Beneficiary: &author, Permitted: true}
			entry, err := app.ApplyDecision(history, facts, input)
			if err != nil {
				return err
			}
			period, err := s.Periods.StateForDayTx(ctx, tx, scope, source.ReportingDay)
			if err != nil || period.Day != source.ReportingDay || period.Validate() != nil {
				return app.ErrUnavailable
			}
			if !period.Writable() {
				return app.ErrPeriodLocked
			}
			if entry.Kind == review.Approve && s.Levels != nil {
				levels, err := approvalSource(id, entry)
				if err != nil {
					return err
				}
				levels.Sequence = input.ExpectedSequence
				if last, err := s.Levels.ApproveTx(ctx, tx, scope, levels, member, operation, entry.Reason, []byte("{}"), allowed); err != nil || !last {
					if err == nil && exception {
						return budget.ErrExceptionUnneeded
					}
					return err
				}
			}
			if exception {
				if err := s.Budgets.RecordTx(ctx, tx, scope, member, operation, allowance, cost, entry.Sequence, *input.Exception); err != nil {
					return err
				}
			}
			// Every total reads the company amount of the last entry, so the
			// approval stores the amount that it accepts (B-BR-EMP-751).
			company := entry.Company
			if entry.Approved != "" {
				company = entry.Approved
			}
			if err := queries.InsertExpenseReview(ctx, q.InsertExpenseReviewParams{
				OrgID: org, ExpenseID: id, ReviewSequence: entry.Sequence, Revision: entry.Revision, Kind: string(entry.Kind), State: string(entry.State), Reason: entry.Reason, Member: member, OperationID: operation,
				Category: entry.Category, Payer: entry.Payer, PaidCentavos: entry.Paid, CompanyCentavos: company,
			}); err != nil {
				return err
			}
			return reviewapp.TellDecisionTx(ctx, tx, scope, s.Notices, reviewapp.Decision{Record: reviewapp.ExpenseApproval, ID: id, Author: source.AuthorMembership, Operation: operation, Sequence: entry.Sequence, Kind: entry.Kind})
		})
		if err != nil {
			return err
		}
		row, err := queries.ReadExpenseDecision(ctx, q.ReadExpenseDecisionParams{OrgID: org, ExpenseID: id, OperationID: operation})
		if errors.Is(err, pgx.ErrNoRows) && s.Levels != nil && input.Decision == review.Approve {
			step, err := s.Levels.StepTx(ctx, tx, scope, reviewapp.ApprovalSource{Kind: reviewapp.ExpenseApproval, ID: id}, operation)
			result = app.ReviewStatus{Sequence: step.Sequence, Revision: step.Revision, State: review.InReview, ApprovalStep: step.Step}
			return err
		}
		if err != nil {
			return err
		}
		state, err := review.ParseState(row.State)
		if err != nil {
			return app.ErrUnavailable
		}
		result = app.ReviewStatus{Sequence: row.Sequence, Revision: row.Revision, State: state}
		return nil
	})
	if err != nil {
		if err = budgetpg.Refused(err); s.Budgets != nil {
			err = s.Budgets.Explain(ctx, scope, actor, member, cost, err)
		}
		return app.ReviewStatus{}, false, err
	}
	return result, replayed, nil
}
