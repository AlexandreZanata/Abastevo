package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// removedShown keeps a removed person in the list for a while, so the owner
// sees the result. The audit keeps the name for good.
const removedShown = 30 * 24 * time.Hour

func text(raw string) pgtype.Text { return pgtype.Text{String: raw, Valid: raw != ""} }

func moment(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	at := value.Time.UTC()
	return &at
}

func optional(at *time.Time) pgtype.Timestamptz {
	if at == nil {
		return pgtype.Timestamptz{}
	}
	return stamp(*at)
}

// ended reports a person whose end date passed: no key and no invitation of
// theirs works (B-BR-BO-08).
func ended(until pgtype.Timestamptz, now time.Time) bool {
	return until.Valid && !until.Time.After(now)
}

func (s *Store) Team(ctx context.Context, now time.Time) (app.Team, error) {
	if s == nil || s.Pool == nil {
		return app.Team{}, domain.ErrUnavailable
	}
	q := qadmin.New(s.Pool)
	roles, err := q.ListRoles(ctx)
	if err != nil {
		return app.Team{}, unavailable(err)
	}
	members, err := q.ListMembers(ctx, stamp(now.Add(-removedShown)))
	if err != nil {
		return app.Team{}, unavailable(err)
	}
	team := app.Team{Roles: make([]app.Role, 0, len(roles)), Members: make([]app.Member, 0, len(members))}
	for _, row := range roles {
		team.Roles = append(team.Roles, app.Role{
			ID: idstr(row.ID), Name: row.Name, Permissions: known(row.Permissions),
			Revision: int(row.Revision), People: int(row.People), UpdatedAt: row.UpdatedAt.Time.UTC(),
		})
	}
	for _, row := range members {
		member := app.Member{
			ID: idstr(row.ID), Name: row.Name, State: row.State, AccountID: idstr(row.AccountID), RoleIDs: make([]string, 0, len(row.RoleIds)),
			Revision: int(row.Revision), InviteExpiresAt: moment(row.InviteExpiresAt), AccessUntil: moment(row.AccessUntil),
			CreatedAt: row.CreatedAt.Time.UTC(), ActivatedAt: moment(row.ActivatedAt), LastLoginAt: moment(row.LastLoginAt),
		}
		for _, id := range row.RoleIds {
			member.RoleIDs = append(member.RoleIDs, idstr(id))
		}
		team.Members = append(team.Members, member)
	}
	return team, nil
}

// roleFacts and memberFacts are what the audit keeps of one change.
type roleFacts struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

type memberFacts struct {
	Name        string     `json:"name"`
	State       string     `json:"state"`
	RoleIDs     []string   `json:"role_ids,omitempty"`
	AccountID   string     `json:"account_id,omitempty"`
	AccessUntil *time.Time `json:"access_until,omitempty"`
}

func facts(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}

func (s *Store) SaveRole(ctx context.Context, m app.Mutation, in app.RoleInput, permissions []domain.Permission) (app.MutationResult, error) {
	names := make([]string, len(permissions))
	for i, p := range permissions {
		names[i] = string(p)
	}
	return s.team(ctx, m, func(ctx context.Context, q *qadmin.Queries) (app.MutationResult, []app.AuditEvent, error) {
		event := app.AuditEvent{Action: m.Action, TargetType: m.TargetType, TargetID: in.ID, Reason: m.Reason, After: facts(roleFacts{in.Name, names})}
		if in.ID == "" {
			count, err := q.CountRoles(ctx)
			if err != nil {
				return app.MutationResult{}, nil, unavailable(err)
			}
			if count >= domain.MaxRoles {
				return app.MutationResult{}, nil, domain.ErrLimit
			}
			id, err := s.NewID()
			if err != nil {
				return app.MutationResult{}, nil, unavailable(err)
			}
			if err := q.InsertRole(ctx, qadmin.InsertRoleParams{ID: uid(id), Name: in.Name, Permissions: names, Now: stamp(m.Now)}); err != nil {
				return app.MutationResult{}, nil, taken(err)
			}
			event.TargetID = id
			return app.MutationResult{Status: 201, Body: facts(map[string]any{"id": id, "revision": 1})}, []app.AuditEvent{event}, nil
		}
		current, err := q.LockRole(ctx, uid(in.ID))
		if err != nil {
			return app.MutationResult{}, nil, missing(err)
		}
		if int(current.Revision) != in.Revision {
			return app.MutationResult{}, nil, domain.ErrStale
		}
		event.Before = facts(roleFacts{current.Name, current.Permissions})
		if err := q.UpdateRole(ctx, qadmin.UpdateRoleParams{Name: in.Name, Permissions: names, Now: stamp(m.Now), ID: current.ID}); err != nil {
			return app.MutationResult{}, nil, taken(err)
		}
		return app.MutationResult{Status: 200, Body: facts(map[string]any{"id": in.ID, "revision": in.Revision + 1})}, []app.AuditEvent{event}, nil
	})
}

