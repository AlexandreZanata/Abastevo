package application

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/jackc/pgx/v5"
)

// EMP-AUTH-007 (B-BR-EMP-720..728): a manager passes, for a limited time, a
// role that one of their own assignments contains.

// ErrDelegationInactive: the substitute has no active access to the company.
var ErrDelegationInactive = errors.New("orgaccess: substitute is not active")

type DelegationAction string

const (
	DelegationCreate DelegationAction = "CREATE"
	DelegationEnd    DelegationAction = "END"
	DelegationList   DelegationAction = "LIST"
)

const delegationPermission d.Permission = "auth.delegation.manage"

// roleAssignPermission also ends and sees the delegations of other people.
const roleAssignPermission d.Permission = "auth.role.assign"

func DelegationPolicy(action DelegationAction) Policy {
	policy := Policy{Permission: delegationPermission, Capability: "organizations", Fresh: true}
	switch action {
	case DelegationCreate:
		policy.Effect = ConfigurationWrite
	case DelegationEnd:
		policy.Effect = ReduceAccess
	case DelegationList:
		policy.Effect = Read
	default:
		return Policy{}
	}
	return policy
}

// DelegationManagement reports one of the three policies of this file.
func DelegationManagement(policy Policy) bool {
	return policy == DelegationPolicy(DelegationCreate) || policy == DelegationPolicy(DelegationEnd) || policy == DelegationPolicy(DelegationList)
}

func validIDs(ids ...string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { return !validID(id) })
}

type DelegationCreateInput struct {
	privateRoleDTO
	OperationID, AssignmentID, MembershipID string
	Role                                    d.Role
	Scope                                   d.ScopeType
	TargetID                                string
	// Zero ValidFrom starts now. ValidTo is required.
	ValidFrom, ValidTo time.Time
	Reason             string
}

func (in DelegationCreateInput) Validate(scope kernel.OrgScope) error {
	if scope.Validate() != nil {
		return d.ErrAssignmentScope
	}
	if !validIDs(in.OperationID, in.AssignmentID, in.MembershipID, in.TargetID) || ValidateRoleReason(in.Reason) != nil ||
		!slices.Contains(d.DelegableRoles(), in.Role) || in.Scope != d.OrgScope && !in.Scope.Structural() ||
		(in.Scope == d.OrgScope) != (in.TargetID == scope.OrgID().String()) ||
		in.ValidTo.IsZero() || !validRoleTime(in.ValidFrom) || !validRoleTime(in.ValidTo) || !in.ValidFrom.IsZero() && !in.ValidFrom.Before(in.ValidTo) {
		return d.ErrDelegationInvalid
	}
	return nil
}
func (in DelegationCreateInput) Digest(scope kernel.OrgScope) string {
	return roleDigest("delegate.v1", scope.OrgID().String(), in.OperationID, in.AssignmentID, in.MembershipID, string(in.Role), string(in.Scope), in.TargetID,
		roleIntentTime(in.ValidFrom), roleIntentTime(in.ValidTo), in.Reason)
}

type DelegationEndInput struct {
	privateRoleDTO
	OperationID, DelegationID string
	ExpectedRevision          int64
}

func (in DelegationEndInput) Validate() error {
	if !validIDs(in.OperationID, in.DelegationID) || in.ExpectedRevision < 1 || in.ExpectedRevision == math.MaxInt64 {
		return d.ErrDelegationInvalid
	}
	return nil
}
func (in DelegationEndInput) Digest(scope kernel.OrgScope) string {
	return roleDigest("undelegate.v1", scope.OrgID().String(), in.OperationID, in.DelegationID, in.ExpectedRevision)
}

// DelegationState is computed when read; nothing stores it.
type DelegationState string

const (
	DelegationScheduled   DelegationState = "SCHEDULED"
	DelegationActive      DelegationState = "ACTIVE"
	DelegationIneffective DelegationState = "INEFFECTIVE"
	DelegationEnded       DelegationState = "ENDED"
)

type DelegationPerson struct {
	privateRoleDTO
	MembershipID, Name string
}

