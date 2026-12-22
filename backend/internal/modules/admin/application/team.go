package application

import (
	"context"
	"slices"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// Role is one named set of permissions of the backoffice (B-BR-BO-09).
type Role struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Permissions []domain.Permission `json:"permissions"`
	Revision    int                 `json:"revision"`
	People      int                 `json:"people"`
	UpdatedAt   time.Time           `json:"updated_at"`
}

// Member is one person of the team. No digest leaves the store.
type Member struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	State           string     `json:"state"`
	RoleIDs         []string   `json:"role_ids"`
	AccountID       string     `json:"account_id,omitempty"`
	Revision        int        `json:"revision"`
	InviteExpiresAt *time.Time `json:"invite_expires_at"`
	AccessUntil     *time.Time `json:"access_until"`
	CreatedAt       time.Time  `json:"created_at"`
	ActivatedAt     *time.Time `json:"activated_at"`
	LastLoginAt     *time.Time `json:"last_login_at"`
}

type Team struct {
	Permissions []domain.Permission `json:"permissions"`
	Roles       []Role              `json:"roles"`
	Members     []Member            `json:"members"`
}

// Invited carries the invitation once. Invitation is empty when the answer is
// a stored retry, because the raw value is never kept (B-BR-BO-05).
type Invited struct {
	MemberID   string    `json:"member_id"`
	ExpiresAt  time.Time `json:"expires_at"`
	Invitation string    `json:"invitation,omitempty"`
}

type RoleInput struct {
	ID          string
	Revision    int
	Name        string
	Permissions []string
}

type MemberInput struct {
	ID          string
	Revision    int
	Name        string
	RoleIDs     []string
	AccountID   string
	AccessUntil *time.Time
}

// AcceptInput is one use of an invitation, under the login limits.
type AcceptInput struct {
	InviteHash string
	IPHash     string
	RequestID  string
	Now        time.Time
}

// Accepted carries the personal key once, to the person only (B-BR-BO-06).
type Accepted struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// TeamStore owns the people and roles. Every change runs through the audited
// mutation of the admin store.
type TeamStore interface {
	Team(context.Context, time.Time) (Team, error)
	SaveRole(context.Context, Mutation, RoleInput, []domain.Permission) (MutationResult, error)
	ArchiveRole(context.Context, Mutation, string) (MutationResult, error)
	Invite(context.Context, Mutation, MemberInput) (Invited, error)
	EditMember(context.Context, Mutation, MemberInput) (MutationResult, error)
	Reinvite(context.Context, Mutation, string) (Invited, error)
	SetMemberState(context.Context, Mutation, string, string) (MutationResult, error)
	Accept(context.Context, AcceptInput) (Accepted, error)
}

func (s *Service) teamReady() error {
	if s == nil || s.Team == nil {
		return domain.ErrUnavailable
	}
	return nil
}

func (s *Service) ListTeam(ctx context.Context) (Team, error) {
	if err := s.teamReady(); err != nil {
		return Team{}, err
	}
	team, err := s.Team.Team(ctx, s.now())
	team.Permissions = domain.Permissions
	return team, err
}

// SaveRole creates a role, or edits the one named by in.ID.
func (s *Service) SaveRole(ctx context.Context, m Mutation, in RoleInput) (MutationResult, error) {
	if err := s.teamReady(); err != nil {
		return MutationResult{}, err
	}
	name, err := domain.CleanName(in.Name)
	if err != nil {
		return MutationResult{}, err
	}
	permissions, err := domain.ParsePermissions(in.Permissions)
	if err != nil {
		return MutationResult{}, err
	}
	if err := validateMutation(m); err != nil {
		return MutationResult{}, err
	}
	if in.ID != "" && (!domain.ValidUUID(in.ID) || in.Revision < 1) {
		return MutationResult{}, domain.ErrInvalid
	}
	in.Name, m.Now = name, s.now()
	return s.Team.SaveRole(ctx, m, in, permissions)
}

func (s *Service) ArchiveRole(ctx context.Context, m Mutation, id string) (MutationResult, error) {
	if err := s.teamCommand(m, id); err != nil {
		return MutationResult{}, err
	}
	m.Now = s.now()
	return s.Team.ArchiveRole(ctx, m, id)
}

func (s *Service) InviteMember(ctx context.Context, m Mutation, in MemberInput) (Invited, error) {
	if err := s.teamReady(); err != nil {
		return Invited{}, err
	}
	in, err := s.checkMember(m, in)
	if err != nil {
		return Invited{}, err
	}
	m.Now = s.now()
	return s.Team.Invite(ctx, m, in)
}

func (s *Service) EditMember(ctx context.Context, m Mutation, in MemberInput) (MutationResult, error) {
	if err := s.teamCommand(m, in.ID); err != nil {
		return MutationResult{}, err
	}
	in, err := s.checkMember(m, in)
	if err != nil || in.Revision < 1 {
		return MutationResult{}, domain.ErrInvalid
	}
	m.Now = s.now()
	return s.Team.EditMember(ctx, m, in)
}

func (s *Service) ReinviteMember(ctx context.Context, m Mutation, id string) (Invited, error) {
	if err := s.teamCommand(m, id); err != nil {
		return Invited{}, err
	}
	m.Now = s.now()
	return s.Team.Reinvite(ctx, m, id)
}

// SetMemberState suspends, returns or removes one person.
func (s *Service) SetMemberState(ctx context.Context, m Mutation, id, state string) (MutationResult, error) {
	if err := s.teamCommand(m, id); err != nil {
		return MutationResult{}, err
	}
	if state != domain.MemberActive && state != domain.MemberSuspended && state != domain.MemberRemoved {
		return MutationResult{}, domain.ErrInvalid
	}
	m.Now = s.now()
	return s.Team.SetMemberState(ctx, m, id, state)
}

// AcceptInvite exchanges an invitation for a personal key. A malformed value
// spends the same limits as a wrong one.
func (s *Service) AcceptInvite(ctx context.Context, raw, ipHash, requestID string) (Accepted, error) {
	if !s.Enabled() || s.Team == nil {
		return Accepted{}, domain.ErrDenied
	}
	in := AcceptInput{IPHash: ipHash, RequestID: requestID, Now: s.now()}
	if domain.ValidSecret(domain.InviteKeyPrefix, raw) {
		in.InviteHash = domain.HashKey(raw)
	}
	return s.Team.Accept(ctx, in)
}

func (s *Service) teamCommand(m Mutation, id string) error {
	if err := s.teamReady(); err != nil {
		return err
	}
	if !domain.ValidUUID(id) {
		return domain.ErrInvalid
	}
	return validateMutation(m)
}

func (s *Service) checkMember(m Mutation, in MemberInput) (MemberInput, error) {
	name, err := domain.CleanName(in.Name)
	if err != nil {
		return in, err
	}
	if err := validateMutation(m); err != nil {
		return in, err
	}
	in.Name = name
	in.RoleIDs = slices.Compact(slices.Sorted(slices.Values(in.RoleIDs)))
	if len(in.RoleIDs) > domain.MaxRoles || slices.ContainsFunc(in.RoleIDs, func(id string) bool { return !domain.ValidUUID(id) }) ||
		(in.AccountID != "" && !domain.ValidUUID(in.AccountID)) ||
		(in.AccessUntil != nil && !in.AccessUntil.After(s.now())) {
		return in, domain.ErrInvalid
	}
	return in, nil
}