func (s *Store) ArchiveRole(ctx context.Context, m app.Mutation, id string) (app.MutationResult, error) {
	return s.team(ctx, m, func(ctx context.Context, q *qadmin.Queries) (app.MutationResult, []app.AuditEvent, error) {
		current, err := q.LockRole(ctx, uid(id))
		if err != nil {
			return app.MutationResult{}, nil, missing(err)
		}
		if err := q.ArchiveRole(ctx, qadmin.ArchiveRoleParams{Now: stamp(m.Now), ID: current.ID}); err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		return app.MutationResult{Status: 204}, []app.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: id, Reason: m.Reason,
			Before: facts(roleFacts{current.Name, current.Permissions}),
		}}, nil
	})
}

func (s *Store) Invite(ctx context.Context, m app.Mutation, in app.MemberInput) (app.Invited, error) {
	return s.invitation(ctx, m, func(ctx context.Context, q *qadmin.Queries, hash string, expires time.Time) (string, app.AuditEvent, error) {
		count, err := q.CountMembers(ctx)
		if err != nil {
			return "", app.AuditEvent{}, unavailable(err)
		}
		if count >= domain.MaxMembers {
			return "", app.AuditEvent{}, domain.ErrLimit
		}
		if err := checkAccount(ctx, q, in.AccountID); err != nil {
			return "", app.AuditEvent{}, err
		}
		id, err := s.NewID()
		if err != nil {
			return "", app.AuditEvent{}, unavailable(err)
		}
		if err := q.InsertMember(ctx, qadmin.InsertMemberParams{
			ID: uid(id), Name: in.Name, AccountID: uid(in.AccountID), InviteHash: text(hash),
			InviteExpiresAt: stamp(expires), AccessUntil: optional(in.AccessUntil), Now: stamp(m.Now),
		}); err != nil {
			return "", app.AuditEvent{}, taken(err)
		}
		if err := setRoles(ctx, q, id, in.RoleIDs); err != nil {
			return "", app.AuditEvent{}, err
		}
		return id, app.AuditEvent{TargetID: id, After: facts(memberFacts{in.Name, domain.MemberInvited, in.RoleIDs, in.AccountID, in.AccessUntil})}, nil
	})
}

func (s *Store) Reinvite(ctx context.Context, m app.Mutation, id string) (app.Invited, error) {
	return s.invitation(ctx, m, func(ctx context.Context, q *qadmin.Queries, hash string, expires time.Time) (string, app.AuditEvent, error) {
		current, err := q.LockMember(ctx, uid(id))
		if err != nil {
			return "", app.AuditEvent{}, missing(err)
		}
		if current.State == domain.MemberRemoved || ended(current.AccessUntil, m.Now) {
			return "", app.AuditEvent{}, domain.ErrState
		}
		if err := q.ReinviteMember(ctx, qadmin.ReinviteMemberParams{InviteHash: text(hash), InviteExpiresAt: stamp(expires), Now: stamp(m.Now), ID: current.ID}); err != nil {
			return "", app.AuditEvent{}, unavailable(err)
		}
		if err := q.RevokeMemberSessions(ctx, qadmin.RevokeMemberSessionsParams{Now: stamp(m.Now), MemberID: current.ID}); err != nil {
			return "", app.AuditEvent{}, unavailable(err)
		}
		return id, app.AuditEvent{TargetID: id, Before: facts(memberFacts{Name: current.Name, State: current.State}),
			After: facts(memberFacts{Name: current.Name, State: domain.MemberInvited})}, nil
	})
}

