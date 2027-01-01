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

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/expense"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	advanceTarget = "expense.advance"
	advanceNotice = "exp.advance.changed"
	// advanceReason marks a payment, or its reversal, that an advance made.
	advanceReason = "advance"
)

func advanceAction(kind app.AdvanceKind) string {
	return advanceTarget + "." + strings.ToLower(string(kind))
}

// AdvanceAuditDefinitions has no settlement: it is the payment of a
// reimbursement and is audited as one, with its own reason.
func AdvanceAuditDefinitions() []audit.Definition {
	return []audit.Definition{
		{Action: advanceAction(app.Given), TargetType: advanceTarget},
		{Action: advanceTarget + ".proposed", TargetType: advanceTarget},
		{Action: advanceTarget + ".declined", TargetType: advanceTarget},
		{Action: advanceAction(app.Returned), TargetType: advanceTarget},
		{Action: advanceAction(app.AdvanceReversal), TargetType: advanceTarget},
	}
}

// AdvanceNoticeKind tells the employee that something changed. The amount and
// the texts stay in the employee's own list (B-BR-EMP-778).
func AdvanceNoticeKind() notice.Kind {
	return notice.Kind{Name: advanceNotice, Templates: []string{advanceNotice}, Permission: string(app.ReimbursementPolicy(app.ReimbursementOwn).Permission),
		Params: map[string]notice.Param{"change": {Type: notice.ParamCode, Codes: []string{string(app.Given), string(app.Settlement), string(app.Returned), string(app.AdvanceReversal)}}}}
}

func advance(r q.ListAdvancesRow) app.Advance {
	text := func(n int64) string { return strconv.FormatInt(n, 10) }
	return app.Advance{ID: r.AdvanceID, EmployeeID: r.EmployeeID, EmployeeName: r.EmployeeName, GivenOn: r.GivenOn, State: app.StateOfAdvance(r.GivenCentavos, r.OpenCentavos),
		Revision: r.Revision, Given: text(r.GivenCentavos), Settled: text(r.SettledCentavos), Returned: text(r.ReturnedCentavos), Open: text(r.OpenCentavos), EmployeeOpen: r.EmployeeOpenCentavos}
}

// advanceEntries reads the history of each advance, oldest entry first.
func advanceEntries(ctx context.Context, queries *q.Queries, org string, ids ...string) (map[string][]app.AdvanceEntry, error) {
	stored, err := queries.AdvanceEntries(ctx, q.AdvanceEntriesParams{OrgID: org, Advances: ids})
	if err != nil {
		return nil, err
	}
	entries := make(map[string][]app.AdvanceEntry, len(ids))
	for _, e := range stored {
		if !e.RecordedAt.Valid || e.RecordedAt.InfinityModifier != pgtype.Finite {
			return nil, app.ErrUnavailable
		}
		entries[e.AdvanceID] = append(entries[e.AdvanceID], app.AdvanceEntry{ID: e.ID, Kind: app.AdvanceKind(e.Kind), Part: app.AdvanceKind(e.Part), Amount: strconv.FormatInt(e.AmountCentavos, 10),
			HappenedOn: e.HappenedOn, Method: e.Method, Note: e.Note, ReversedID: e.ReversedID, ExpenseID: e.ExpenseID, Category: e.Category, ReportingDay: e.ReportingDay,
			RecordedAt: orgtime.FormatInstant(e.RecordedAt.Time)})
	}
	return entries, nil
}

