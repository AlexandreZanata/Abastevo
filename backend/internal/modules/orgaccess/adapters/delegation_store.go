package adapters

import (
	"context"
	"errors"
	"slices"
	"time"

	qaccess "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgaccess"
	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgdelegation"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	delegationTarget  = "delegation"
	delegationCreated = "auth.delegation.created"
	delegationEnded   = "auth.delegation.ended"
	delegationNotice  = "auth.delegation.changed"
	// Bounds of the choices one answer carries; the search narrows people.
	substituteLimit = 50
	placeLimit      = 200
)

func DelegationAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: delegationCreated, TargetType: delegationTarget}, {Action: delegationEnded, TargetType: delegationTarget}}
}

// DelegationNoticeKind tells the other person that a role was passed to them
// or that it ended. It needs no permission: a driver can be the substitute.
func DelegationNoticeKind() notice.Kind {
	roles := make([]string, 0, 4)
	for _, role := range d.DelegableRoles() {
		roles = append(roles, string(role))
	}
	return notice.Kind{Name: delegationNotice, Templates: []string{delegationNotice}, Mandatory: true,
		Params: map[string]notice.Param{"change": {Type: notice.ParamCode, Codes: []string{"GIVEN", "ENDED"}}, "role": {Type: notice.ParamCode, Codes: roles}}}
}

type delegationNotices interface {
	RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notice.Request) ([]notice.Registered, error)
	Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error
}

// DelegationStore keeps what was passed. It never grants: the two authority
// queries read the same rows together with the assignment behind them.
type DelegationStore struct {
	Pool      *pgxpool.Pool
	Authority app.DelegationAuthority
	Audit     auditing.TransactionRunner
	Notices   delegationNotices
}

var _ app.DelegationRepository = (*DelegationStore)(nil)

func delegationError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	for _, known := range []error{d.ErrDelegationInvalid, d.ErrDelegationExceeds, d.ErrDelegationSelf, d.ErrDelegationTooLong, d.ErrDelegationNotFound, d.ErrDelegationConflict, app.ErrDelegationInactive} {
		if errors.Is(err, known) {
			return known
		}
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23505":
			return d.ErrDelegationConflict
		case "23503":
			return d.ErrDelegationNotFound
		case "23514":
			return d.ErrDelegationInvalid
		}
	}
	return roleStoreError(ctx, err)
}

func (s *DelegationStore) run(ctx context.Context, scope kernel.OrgScope, a app.CompanyActor, member string, work func(pgx.Tx, *q.Queries) error) error {
	if err := roleCall(scope, a, member); err != nil {
		return err
	}
	if s == nil || s.Pool == nil || s.Authority == nil || s.Audit == nil || s.Notices == nil {
		return app.ErrUnavailable
	}
	return delegationError(ctx, database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error { return work(tx, q.New(tx)) }))
}

