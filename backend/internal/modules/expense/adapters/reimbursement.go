package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/expense"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	accesspg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

const (
	reimbursementTarget = "expense.reimbursement"
	reimbursementNotice = "exp.reimbursement.changed"
)

func reimbursementAction(kind app.EntryKind) string {
	return reimbursementTarget + "." + strings.ToLower(string(kind))
}

func ReimbursementAuditDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: reimbursementAction(app.Payment), TargetType: reimbursementTarget, Reasons: []string{advanceReason}},
		{Action: reimbursementAction(app.Reversal), TargetType: reimbursementTarget, Reasons: []string{advanceReason}},
	}
}

// ReimbursementNoticeKind tells the employee that something changed. The
// amount and the means stay in the employee's own list (B-BR-EMP-669).
func ReimbursementNoticeKind() notice.Kind {
	return notice.Kind{Name: reimbursementNotice, Templates: []string{reimbursementNotice}, Permission: string(app.ReimbursementPolicy(app.ReimbursementOwn).Permission),
		Params: map[string]notice.Param{"change": {Type: notice.ParamCode, Codes: []string{string(app.Payment), string(app.Reversal)}}}}
}

type ReimbursementAuthority interface {
	CheckReimbursementTx(context.Context, pgx.Tx, kernel.OrgScope, organization.CompanyActor, string, app.ReimbursementAction) error
}

type reimbursementNotices interface {
	RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notice.Request) ([]notice.Registered, error)
	Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error
}

// ReimbursementStore reads what approved employee-paid expenses still owe and
// appends the payments a person recorded, and keeps the advances that paid some
// of them and what the company owes its suppliers. It never moves money.
type ReimbursementStore struct {
	Pool      *pgxpool.Pool
	Authority ReimbursementAuthority
	Audit     auditing.TransactionRunner
	Notices   reimbursementNotices
}

func (s ReimbursementStore) transaction(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, action app.ReimbursementAction, run func(pgx.Tx, *q.Queries) error) error {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil || s.Notices == nil {
		return app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) {
		return app.ErrNotFound
	}
	return database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		check := func() error { return s.Authority.CheckReimbursementTx(ctx, tx, scope, actor, member, action) }
		if err := check(); err != nil {
			return err
		}
		if err := run(tx, q.New(tx)); err != nil {
			return err
		}
		if action != app.ReimbursementWrite {
			return check()
		}
		return nil
	})
}

func reimbursement(r q.ListReimbursementsRow) app.Reimbursement {
	return app.Reimbursement{ExpenseID: r.ExpenseID, Source: r.OriginKind, Category: r.Category, AssetID: r.AssetID, ReportingDay: r.ReportingDay,
		EmployeeID: r.EmployeeID, EmployeeName: r.EmployeeName, State: app.ReimbursementState(r.DueCentavos, r.PaidCentavos), Revision: r.Revision,
		Due: strconv.FormatInt(r.DueCentavos, 10), Paid: strconv.FormatInt(r.PaidCentavos, 10), Remaining: strconv.FormatInt(max(0, r.DueCentavos-r.PaidCentavos), 10)}
}