func (s ReimbursementStore) ListAdvances(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, action app.ReimbursementAction, filter app.ReviewFilter) (app.AdvancePage, error) {
	if action == app.ReimbursementWrite || filter.Limit < 1 || filter.Limit > 100 || filter.AfterID != "" && !audit.ValidID(filter.AfterID) {
		return app.AdvancePage{}, review.ErrInvalid
	}
	org, mine := scope.OrgID().String(), action == app.ReimbursementOwn
	var page app.AdvancePage
	err := s.transaction(ctx, scope, actor, member, action, func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ListAdvances(ctx, q.ListAdvancesParams{OrgID: org, AfterID: filter.AfterID, Mine: mine, Member: member, History: filter.History, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		open, err := queries.OpenAdvances(ctx, q.OpenAdvancesParams{OrgID: org, Mine: mine, Member: member})
		if err != nil {
			return err
		}
		page = app.AdvancePage{Items: make([]app.Advance, 0, min(len(rows), filter.Limit)), OpenRecords: open.Records, OpenCentavos: open.Centavos}
		for i, r := range rows {
			if i == filter.Limit {
				page.NextID = page.Items[i-1].ID
				break
			}
			page.Items = append(page.Items, advance(r))
		}
		if !mine || len(page.Items) == 0 {
			return nil
		}
		ids := make([]string, len(page.Items))
		for i, item := range page.Items {
			ids[i] = item.ID
		}
		entries, err := advanceEntries(ctx, queries, org, ids...)
		for i := range page.Items {
			page.Items[i].Entries = entries[page.Items[i].ID]
		}
		return err
	})
	if err != nil {
		return app.AdvancePage{}, err
	}
	return page, nil
}

func readAdvance(ctx context.Context, queries *q.Queries, org, id string) (app.Advance, q.ReadAdvanceRow, error) {
	row, err := queries.ReadAdvance(ctx, q.ReadAdvanceParams{OrgID: org, AdvanceID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Advance{}, row, app.ErrNotFound
	}
	if err != nil {
		return app.Advance{}, row, err
	}
	if !audit.ValidID(row.EmployeeID) {
		return app.Advance{}, row, app.ErrUnavailable
	}
	entries, err := advanceEntries(ctx, queries, org, id)
	if err != nil {
		return app.Advance{}, row, err
	}
	view := advance(q.ListAdvancesRow(row))
	view.Entries = entries[id]
	return view, row, nil
}

func (s ReimbursementStore) ReadAdvance(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (app.AdvanceView, error) {
	return s.advanceView(ctx, scope, actor, member, id, app.ReimbursementRead)
}
func (s ReimbursementStore) ReadOwnAdvance(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (app.AdvanceView, error) {
	return s.advanceView(ctx, scope, actor, member, id, app.ReimbursementOwn)
}
func (s ReimbursementStore) advanceView(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string, action app.ReimbursementAction) (app.AdvanceView, error) {
	if !audit.ValidID(id) {
		return app.AdvanceView{}, app.ErrNotFound
	}
	var view app.AdvanceView
	err := s.transaction(ctx, scope, actor, member, action, func(_ pgx.Tx, queries *q.Queries) error {
		org := scope.OrgID().String()
		found, row, err := readAdvance(ctx, queries, org, id)
		if err != nil {
			return err
		}
		if action == app.ReimbursementOwn {
			if err := ownAdvance(ctx, queries, org, member, actor.AccountID, row.EmployeeID); err != nil {
				return err
			}
		}
		view = app.AdvanceView{Advance: found, Costs: []app.AdvanceCost{}}
		proposals, err := queries.AdvanceProposals(ctx, q.AdvanceProposalsParams{OrgID: org, AdvanceID: id})
		if err != nil {
			return err
		}
		for _, v := range proposals {
			view.Proposals = append(view.Proposals, app.AdvanceProposal{ID: v.ID, ExpenseID: v.ExpenseID, Amount: v.Amount, AdvanceRevision: v.AdvanceRevision, ExpenseRevision: v.ExpenseRevision, State: v.Status})
		}
		if row.OpenCentavos == 0 {
			return nil
		}
		costs, err := queries.AdvanceCosts(ctx, q.AdvanceCostsParams{OrgID: org, EmployeeID: row.EmployeeID, RowLimit: app.MaxAdvanceCosts + 1})
		if err != nil {
			return err
		}
		view.MoreCosts = len(costs) > app.MaxAdvanceCosts
		for _, c := range costs[:min(len(costs), app.MaxAdvanceCosts)] {
			view.Costs = append(view.Costs, app.AdvanceCost{ExpenseID: c.ExpenseID, Category: c.Category, ReportingDay: c.ReportingDay, Remaining: strconv.FormatInt(c.RemainingCentavos, 10), Revision: c.Revision})
		}
		return nil
	})
	if err != nil {
		return app.AdvanceView{}, err
	}
	return view, nil
}

func advanceIDs(id, operation string, in app.AdvanceInput) error {
	named := map[app.AdvanceKind]string{app.Given: in.EmployeeID, app.Settlement: in.ExpenseID, app.Returned: operation, app.AdvanceReversal: in.ReversedID}[in.Kind]
	switch {
	case !audit.ValidID(id):
		return app.ErrNotFound
	case !audit.ValidID(operation) || !audit.ValidID(named):
		return review.ErrInvalid
	}
	return nil
}

// RecordAdvance appends one entry once per operation and returns the revision
// it produced. A settlement and its reversal are entries of the reimbursement:
// they are written, audited and bounded there, and the advance only names them.
func (s ReimbursementStore) RecordAdvance(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, in app.AdvanceInput) (int64, bool, error) {
	if in.Kind == app.Given {
		id = operation
	}
	if in.ProposalID != "" && (in.Kind != app.Settlement || !audit.ValidID(in.ProposalID)) {
		return 0, false, review.ErrInvalid
	}
	if err := advanceIDs(id, operation, in); err != nil {
		return 0, false, err
	}
	org := scope.OrgID().String()
	data, err := json.Marshal([]any{1, org, id, member, in})
	if err != nil {
		return 0, false, app.ErrUnavailable
	}
	hash := sha256.Sum256(data)
	record := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: advanceAction(in.Kind), TargetType: advanceTarget, TargetID: id, RequestHash: hex.EncodeToString(hash[:])}
	var revision int64
	var replayed bool
	err = s.transaction(ctx, scope, actor, member, app.ReimbursementWrite, func(tx pgx.Tx, queries *q.Queries) error {
		// The authority check holds the organization, so nothing below can change
		// until the commit.
		var facts app.AdvanceFacts
		employee, cost := in.EmployeeID, in.ExpenseID
		if in.Kind != app.Given {
			held, row, err := readAdvance(ctx, queries, org, id)
			if err != nil {
				return err
			}
			facts = app.AdvanceFacts{Given: row.GivenCentavos, Open: row.OpenCentavos, Revision: row.Revision, GivenOn: row.GivenOn, Entries: held.Entries}
			employee = row.EmployeeID
			if undone, ok := facts.Entry(in.ReversedID); ok && undone.Kind == app.Settlement {
				cost = undone.ExpenseID
			}
		}
		person, err := queries.AdvanceEmployee(ctx, q.AdvanceEmployeeParams{OrgID: org, AccountID: actor.AccountID, EmployeeID: employee})
		if errors.Is(err, pgx.ErrNoRows) {
			return review.ErrInvalid
		}
		if err != nil {
			return err
		}
		facts.Today, facts.Own, facts.Active = person.Today, person.Own, person.Active
		var owed q.ReadReimbursementRow
		var payments []app.ReimbursementEntry
		subject, people := id, []string{person.EmployeeID}
		if cost != "" {
			owed, payments, err = readReimbursement(ctx, queries, org, actor.AccountID, cost)
			if errors.Is(err, app.ErrNotFound) {
				return review.ErrInvalid
			}
			if err != nil {
				return err
			}
			kind := app.Payment
			if in.Kind == app.AdvanceReversal {
				kind = app.Reversal
			}
			record.Action, record.TargetType, record.TargetID, record.ReasonCode = reimbursementAction(kind), reimbursementTarget, cost, advanceReason
			subject, people = cost, append(people, owed.EmployeeID)
		}
		if err := delegatedByOthers(ctx, tx, scope, subject, people...); err != nil {
			return err
		}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, record, func(ctx context.Context, tx pgx.Tx) error {
			amount, err := facts.Admit(in)
			if err != nil {
				return err
			}
			if cost != "" {
				if in.Kind == app.Settlement && owed.EmployeeID != person.EmployeeID {
					return review.ErrInvalid
				}
				payment := app.PaymentInput{Revision: in.ExpenseRevision, Amount: in.Amount, PaidOn: owed.Today, Method: "OTHER", Note: in.Note}
				if in.Kind == app.AdvanceReversal {
					payment = app.PaymentInput{Revision: owed.Revision, ReversedID: in.ReversedID, Note: in.Note}
				}
				if err := appendReimbursement(ctx, queries, org, member, operation, owed, payments, payment); err != nil {
					return err
				}
			}
			if cost == "" || in.Kind == app.Settlement {
				entry := q.InsertAdvanceEntryParams{OrgID: org, ID: operation, AdvanceID: id, Kind: string(in.Kind), ReversedID: in.ReversedID, AmountCentavos: amount,
					HappenedOn: in.Day, Method: in.Method, Note: in.Note, Member: member}
				switch in.Kind {
				case app.Given:
					entry.EmployeeID = person.EmployeeID
				case app.Settlement:
					// The store copies the rest from the payment.
					entry.PaymentID, entry.HappenedOn, entry.Method = operation, person.Today, "OTHER"
				case app.AdvanceReversal:
					// The store copies both from the reversed entry.
					entry.HappenedOn, entry.Method = person.Today, "OTHER"
				}
				if err := queries.InsertAdvanceEntry(ctx, entry); err != nil {
					return err
				}
			}
			if in.ProposalID != "" {
				if err := decideProposal(ctx, queries, org, member, id, operation, in, amount, true); err != nil {
					return err
				}
			}
			return s.tell(ctx, tx, scope, event.Event{ID: operation, Name: advanceNotice, TargetType: advanceTarget, TargetID: id, Revision: facts.Revision + 1},
				"advance:"+operation, person.EmployeeMember, string(in.Kind))
		})
		if err != nil {
			return err
		}
		revision, err = queries.AdvanceEntryRevision(ctx, q.AdvanceEntryRevisionParams{OrgID: org, AdvanceID: id, ID: operation})
		return err
	})
	if err != nil {
		return 0, false, err
	}
	return revision, replayed, nil
}