// invitation runs one change that creates a single-use invitation. The raw
// value goes only into the first answer; the stored one does not have it.
func (s *Store) invitation(ctx context.Context, m app.Mutation, change func(context.Context, *qadmin.Queries, string, time.Time) (string, app.AuditEvent, error)) (app.Invited, error) {
	secret, err := token(s.Random, domain.KeyRandom)
	if err != nil {
		return app.Invited{}, unavailable(err)
	}
	raw := domain.InviteKeyPrefix + secret
	expires := m.Now.Add(domain.InviteLifetime)
	result, err := s.team(ctx, m, func(ctx context.Context, q *qadmin.Queries) (app.MutationResult, []app.AuditEvent, error) {
		id, event, err := change(ctx, q, domain.HashKey(raw), expires)
		if err != nil {
			return app.MutationResult{}, nil, err
		}
		event.Action, event.TargetType, event.Reason = m.Action, m.TargetType, m.Reason
		return app.MutationResult{Status: 201, Body: facts(app.Invited{MemberID: id, ExpiresAt: expires.UTC()})}, []app.AuditEvent{event}, nil
	})
	if err != nil {
		return app.Invited{}, err
	}
	var out app.Invited
	if json.Unmarshal(result.Body, &out) != nil {
		return app.Invited{}, domain.ErrUnavailable
	}
	if !result.Replayed {
		out.Invitation = raw
	}
	return out, nil
}

func (s *Store) EditMember(ctx context.Context, m app.Mutation, in app.MemberInput) (app.MutationResult, error) {
	return s.team(ctx, m, func(ctx context.Context, q *qadmin.Queries) (app.MutationResult, []app.AuditEvent, error) {
		current, err := q.LockMember(ctx, uid(in.ID))
		if err != nil {
			return app.MutationResult{}, nil, missing(err)
		}
		if current.State == domain.MemberRemoved {
			return app.MutationResult{}, nil, domain.ErrState
		}
		if int(current.Revision) != in.Revision {
			return app.MutationResult{}, nil, domain.ErrStale
		}
		if in.AccountID != idstr(current.AccountID) {
			if err := checkAccount(ctx, q, in.AccountID); err != nil {
				return app.MutationResult{}, nil, err
			}
		}
		if err := q.UpdateMember(ctx, qadmin.UpdateMemberParams{
			Name: in.Name, AccountID: uid(in.AccountID), AccessUntil: optional(in.AccessUntil), Now: stamp(m.Now), ID: current.ID,
		}); err != nil {
			return app.MutationResult{}, nil, taken(err)
		}
		had, err := q.ClearMemberRoles(ctx, current.ID)
		if err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		if err := setRoles(ctx, q, in.ID, in.RoleIDs); err != nil {
			return app.MutationResult{}, nil, err
		}
		return app.MutationResult{Status: 200, Body: facts(map[string]any{"id": in.ID, "revision": in.Revision + 1})}, []app.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: in.ID, Reason: m.Reason,
			Before: facts(memberFacts{current.Name, current.State, roleIDs(had), idstr(current.AccountID), moment(current.AccessUntil)}),
			After:  facts(memberFacts{in.Name, current.State, in.RoleIDs, in.AccountID, in.AccessUntil}),
		}}, nil
	})
}

// SetMemberState ends the sessions of a person who stops in the same
// transaction (B-BR-BO-08).
func (s *Store) SetMemberState(ctx context.Context, m app.Mutation, id, state string) (app.MutationResult, error) {
	return s.team(ctx, m, func(ctx context.Context, q *qadmin.Queries) (app.MutationResult, []app.AuditEvent, error) {
		current, err := q.LockMember(ctx, uid(id))
		if err != nil {
			return app.MutationResult{}, nil, missing(err)
		}
		from := map[string][]string{
			domain.MemberSuspended: {domain.MemberActive},
			domain.MemberActive:    {domain.MemberSuspended},
			domain.MemberRemoved:   {domain.MemberInvited, domain.MemberActive, domain.MemberSuspended},
		}[state]
		if !slices.Contains(from, current.State) || (state == domain.MemberActive && ended(current.AccessUntil, m.Now)) {
			return app.MutationResult{}, nil, domain.ErrState
		}
		if err := q.SetMemberState(ctx, qadmin.SetMemberStateParams{State: state, Now: stamp(m.Now), ID: current.ID}); err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		if err := q.RevokeMemberSessions(ctx, qadmin.RevokeMemberSessionsParams{Now: stamp(m.Now), MemberID: current.ID}); err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		var lost []pgtype.UUID
		if state == domain.MemberRemoved {
			if lost, err = q.ClearMemberRoles(ctx, current.ID); err != nil {
				return app.MutationResult{}, nil, unavailable(err)
			}
			if _, err := q.DeleteSecondFactor(ctx, current.ID); err != nil {
				return app.MutationResult{}, nil, unavailable(err)
			}
		}
		return app.MutationResult{Status: 204}, []app.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: id, Reason: m.Reason,
			Before: facts(memberFacts{Name: current.Name, State: current.State, RoleIDs: roleIDs(lost)}), After: facts(memberFacts{Name: current.Name, State: state}),
		}}, nil
	})
}