func (s ReimbursementStore) ListReimbursements(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, action app.ReimbursementAction, filter app.ReviewFilter) (app.ReimbursementPage, error) {
	if action == app.ReimbursementWrite || filter.Limit < 1 || filter.Limit > 100 || filter.AfterID != "" && !audit.ValidID(filter.AfterID) {
		return app.ReimbursementPage{}, review.ErrInvalid
	}
	org, mine := scope.OrgID().String(), action == app.ReimbursementOwn
	var page app.ReimbursementPage
	err := s.transaction(ctx, scope, actor, member, action, func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ListReimbursements(ctx, q.ListReimbursementsParams{OrgID: org, AfterID: filter.AfterID, Mine: mine, Member: member, History: filter.History, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		open, err := queries.OpenReimbursements(ctx, q.OpenReimbursementsParams{OrgID: org, Mine: mine, Member: member})
		if err != nil {
			return err
		}
		page = app.ReimbursementPage{Items: make([]app.Reimbursement, 0, min(len(rows), filter.Limit)), OpenRecords: open.Records, OpenCentavos: open.Centavos}
		for i, r := range rows {
			if i == filter.Limit {
				page.NextID = page.Items[i-1].ExpenseID
				break
			}
			page.Items = append(page.Items, reimbursement(r))
		}
		return nil
	})
	if err != nil {
		return app.ReimbursementPage{}, err
	}
	return page, nil
}

func readReimbursement(ctx context.Context, queries *q.Queries, org, account, id string) (q.ReadReimbursementRow, []app.ReimbursementEntry, error) {
	row, err := queries.ReadReimbursement(ctx, q.ReadReimbursementParams{OrgID: org, AccountID: account, ExpenseID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, nil, app.ErrNotFound
	}
	if err != nil {
		return row, nil, err
	}
	if !audit.ValidID(row.EmployeeID) {
		return row, nil, app.ErrUnavailable
	}
	stored, err := queries.ReimbursementEntries(ctx, q.ReimbursementEntriesParams{OrgID: org, ExpenseID: id})
	if err != nil {
		return row, nil, err
	}
	entries := make([]app.ReimbursementEntry, 0, len(stored))
	for _, e := range stored {
		if !e.RecordedAt.Valid || e.RecordedAt.InfinityModifier != pgtype.Finite {
			return row, nil, app.ErrUnavailable
		}
		entries = append(entries, app.ReimbursementEntry{ID: e.ID, Kind: app.EntryKind(e.Kind), Amount: strconv.FormatInt(e.AmountCentavos, 10), PaidOn: e.PaidOn,
			Method: e.Method, Note: e.Note, ReversedID: e.ReversedID, AdvanceID: e.AdvanceID, RecordedAt: orgtime.FormatInstant(e.RecordedAt.Time)})
	}
	return row, entries, nil
}

func (s ReimbursementStore) ReadReimbursement(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (app.ReimbursementView, error) {
	if !audit.ValidID(id) {
		return app.ReimbursementView{}, app.ErrNotFound
	}
	var view app.ReimbursementView
	err := s.transaction(ctx, scope, actor, member, app.ReimbursementRead, func(_ pgx.Tx, queries *q.Queries) error {
		row, entries, err := readReimbursement(ctx, queries, scope.OrgID().String(), actor.AccountID, id)
		if err != nil {
			return err
		}
		view = app.ReimbursementView{Entries: entries, Reimbursement: reimbursement(q.ListReimbursementsRow{ExpenseID: row.ExpenseID, OriginKind: row.OriginKind, Category: row.Category,
			AssetID: row.AssetID, ReportingDay: row.ReportingDay, EmployeeID: row.EmployeeID, EmployeeName: row.EmployeeName, DueCentavos: row.DueCentavos, PaidCentavos: row.PaidCentavos, Revision: row.Revision})}
		return nil
	})
	if err != nil {
		return app.ReimbursementView{}, err
	}
	return view, nil
}

// RecordReimbursement appends one payment or reversal once per operation and
// returns the revision it produced.
func (s ReimbursementStore) RecordReimbursement(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, input app.PaymentInput) (int64, bool, error) {
	if !audit.ValidID(id) {
		return 0, false, app.ErrNotFound
	}
	if !audit.ValidID(operation) || input.ReversedID != "" && !audit.ValidID(input.ReversedID) {
		return 0, false, review.ErrInvalid
	}
	org, kind := scope.OrgID().String(), app.Payment
	if input.ReversedID != "" {
		kind = app.Reversal
	}
	data, err := json.Marshal([]any{1, org, id, member, input})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(data)
	record := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: reimbursementAction(kind), TargetType: reimbursementTarget, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
	var revision int64
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, app.ReimbursementWrite, func(tx pgx.Tx, queries *q.Queries) error {
		if err := reimbursedByDelegate(ctx, tx, queries, scope, actor.AccountID, id); err != nil {
			return err
		}
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, record, func(ctx context.Context, tx pgx.Tx) error {
			row, entries, err := readReimbursement(ctx, queries, org, actor.AccountID, id)
			if err != nil {
				return err
			}
			if err := appendReimbursement(ctx, queries, org, member, operation, row, entries, input); err != nil {
				return err
			}
			return s.tell(ctx, tx, scope, event.Event{ID: operation, Name: reimbursementNotice, TargetType: reimbursementTarget, TargetID: id, Revision: row.Revision + 1},
				"reimbursement:"+operation, row.EmployeeMember, string(kind))
		})
		if err != nil {
			return err
		}
		revision, err = queries.ReimbursementEntryRevision(ctx, q.ReimbursementEntryRevisionParams{OrgID: org, ExpenseID: id, ID: operation})
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return revision, replayed, nil
}

// appendReimbursement judges one payment or reversal by the locked state of its
// cost and stores it.
func appendReimbursement(ctx context.Context, queries *q.Queries, org, member, operation string, row q.ReadReimbursementRow, entries []app.ReimbursementEntry, input app.PaymentInput) error {
	kind, amount, err := app.ReimbursementFacts{Due: row.DueCentavos, Paid: row.PaidCentavos, Revision: row.Revision, ReportingDay: row.ReportingDay, Today: row.Today, Own: row.Own, Entries: entries}.Admit(input)
	if err != nil {
		return err
	}
	entry := q.InsertReimbursementEntryParams{OrgID: org, ExpenseID: row.ExpenseID, EntrySequence: row.Revision, ID: operation, Kind: string(kind), AmountCentavos: amount,
		PaidOn: input.PaidOn, Method: input.Method, Note: input.Note, ReversedID: input.ReversedID, Member: member}
	if kind == app.Reversal {
		// The store copies both from the reversed payment.
		entry.PaidOn, entry.Method = row.Today, "OTHER"
	}
	return queries.InsertReimbursementEntry(ctx, entry)
}

// reimbursedByDelegate refuses to pay the person behind a delegation
// (B-BR-EMP-725). It runs before the audit event, which names the delegation.
func reimbursedByDelegate(ctx context.Context, tx pgx.Tx, queries *q.Queries, scope kernel.OrgScope, account, id string) error {
	noted, err := accesspg.NotedDelegationTx(ctx, tx)
	if err != nil || noted == "" {
		return err
	}
	row, _, err := readReimbursement(ctx, queries, scope.OrgID().String(), account, id)
	if err != nil {
		return err
	}
	return delegatedByOthers(ctx, tx, scope, id, row.EmployeeID)
}

// delegatedByOthers drops the delegations of whoever has a part in the record
// and refuses the command when none is left.
func delegatedByOthers(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, record string, people ...string) error {
	free, err := accesspg.SettleDelegationsTx(ctx, tx, scope, record, people...)
	if err != nil {
		return err
	}
	if !free {
		return review.ErrSelfApproval
	}
	return nil
}

// tell asks for one notice to the employee. Without an active membership
// nobody can read it and the entry stands. The kind is the name of the event.
func (s ReimbursementStore) tell(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, source event.Event, key, member, change string) error {
	if member == "" {
		return nil
	}
	if _, err := s.Notices.RequestTx(ctx, tx, scope, source, []notice.Request{{Key: key, Kind: source.Name, Template: source.Name,
		Params: map[string]string{"change": change}, Recipients: []string{member}}}); err != nil {
		return err
	}
	return s.Notices.Dispatch(ctx, scope, tx, source)
}