type DelegationView struct {
	privateRoleDTO
	ID                          string
	Delegator, Delegate         DelegationPerson
	Role                        d.Role
	Scope                       d.ScopeType
	TargetID, ScopeName, Reason string
	ValidFrom, ValidTo          time.Time
	CreatedAt, EndedAt          time.Time
	Revision                    int64
	State                       DelegationState
	// Endable: the reader gave it or may assign roles, and it has not ended.
	Endable bool
}

// StateAt reads the state from the stored period and whether the assignment
// behind it and both people stand now.
func StateAt(from, to, ended, now time.Time, standing bool) DelegationState {
	switch {
	case !ended.IsZero() || !to.After(now):
		return DelegationEnded
	case !standing:
		return DelegationIneffective
	case from.After(now):
		return DelegationScheduled
	}
	return DelegationActive
}

// DelegationSource is one own assignment with the roles it can pass.
type DelegationSource struct {
	privateRoleDTO
	AssignmentID        string
	Role                d.Role
	Scope               d.ScopeType
	TargetID, ScopeName string
	ValidTo             time.Time
	Roles               []d.Role
}

// DelegationOptions is what the panel needs to fill a new delegation.
type DelegationOptions struct {
	privateRoleDTO
	MaximumDays     int
	Sources         []DelegationSource
	Substitutes     []DelegationPerson
	MoreSubstitutes bool
	Units           []DelegationPlace
}
type DelegationPlace struct{ ID, Name string }

type DelegationFilter struct {
	History, Options bool
	Search, AfterID  string
	Limit            int
}

func (f DelegationFilter) Validate() error {
	if f.AfterID != "" && !validID(f.AfterID) || f.Limit < 1 || f.Limit > 100 || f.Search != "" && !f.Options ||
		!utf8.ValidString(f.Search) || utf8.RuneCountInString(f.Search) > 80 || strings.TrimSpace(f.Search) != f.Search || strings.ContainsFunc(f.Search, unicode.IsControl) {
		return d.ErrDelegationInvalid
	}
	return nil
}

type DelegationPage struct {
	privateRoleDTO
	Delegations []DelegationView
	NextID      string
	At          time.Time
	Options     *DelegationOptions
}
type DelegationResult struct {
	privateRoleDTO
	Delegation DelegationView
	Replayed   bool
}

// DelegationFacts are proven in the owning transaction, after its locks.
type DelegationFacts struct {
	privateRoleDTO
	// Own are the member's own live assignments; a received one is not here.
	Own         []d.Assignment
	MaximumDays int
	Now         time.Time
}

// AssignsRoles reports who may see and end the delegations of other people:
// an organization-wide auth.role.assign of the member's own.
func (f DelegationFacts) AssignsRoles(scope kernel.OrgScope, member string) bool {
	_, err := d.CoveringRules(scope, member, f.Own, roleAssignPermission, d.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String(), RequestedRole: d.Admin}, f.Now)
	return err == nil
}

// Sources lists what the member can pass now.
func (f DelegationFacts) Sources(scope kernel.OrgScope, member string) ([]DelegationSource, error) {
	var sources []DelegationSource
	for _, a := range f.Own {
		v, err := a.Snapshot(scope)
		if err != nil {
			return nil, err
		}
		valid, err := a.ValidAt(scope, f.Now)
		if err != nil {
			return nil, err
		}
		if !valid || a.Delegated() || v.MembershipID != member {
			continue
		}
		origin := d.DelegationOrigin{Role: v.Role, Scope: v.Scope, TargetID: v.TargetID}
		var roles []d.Role
		for _, role := range d.DelegableRoles() {
			if d.WithinDelegation(origin, role, v.Scope, v.TargetID) {
				roles = append(roles, role)
			}
		}
		if len(roles) > 0 {
			sources = append(sources, DelegationSource{AssignmentID: v.ID, Role: v.Role, Scope: v.Scope, TargetID: v.TargetID, ValidTo: v.ValidTo, Roles: roles})
		}
	}
	return sources, nil
}

