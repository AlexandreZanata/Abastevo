package adapters

import (
	"context"
	"errors"
	"sync"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	memberd "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// contextCapability is the advisory, non-locking current capability read.
// A context read never takes the capability write/intake lock.
type contextCapability interface {
	StateTx(context.Context, pgx.Tx, kernel.OrgScope, string) (capability.State, error)
}

type contextPlans interface {
	PlanCapabilityDBTX(context.Context, database.OrgDBTX, kernel.OrgScope, string) (bool, bool, error)
}

type AccountContextStore struct {
	Pool         *pgxpool.Pool
	Memberships  members.TransactionRepository
	Roles        access.TransactionRepository
	Capabilities contextCapability
	Plans        contextPlans
	Settings     app.SettingsIntakeRepository
}

// suspendedNoticeLimit bounds the names of suspended memberships in one list.
const suspendedNoticeLimit = 20

var _ app.AccountContextReader = (*AccountContextStore)(nil)

func (s *AccountContextStore) ready() bool {
	return s != nil && s.Pool != nil && s.Memberships != nil && s.Roles != nil && s.Capabilities != nil && s.Settings != nil
}
func contextError(e error) error {
	if errors.Is(e, pgx.ErrNoRows) || errors.Is(e, members.ErrNotFound) {
		return app.ErrNotFound
	}
	for _, known := range []error{app.ErrNotFound, app.ErrUnauthenticated, app.ErrUnavailable, capability.ErrEntitlementRequired} {
		if errors.Is(e, known) {
			return known
		}
	}
	return app.ErrUnavailable
}
func contextProof(ctx context.Context, tx pgx.Tx, actor app.CompanyActor) (bool, error) {
	row, e := q.New(tx).ContextProof(ctx, q.ContextProofParams{AccountID: actor.AccountID, SessionID: actor.SessionID})
	if errors.Is(e, pgx.ErrNoRows) {
		return false, app.ErrUnauthenticated
	}
	return row, e
}
func contextAccount(ctx context.Context, tx pgx.Tx, actor app.CompanyActor) error {
	if actor.Validate() != nil {
		return app.ErrUnauthenticated
	}
	row, e := q.New(tx).ShareLegalAccount(ctx, actor.AccountID)
	if errors.Is(e, pgx.ErrNoRows) {
		return app.ErrUnauthenticated
	}
	if e != nil {
		return e
	}
	if row.Status != "active" || row.ManagedOrg != "" || row.DeletionPending {
		return app.ErrUnauthenticated
	}
	_, e = contextProof(ctx, tx, actor)
	return e
}
func contextScope(ctx context.Context, tx pgx.Tx, org string) (kernel.OrgScope, error) {
	id, e := kernel.ParseOrgID(org)
	if e != nil || id.String() != org {
		return kernel.OrgScope{}, app.ErrNotFound
	}
	scope, e := kernel.NewOrgScope(id)
	if e != nil {
		return kernel.OrgScope{}, e
	}
	if _, e = tx.Exec(ctx, `SELECT set_config('anpfuel.account_context','',true),set_config('anpfuel.org_id',$1,true)`, org); e != nil {
		return kernel.OrgScope{}, e
	}
	return scope, database.ValidateOrgTx(ctx, tx, scope)
}
func (s *AccountContextStore) current(ctx context.Context, tx pgx.Tx, actor app.CompanyActor, scope kernel.OrgScope, member string, details bool) (app.AccountContextView, error) {
	var empty app.AccountContextView
	queries := q.New(tx)
	params := q.LockLegalOrganizationParams{OrgID: scope.OrgID().String(), TermsVersion: d.SyntheticTermsVersion, TermsDigest: d.SyntheticTermsDigest}
	var root q.LockLegalOrganizationRow
	var e error
	if details {
		root, e = queries.LockLegalOrganization(ctx, params)
	} else {
		var shared q.ShareLegalOrganizationRow
		shared, e = queries.ShareLegalOrganization(ctx, q.ShareLegalOrganizationParams(params))
		root = q.LockLegalOrganizationRow(shared)
	}
	if e != nil {
		return empty, e
	}
	if !root.HasSnapshot || !root.State.Valid || !root.AcceptedSetup {
		return empty, app.ErrNotFound
	}
	// BR-ORG-030/033: suspended and archived organizations stay readable for
	// their members; only these lifecycle states accept writes.
	writable := false
	switch d.State(root.State.String) {
	case d.PendingSetup, d.Active:
		writable = true
	case d.Suspended, d.Archived:
	default:
		return empty, app.ErrNotFound
	}
	// Membership/employee/role changes retain this root lock, so the following
	// reads observe the state after any wait and remain stable until commit.
	current, e := s.Memberships.ActiveByAccountTx(ctx, tx, scope, actor.AccountID)
	if e != nil {
		if errors.Is(e, members.ErrNotFound) || errors.Is(e, pgx.ErrNoRows) {
			return empty, app.ErrNotFound
		}
		return empty, e
	}
	m, e := current.Snapshot(scope)
	if e != nil {
		return empty, e
	}
	if m.ID != member || m.Model != memberd.ExistingAccount || m.State != memberd.MembershipActive {
		return empty, app.ErrNotFound
	}
	employee, e := s.Memberships.GetEmployeeTx(ctx, tx, scope, m.EmployeeID)
	if e != nil {
		return empty, e
	}
	ev, e := employee.Snapshot(scope)
	if e != nil {
		return empty, e
	}
	if ev.State != memberd.EmployeeActive {
		return empty, app.ErrNotFound
	}
	// Only a bound current member learns the capability outcome, so a
	// non-member cannot tell capability state from NOT_FOUND. Plain read.
	enabled, e := s.Capabilities.StateTx(ctx, tx, scope, "organizations")
	if e != nil {
		return empty, e
	}
	governed := false
	if s.Plans != nil {
		var allowed bool
		governed, allowed, e = s.Plans.PlanCapabilityDBTX(ctx, tx, scope, "organizations")
		if e != nil {
			return empty, e
		}
		if governed {
			writable = writable && allowed && (enabled.Revision == 0 || enabled.Enabled)
		}
	}
	if !governed {
		if e := enabled.CheckWrite(); e != nil {
			return empty, e
		}
	}
	meta, e := queries.GetRoot(ctx, scope.OrgID().String())
	if e != nil {
		return empty, e
	}
	if meta.State != root.State.String {
		return empty, app.ErrUnavailable
	}
	result := app.AccountContextView{Organization: app.AccountContext{DataMode: dataMode(root.Pilot), ID: scope.OrgID().String(), Name: meta.DisplayName, MembershipID: member, State: meta.State, SuspensionReason: meta.SuspensionReason}, EmployeeID: m.EmployeeID, TimeZone: meta.TimeZone, Permissions: []permissions.Permission{}, InvitationGrants: []permissions.ContextGrant{}}
	if !details {
		if _, e := contextProof(ctx, tx, actor); e != nil {
			return empty, e
		}
		return result, nil
	}
	candidates, e := s.Roles.CandidatesTx(ctx, tx, scope, member)
	if e != nil {
		return empty, e
	}
	capture, e := s.Settings.CaptureSettingsTx(ctx, tx, scope)
	if e != nil {
		return empty, e
	}
	values, e := capture.Settings.Snapshot(scope)
	if e != nil {
		return empty, e
	}
	result.InvitationValidityDays = values.Values.Policies.InvitationValidityDays
	result.ConsumptionDisplay = string(values.Values.ConsumptionDisplay)
	if writable && !root.Pilot && d.State(root.State.String) == d.Active {
		decision, err := queries.LatestFieldGPS(ctx, scope.OrgID().String())
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return empty, app.ErrUnavailable
		}
		if decision.Allowed && settingsInstant(decision.LeaseEnd) {
			result.FieldGPSUntil = decision.LeaseEnd.Time.UTC().Format(time.RFC3339)
		}
	}
	// Locks on proof/root/settings may have waited; capture clock and proof again.
	fresh, e := contextProof(ctx, tx, actor)
	if e != nil {
		return empty, e
	}
	now, e := queries.CurrentOnboardingTime(ctx)
	if e != nil || !settingsInstant(now) {
		return empty, app.ErrUnavailable
	}
	// Management hints are write controls; a read-only organization shows
	// reading hints only, exactly like an expired-freshness session.
	result.Permissions, result.InvitationGrants, e = permissions.ContextHints(scope, member, candidates, now.Time, fresh && writable)
	if e != nil {
		return empty, e
	}
	result.FiscalDocumentPreparation = permissions.CanPrepareFiscalDraft(scope, member, candidates, now.Time, fresh && writable)
	if result.ScopedPermissions, e = permissions.ScopedHints(scope, member, candidates, now.Time, fresh && writable); e != nil {
		return empty, e
	}
	// A correction is an operational write on the original author's own
	// record. The current role and writable organization are still required.
	if writable {
		own := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: member, AssignedTo: member}
		if _, err := permissions.CoveringRules(scope, member, candidates, "exp.expense.record", own, now.Time); err == nil {
			result.Permissions = append(result.Permissions, "exp.expense.record")
		}
	}
	if fresh {
		facts := permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}
		if _, err := permissions.CoveringRules(scope, member, candidates, "data.key.manage", facts, now.Time); err == nil {
			result.Permissions = append(result.Permissions, "data.key.manage")
		}
	}
	return result, nil
}
func (s *AccountContextStore) ListAccountContexts(ctx context.Context, actor app.CompanyActor, limit int, after string) (app.AccountContextPage, error) {
	result := app.AccountContextPage{Organizations: []app.AccountContext{}}
	if !s.ready() {
		return result, app.ErrUnavailable
	}
	if limit < 1 || limit > 100 {
		return result, d.ErrInvalid
	}
	if after != "" {
		if id, e := kernel.ParseOrgID(after); e != nil || id.String() != after {
			return result, d.ErrInvalid
		}
	}
	e := database.WithOrgBootstrapTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if e := contextAccount(ctx, tx, actor); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT set_config('anpfuel.account_context',$1,true)`, actor.AccountID); e != nil {
			return e
		}
		refs, e := q.New(tx).ListAccountContextRefs(ctx, q.ListAccountContextRefsParams{AccountID: actor.AccountID, AfterOrgID: after, RowLimit: int32(limit + 1)})
		if e != nil {
			return e
		}
		var suspended []string
		if after == "" {
			if suspended, e = q.New(tx).ListSuspendedAccountOrgs(ctx, q.ListSuspendedAccountOrgsParams{AccountID: actor.AccountID, RowLimit: suspendedNoticeLimit}); e != nil {
				return e
			}
		}
		if _, e = tx.Exec(ctx, `SELECT set_config('anpfuel.account_context','',true)`); e != nil {
			return e
		}
		if len(refs) > limit {
			result.NextAfterOrgID = refs[limit-1].OrgID
			refs = refs[:limit]
		}
		for _, ref := range refs {
			scope, e := contextScope(ctx, tx, ref.OrgID)
			if e != nil {
				return e
			}
			view, e := s.current(ctx, tx, actor, scope, ref.MembershipID, false)
			if errors.Is(e, app.ErrNotFound) || errors.Is(e, capability.ErrEntitlementRequired) {
				continue
			}
			if e != nil {
				return e
			}
			result.Organizations = append(result.Organizations, view.Organization)
		}
		for _, org := range suspended {
			if _, e := contextScope(ctx, tx, org); e != nil {
				return e
			}
			meta, e := q.New(tx).GetRoot(ctx, org)
			if e != nil {
				return e
			}
			if d.State(meta.State) != d.Closed {
				result.SuspendedNames = append(result.SuspendedNames, meta.DisplayName)
			}
		}
		_, e = contextProof(ctx, tx, actor)
		return e
	})
	if e != nil {
		return app.AccountContextPage{}, contextError(e)
	}
	return result, nil
}
func (s *AccountContextStore) ReadAccountContext(ctx context.Context, actor app.CompanyActor, scope kernel.OrgScope, member string) (app.AccountContextView, error) {
	var result app.AccountContextView
	if !s.ready() {
		return result, app.ErrUnavailable
	}
	if e := legalIdentity(scope, member); e != nil {
		return result, app.ErrNotFound
	}
	e := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if e := contextAccount(ctx, tx, actor); e != nil {
			return e
		}
		var e error
		result, e = s.current(ctx, tx, actor, scope, member, true)
		return e
	})
	if e != nil {
		return app.AccountContextView{}, contextError(e)
	}
	return result, nil
}

// PreviewExit lists the caller's active and suspended personal memberships and
// whether deleting the account would leave each organization without an owner
// (BR-IDN-043). It is advisory only; account deletion rechecks and locks every
// organization in its own transaction.
func (s *AccountContextStore) PreviewExit(ctx context.Context, accountID string, limit int, after string) ([]kernel.ExitOrganization, string, error) {
	if s == nil || s.Pool == nil {
		return nil, "", app.ErrUnavailable
	}
	if id, e := kernel.ParseOrgID(accountID); e != nil || id.String() != accountID {
		return nil, "", d.ErrInvalid
	}
	if limit < 1 || limit > 50 {
		return nil, "", d.ErrInvalid
	}
	if after != "" {
		if id, e := kernel.ParseOrgID(after); e != nil || id.String() != after {
			return nil, "", d.ErrInvalid
		}
	}
	out := []kernel.ExitOrganization{}
	nextAfter := ""
	verifyAccount := func(tx pgx.Tx) error {
		row, e := q.New(tx).ShareLegalAccount(ctx, accountID)
		if errors.Is(e, pgx.ErrNoRows) {
			return app.ErrUnauthenticated
		}
		if e != nil {
			return e
		}
		if row.Status != "active" || row.ManagedOrg != "" || row.DeletionPending {
			return app.ErrUnauthenticated
		}
		return nil
	}
	e := database.WithOrgBootstrapTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if e := verifyAccount(tx); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT set_config('anpfuel.account_context',$1,true)`, accountID); e != nil {
			return e
		}
		refs, e := q.New(tx).AccountExitMemberships(ctx, q.AccountExitMembershipsParams{
			AccountID:  accountID,
			AfterOrgID: after,
			RowLimit:   int32(limit + 1),
		})
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `SELECT set_config('anpfuel.account_context','',true)`); e != nil {
			return e
		}
		if len(refs) > limit {
			nextAfter = refs[limit-1].OrgID
			refs = refs[:limit]
		}
		for _, ref := range refs {
			scope, e := contextScope(ctx, tx, ref.OrgID)
			if e != nil {
				return e
			}
			notice, e := q.New(tx).AccountExitNotice(ctx, q.AccountExitNoticeParams{
				OrgID:        scope.OrgID().String(),
				MembershipID: ref.MembershipID,
				AccountID:    accountID,
			})
			if e != nil {
				return e
			}
			out = append(out, kernel.ExitOrganization{
				ID:        scope.OrgID().String(),
				Name:      notice.DisplayName,
				LastOwner: notice.LastOwner,
			})
		}
		return verifyAccount(tx)
	})
	if e != nil {
		return nil, "", contextError(e)
	}
	return out, nextAfter, nil
}

// PilotLookup reads only the immutable declaration within the current RLS scope.
// It conveys no permission or capability. Authentication still belongs to each endpoint.
// An accepted pilot declaration never changes, so a confirmed one is remembered
// and every later request of that company saves a transaction.
func PilotLookup(pool *pgxpool.Pool) func(context.Context, kernel.OrgScope) (bool, error) {
	const remembered = 4096
	var mu sync.Mutex
	known := map[kernel.OrgID]struct{}{}
	return func(ctx context.Context, scope kernel.OrgScope) (bool, error) {
		mu.Lock()
		_, pilot := known[scope.OrgID()]
		mu.Unlock()
		if pilot {
			return true, nil
		}
		err := database.WithOrgTx(ctx, pool, scope, func(tx pgx.Tx) error {
			var err error
			pilot, err = q.New(tx).IsPilot(ctx, scope.OrgID().String())
			return err
		})
		if err == nil && pilot {
			mu.Lock()
			if len(known) >= remembered {
				clear(known)
			}
			known[scope.OrgID()] = struct{}{}
			mu.Unlock()
		}
		return pilot, err
	}
}
