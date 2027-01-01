package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/settlement"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func allowance(s app.Status) app.Usage {
	limit := client.Limit(s.Plan)
	if s.State != settlement.Active && s.State != settlement.Grace || !s.CanWrite || s.TermStart <= 0 ||
		s.TermEnd <= s.TermStart || s.AccessEnd < s.TermEnd || limit == 0 {
		return app.Usage{}
	}
	return app.Usage{Enabled: true, Plan: s.Plan, TermStart: s.TermStart, TermEnd: s.TermEnd, AccessEnd: s.AccessEnd, Limit: limit}
}
func termUsage(ctx context.Context, q *db.Queries, org string, u app.Usage) (app.Usage, *client.Activity, error) {
	if !u.Enabled {
		return u, &client.Activity{}, nil
	}
	row, err := q.FiscalClientUsed(ctx, db.FiscalClientUsedParams{OrgID: org, TermStart: u.TermStart})
	if errors.Is(err, pgx.ErrNoRows) {
		return u, &client.Activity{}, nil
	}
	if err != nil || row.TermEnd != u.TermEnd || row.Plan != u.Plan || row.Used < 0 || row.Used > u.Limit {
		return app.Usage{}, nil, app.ErrUnavailable
	}
	activity := client.Activity{Since: row.ObservedFrom, Replays: row.Replays, Refusals: row.Refusals,
		QuotaExceeded: row.QuotaExceeded, RateLimited: row.RateLimited}
	if !activity.Valid(u.TermStart, u.TermEnd) {
		return app.Usage{}, nil, app.ErrUnavailable
	}
	u.Used = row.Used
	return u, &activity, nil
}

func (s Store) Clients(ctx context.Context, p app.Principal) (app.ClientList, error) {
	out := app.ClientList{Clients: []app.ClientView{}}
	err := s.transaction(ctx, p, app.ClientPolicy("list"), func(tx pgx.Tx) error {
		q := db.New(tx)
		org := p.Scope.OrgID().String()
		state, err := s.status(ctx, tx, p)
		if err != nil {
			return err
		}
		out.Usage, out.Activity, err = termUsage(ctx, q, org, allowance(state))
		if err != nil {
			return err
		}
		rows, err := q.FiscalActiveClients(ctx, org)
		if err != nil || len(rows) > client.MaxClients {
			return app.ErrUnavailable
		}
		for _, row := range rows {
			sum := sha256.Sum256(row.PublicKey)
			out.Clients = append(out.Clients, app.ClientView{ID: row.ClientID, Fingerprint: hex.EncodeToString(sum[:]), Scopes: row.Scopes, Establishments: row.EstablishmentIds, CreatedAt: row.CreatedAt.Time.UTC(), ExpiresAt: row.ExpiresAt.Time.UTC()})
		}
		return nil
	})
	if err != nil {
		return app.ClientList{}, err
	}
	return out, nil
}

func (s Store) Grant(ctx context.Context, p app.Principal, id string, g app.ClientGrant) (bool, error) {
	key, ok := client.DecodeKey(g.PublicKey)
	if !ok || !client.ValidGrant(g.Scopes, g.Days) || !app.ValidEstablishments(g.Establishments) {
		return false, app.ErrInvalid
	}
	return s.manageClient(ctx, p, "grant", id, id, g, func(tx pgx.Tx, q *db.Queries) error {
		state, err := s.status(ctx, tx, p)
		if err != nil {
			return err
		}
		if !allowance(state).Enabled {
			return access.ErrEntitlementRequired
		}
		dir, _, err := s.directory(ctx, tx, p.Scope, site.Reach{All: true})
		if err != nil {
			return err
		}
		if err = dir.Grant(g.Establishments); err != nil {
			return err
		}
		org := p.Scope.OrgID().String()
		owner, err := q.FiscalOwnerMandate(ctx, db.FiscalOwnerMandateParams{OrgID: org, OwnerID: p.Member})
		if err != nil {
			return app.ErrUnavailable
		}
		active, err := q.FiscalActiveClients(ctx, org)
		if err != nil {
			return err
		}
		if len(active) >= client.MaxClients {
			return app.ErrConflict
		}
		return q.GrantFiscalClient(ctx, db.GrantFiscalClientParams{OrgID: org, ClientID: id, OwnerID: p.Member, AccountID: p.Actor.AccountID, AssignmentID: owner, PublicKey: key, Scopes: g.Scopes, EstablishmentIds: g.Establishments, Days: int32(g.Days)})
	})
}
func (s Store) Revoke(ctx context.Context, p app.Principal, id, target string) (bool, error) {
	if id == target {
		return false, app.ErrInvalid
	}
	return s.manageClient(ctx, p, "revoke", id, target, target, func(_ pgx.Tx, q *db.Queries) error {
		n, err := q.RevokeFiscalClient(ctx, db.RevokeFiscalClientParams{OrgID: p.Scope.OrgID().String(), OperationID: id, ClientID: target})
		if err != nil {
			return err
		}
		if n != 1 {
			return app.ErrMissing
		}
		return nil
	})
}
func (s Store) manageClient(ctx context.Context, p app.Principal, action, id, target string, payload any, work func(pgx.Tx, *db.Queries) error) (bool, error) {
	if !audit.ValidID(id) || !audit.ValidID(target) {
		return false, app.ErrInvalid
	}
	raw, err := json.Marshal([]any{"fiscal.client.v1", p.Scope.OrgID().String(), p.Member, action, target, payload})
	if err != nil {
		return false, app.ErrInvalid
	}
	digest := sha256.Sum256(raw)
	name := "fiscal.client.granted"
	if action == "revoke" {
		name = "fiscal.client.revoked"
	}
	evt := audit.Event{ActorID: p.Actor.AccountID, Action: name, TargetType: "fiscal.client", TargetID: target, OperationID: id, RequestHash: hex.EncodeToString(digest[:])}
	var replay bool
	err = s.transaction(ctx, p, app.ClientPolicy(action), func(tx pgx.Tx) error {
		var e error
		replay, e = s.Audit.RecordChangeTx(ctx, tx, p.Scope, evt, func(_ context.Context, tx pgx.Tx) error { return work(tx, db.New(tx)) })
		return e
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.TableName == "org_fiscal_clients" {
		return false, app.ErrConflict
	}
	return replay, err
}