// Admit applies B-BR-EMP-720..722 to one command and returns its start. The
// source must be one of the member's own live assignments.
func (f DelegationFacts) Admit(scope kernel.OrgScope, member string, in DelegationCreateInput) (time.Time, error) {
	if in.MembershipID == member {
		return time.Time{}, d.ErrDelegationSelf
	}
	sources, err := f.Sources(scope, member)
	if err != nil {
		return time.Time{}, ErrUnavailable
	}
	i := slices.IndexFunc(sources, func(s DelegationSource) bool { return s.AssignmentID == in.AssignmentID })
	if i < 0 || !d.WithinDelegation(d.DelegationOrigin{Role: sources[i].Role, Scope: sources[i].Scope, TargetID: sources[i].TargetID}, in.Role, in.Scope, in.TargetID) {
		return time.Time{}, d.ErrDelegationExceeds
	}
	from := in.ValidFrom
	// A start a few minutes behind the server clock means now.
	if from.IsZero() || from.Before(f.Now) && f.Now.Sub(from) <= 5*time.Minute {
		from = f.Now
	}
	if from.Before(f.Now) {
		return time.Time{}, d.ErrDelegationInvalid
	}
	return from, d.DelegationPeriod(from, in.ValidTo, f.Now, f.MaximumDays)
}

type DelegationAuthority interface {
	CheckDelegationTx(context.Context, pgx.Tx, kernel.OrgScope, CompanyActor, string, DelegationAction) (DelegationFacts, error)
}
type DelegationRepository interface {
	CreateDelegation(ctx context.Context, scope kernel.OrgScope, actor CompanyActor, member string, input DelegationCreateInput) (DelegationResult, error)
	EndDelegation(ctx context.Context, scope kernel.OrgScope, actor CompanyActor, member string, input DelegationEndInput) (DelegationResult, error)
	ListDelegations(ctx context.Context, scope kernel.OrgScope, actor CompanyActor, member string, filter DelegationFilter) (DelegationPage, error)
}

type DelegationService struct {
	Enabled    bool
	Repository DelegationRepository
}

func (s DelegationService) check(ctx context.Context, scope kernel.OrgScope, a CompanyActor, decision Decision, action DelegationAction) error {
	if !s.Enabled {
		return ErrRoleDisabled
	}
	if scope.Validate() != nil {
		return d.ErrAssignmentScope
	}
	policy := DelegationPolicy(action)
	if a.Validate() != nil || decision.Policy() != policy || decision.Check(ctx, scope, a.AccountID, policy.Permission, scope.OrgID().String()) != nil {
		return ErrRoleUnauthenticated
	}
	if s.Repository == nil {
		return ErrUnavailable
	}
	return nil
}
func (s DelegationService) Create(ctx context.Context, scope kernel.OrgScope, a CompanyActor, decision Decision, in DelegationCreateInput) (DelegationResult, error) {
	if err := s.check(ctx, scope, a, decision, DelegationCreate); err != nil {
		return DelegationResult{}, err
	}
	if err := in.Validate(scope); err != nil {
		return DelegationResult{}, err
	}
	return s.Repository.CreateDelegation(ctx, scope, a, decision.Subject().MembershipID(), in)
}
func (s DelegationService) End(ctx context.Context, scope kernel.OrgScope, a CompanyActor, decision Decision, in DelegationEndInput) (DelegationResult, error) {
	if err := s.check(ctx, scope, a, decision, DelegationEnd); err != nil {
		return DelegationResult{}, err
	}
	if err := in.Validate(); err != nil {
		return DelegationResult{}, err
	}
	return s.Repository.EndDelegation(ctx, scope, a, decision.Subject().MembershipID(), in)
}
func (s DelegationService) List(ctx context.Context, scope kernel.OrgScope, a CompanyActor, decision Decision, f DelegationFilter) (DelegationPage, error) {
	if err := s.check(ctx, scope, a, decision, DelegationList); err != nil {
		return DelegationPage{}, err
	}
	if err := f.Validate(); err != nil {
		return DelegationPage{}, err
	}
	return s.Repository.ListDelegations(ctx, scope, a, decision.Subject().MembershipID(), f)
}