// Accept exchanges an invitation for a personal key under the login limits.
func (s *Store) Accept(ctx context.Context, in app.AcceptInput) (app.Accepted, error) {
	if s == nil || s.Pool == nil || s.Random == nil {
		return app.Accepted{}, domain.ErrUnavailable
	}
	var out app.Accepted
	err := s.attempt(ctx, in.IPHash, in.RequestID, in.Now, func(q *qadmin.Queries) (bool, error) {
		if in.InviteHash == "" {
			return false, nil
		}
		row, err := q.MemberByInvite(ctx, qadmin.MemberByInviteParams{InviteHash: text(in.InviteHash), Now: stamp(in.Now)})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, unavailable(err)
		}
		secret, err := token(s.Random, domain.KeyRandom)
		if err != nil {
			return false, unavailable(err)
		}
		key := domain.MemberKeyPrefix + secret
		if err := q.ActivateMember(ctx, qadmin.ActivateMemberParams{KeyHash: text(domain.HashKey(key)), Now: stamp(in.Now), ID: row.ID}); err != nil {
			return false, unavailable(err)
		}
		if err := q.InsertAudit(ctx, qadmin.InsertAuditParams{
			Action: "admin.team.accept", TargetType: "backoffice_member", TargetID: idstr(row.ID),
			After: facts(memberFacts{Name: row.Name, State: domain.MemberActive}), RequestID: in.RequestID, ClientIpHash: in.IPHash,
		}); err != nil {
			return false, unavailable(err)
		}
		out = app.Accepted{Name: row.Name, Key: key}
		return true, nil
	})
	if err != nil {
		return app.Accepted{}, err
	}
	return out, nil
}

// team runs one audited change of people or roles, one at a time.
func (s *Store) team(ctx context.Context, m app.Mutation, fn func(context.Context, *qadmin.Queries) (app.MutationResult, []app.AuditEvent, error)) (app.MutationResult, error) {
	if s == nil || s.Pool == nil || s.NewID == nil || s.Random == nil {
		return app.MutationResult{}, domain.ErrUnavailable
	}
	return s.Mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (app.MutationResult, []app.AuditEvent, error) {
		q := qadmin.New(tx)
		if err := q.LockTeam(ctx); err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		return fn(ctx, q)
	})
}

// roleIDs puts the roles that a person lost in a stable order.
func roleIDs(rows []pgtype.UUID) []string {
	ids := make([]string, len(rows))
	for i, id := range rows {
		ids[i] = idstr(id)
	}
	slices.Sort(ids)
	return ids
}

func setRoles(ctx context.Context, q *qadmin.Queries, member string, roles []string) error {
	if len(roles) == 0 {
		return nil
	}
	ids := make([]pgtype.UUID, len(roles))
	for i, id := range roles {
		ids[i] = uid(id)
	}
	added, err := q.AddMemberRoles(ctx, qadmin.AddMemberRolesParams{MemberID: uid(member), RoleIds: ids})
	if err != nil {
		return unavailable(err)
	}
	if int(added) != len(roles) {
		return domain.ErrInvalid
	}
	return nil
}

func checkAccount(ctx context.Context, q *qadmin.Queries, id string) error {
	if id == "" {
		return nil
	}
	active, err := q.AccountIsActive(ctx, uid(id))
	if err != nil {
		return unavailable(err)
	}
	if !active {
		return domain.ErrInvalid
	}
	return nil
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return unavailable(err)
}

func taken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return domain.ErrNameTaken
	}
	return unavailable(err)
}