// lockPeople takes both accounts in order before the root lock of the current
// authority, the order of every change of access. The actor's row is the one
// the authority locks for update.
func (s *DelegationStore) lockPeople(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, account, substitute string) error {
	queries := qaccess.New(tx)
	other, err := queries.AssignmentAccount(ctx, qaccess.AssignmentAccountParams{OrgID: scope.OrgID().String(), MembershipID: substitute})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	ids := []string{account}
	if other != "" {
		ids = append(ids, other)
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if id == account {
			err = queries.LockOwnerAccount(ctx, id)
		} else {
			err = queries.LockAssignmentAccount(ctx, id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *DelegationStore) CreateDelegation(ctx context.Context, scope kernel.OrgScope, a app.CompanyActor, member string, in app.DelegationCreateInput) (app.DelegationResult, error) {
	if err := in.Validate(scope); err != nil {
		return app.DelegationResult{}, err
	}
	var result app.DelegationResult
	err := s.run(ctx, scope, a, member, func(tx pgx.Tx, queries *q.Queries) error {
		if err := s.lockPeople(ctx, tx, scope, a.AccountID, in.MembershipID); err != nil {
			return err
		}
		facts, err := s.Authority.CheckDelegationTx(ctx, tx, scope, a, member, app.DelegationCreate)
		if err != nil {
			return err
		}
		org, digest := scope.OrgID().String(), in.Digest(scope)
		command := audit.Event{OperationID: in.OperationID, ActorID: a.AccountID, Action: delegationCreated, TargetType: delegationTarget, TargetID: in.OperationID, RequestHash: digest}
		result.Replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, command, func(ctx context.Context, tx pgx.Tx) error {
			from, err := facts.Admit(scope, member, in)
			if err != nil {
				return err
			}
			active, err := queries.DelegationTarget(ctx, q.DelegationTargetParams{OrgID: org, Member: in.MembershipID})
			if errors.Is(err, pgx.ErrNoRows) {
				return d.ErrDelegationNotFound
			}
			if err != nil {
				return err
			}
			if !active {
				return app.ErrDelegationInactive
			}
			if err := queries.InsertDelegation(ctx, q.InsertDelegationParams{OrgID: org, ID: in.OperationID, SourceAssignmentID: in.AssignmentID, Delegator: member, Delegate: in.MembershipID,
				Role: string(in.Role), ScopeType: string(in.Scope), ScopeTarget: in.TargetID, ValidFrom: stamp(from), ValidTo: stamp(in.ValidTo), Reason: in.Reason, RequestHash: digest}); err != nil {
				return err
			}
			return s.tell(ctx, tx, scope, in.OperationID, in.OperationID, 1, "GIVEN", in.Role, []string{in.MembershipID})
		})
		if err != nil {
			return err
		}
		result.Delegation, err = s.one(ctx, queries, scope, member, in.OperationID, facts)
		return err
	})
	if err != nil {
		return app.DelegationResult{}, err
	}
	return result, nil
}

func (s *DelegationStore) EndDelegation(ctx context.Context, scope kernel.OrgScope, a app.CompanyActor, member string, in app.DelegationEndInput) (app.DelegationResult, error) {
	if err := in.Validate(); err != nil {
		return app.DelegationResult{}, err
	}
	var result app.DelegationResult
	err := s.run(ctx, scope, a, member, func(tx pgx.Tx, queries *q.Queries) error {
		// The authority takes the root lock that every use of a right to
		// write also takes: after this commits, no later decision sees it.
		facts, err := s.Authority.CheckDelegationTx(ctx, tx, scope, a, member, app.DelegationEnd)
		if err != nil {
			return err
		}
		org := scope.OrgID().String()
		command := audit.Event{OperationID: in.OperationID, ActorID: a.AccountID, Action: delegationEnded, TargetType: delegationTarget, TargetID: in.DelegationID, RequestHash: in.Digest(scope)}
		result.Replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, command, func(ctx context.Context, tx pgx.Tx) error {
			row, err := queries.LockDelegation(ctx, q.LockDelegationParams{OrgID: org, ID: in.DelegationID})
			if errors.Is(err, pgx.ErrNoRows) {
				return d.ErrDelegationNotFound
			}
			if err != nil {
				return err
			}
			if row.Delegator != member && !facts.AssignsRoles(scope, member) {
				if row.Delegate == member {
					return d.ErrDelegationExceeds
				}
				return d.ErrDelegationNotFound
			}
			if row.Revision != in.ExpectedRevision {
				return d.ErrDelegationConflict
			}
			changed, err := queries.EndDelegation(ctx, q.EndDelegationParams{OrgID: org, ID: in.DelegationID, Expected: in.ExpectedRevision, Member: member, OperationID: in.OperationID})
			if err != nil {
				return err
			}
			if changed != 1 {
				return d.ErrDelegationConflict
			}
			others := slices.DeleteFunc([]string{row.Delegator, row.Delegate}, func(id string) bool { return id == member })
			return s.tell(ctx, tx, scope, in.OperationID, in.DelegationID, in.ExpectedRevision+1, "ENDED", d.Role(row.Role), others)
		})
		if err != nil {
			return err
		}
		result.Delegation, err = s.one(ctx, queries, scope, member, in.DelegationID, facts)
		return err
	})
	if err != nil {
		return app.DelegationResult{}, err
	}
	return result, nil
}

func (s *DelegationStore) tell(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, operation, id string, revision int64, change string, role d.Role, people []string) error {
	source := event.Event{ID: operation, Name: delegationNotice, TargetType: delegationTarget, TargetID: id, Revision: revision}
	if _, err := s.Notices.RequestTx(ctx, tx, scope, source, []notice.Request{{Key: "delegation:" + operation, Kind: delegationNotice, Template: delegationNotice,
		Params: map[string]string{"change": change, "role": string(role)}, Recipients: people}}); err != nil {
		return err
	}
	return s.Notices.Dispatch(ctx, scope, tx, source)
}

func (s *DelegationStore) one(ctx context.Context, queries *q.Queries, scope kernel.OrgScope, member, id string, facts app.DelegationFacts) (app.DelegationView, error) {
	rows, err := queries.Delegations(ctx, q.DelegationsParams{OrgID: scope.OrgID().String(), Everyone: true, Member: member, ID: id, History: true, RowLimit: 1})
	if err != nil {
		return app.DelegationView{}, err
	}
	if len(rows) != 1 {
		return app.DelegationView{}, d.ErrDelegationNotFound
	}
	return delegationView(scope, rows[0], member, facts.AssignsRoles(scope, member))
}

func (s *DelegationStore) ListDelegations(ctx context.Context, scope kernel.OrgScope, a app.CompanyActor, member string, filter app.DelegationFilter) (app.DelegationPage, error) {
	if err := filter.Validate(); err != nil {
		return app.DelegationPage{}, err
	}
	var page app.DelegationPage
	err := s.run(ctx, scope, a, member, func(tx pgx.Tx, queries *q.Queries) error {
		facts, err := s.Authority.CheckDelegationTx(ctx, tx, scope, a, member, app.DelegationList)
		if err != nil {
			return err
		}
		everyone := facts.AssignsRoles(scope, member)
		rows, err := queries.Delegations(ctx, q.DelegationsParams{OrgID: scope.OrgID().String(), Everyone: everyone, Member: member, History: filter.History, AfterID: filter.AfterID, RowLimit: int32(filter.Limit) + 1})
		if err != nil {
			return err
		}
		if len(rows) > filter.Limit {
			rows = rows[:filter.Limit]
			page.NextID = rows[filter.Limit-1].ID
		}
		page.At = facts.Now
		page.Delegations = make([]app.DelegationView, 0, len(rows))
		for _, row := range rows {
			view, err := delegationView(scope, row, member, everyone)
			if err != nil {
				return err
			}
			page.Delegations = append(page.Delegations, view)
		}
		if filter.Options {
			page.Options, err = delegationOptions(ctx, queries, scope, member, facts, filter.Search)
		}
		return err
	})
	if err != nil {
		return app.DelegationPage{}, err
	}
	return page, nil
}

func delegationOptions(ctx context.Context, queries *q.Queries, scope kernel.OrgScope, member string, facts app.DelegationFacts, search string) (*app.DelegationOptions, error) {
	sources, err := facts.Sources(scope, member)
	if err != nil {
		return nil, err
	}
	options := &app.DelegationOptions{MaximumDays: min(facts.MaximumDays, d.MaximumDelegationDays), Sources: sources}
	org := scope.OrgID().String()
	everywhere, targets := false, []string{}
	for _, source := range sources {
		if source.Scope == d.OrgScope {
			everywhere = true
		} else {
			targets = append(targets, source.TargetID)
		}
	}
	places, err := queries.DelegationPlaces(ctx, q.DelegationPlacesParams{OrgID: org, EveryUnit: everywhere, Targets: targets, RowLimit: placeLimit})
	if err != nil {
		return nil, err
	}
	for _, place := range places {
		for i := range sources {
			if string(sources[i].Scope) == place.Kind && sources[i].TargetID == place.ID {
				sources[i].ScopeName = place.Name
			}
		}
		if everywhere && place.Kind == string(d.UnitScope) {
			options.Units = append(options.Units, app.DelegationPlace{ID: place.ID, Name: place.Name})
		}
	}
	people, err := queries.DelegationSubstitutes(ctx, q.DelegationSubstitutesParams{OrgID: org, Member: member, Search: search, RowLimit: substituteLimit + 1})
	if err != nil {
		return nil, err
	}
	if options.MoreSubstitutes = len(people) > substituteLimit; options.MoreSubstitutes {
		people = people[:substituteLimit]
	}
	for _, person := range people {
		options.Substitutes = append(options.Substitutes, app.DelegationPerson{MembershipID: person.ID, Name: person.Name})
	}
	return options, nil
}

func delegationView(scope kernel.OrgScope, row q.DelegationsRow, member string, assigner bool) (app.DelegationView, error) {
	if !row.ValidFrom.Valid || !row.ValidTo.Valid || !row.CreatedAt.Valid || !row.Now.Valid {
		return app.DelegationView{}, app.ErrUnavailable
	}
	var ended time.Time
	if row.EndedAt.Valid {
		ended = row.EndedAt.Time.UTC()
	}
	// The domain decides what the assignment behind it contains today.
	contained := d.WithinDelegation(d.DelegationOrigin{Role: d.Role(row.SourceRole), Scope: d.ScopeType(row.SourceScope), TargetID: row.SourceTarget}, d.Role(row.Role), d.ScopeType(row.ScopeType), row.ScopeTarget)
	state := app.StateAt(row.ValidFrom.Time, row.ValidTo.Time, ended, row.Now.Time, row.Standing && contained)
	return app.DelegationView{ID: row.ID, Delegator: app.DelegationPerson{MembershipID: row.Delegator, Name: row.DelegatorName}, Delegate: app.DelegationPerson{MembershipID: row.Delegate, Name: row.DelegateName},
		Role: d.Role(row.Role), Scope: d.ScopeType(row.ScopeType), TargetID: row.ScopeTarget, ScopeName: row.ScopeName, Reason: row.Reason, ValidFrom: row.ValidFrom.Time.UTC(), ValidTo: row.ValidTo.Time.UTC(),
		CreatedAt: row.CreatedAt.Time.UTC(), EndedAt: ended, Revision: row.Revision, State: state, Endable: state != app.DelegationEnded && (assigner || row.Delegator == member)}, nil
}
