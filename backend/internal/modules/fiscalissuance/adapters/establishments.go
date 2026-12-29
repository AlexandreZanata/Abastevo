package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

// rows selects the postings of one establishment or of the whole company.
type rows struct {
	key   string
	every bool
}

// choose resolves the establishment of a read (B-BR-FIS-202 and 204).
func choose(dir site.Directory, requested string) (rows, error) {
	if requested == site.Company {
		return rows{key: site.Default, every: true}, dir.Whole()
	}
	key, err := dir.Select(requested)
	return rows{key: key}, err
}

func (s Store) directory(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, reach site.Reach) (site.Directory, []app.Declared, error) {
	declared, err := s.Authority.FiscalEstablishmentsTx(ctx, tx, scope)
	if err != nil {
		return site.Directory{}, nil, err
	}
	q, org := db.New(tx), scope.OrgID().String()
	home, err := q.FiscalDefaultEstablishment(ctx, org)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return site.Directory{}, nil, err
	}
	var withdrawn []string
	for _, d := range declared {
		if !d.Active {
			withdrawn = append(withdrawn, d.ID)
		}
	}
	used := map[string]bool{}
	if len(withdrawn) > 0 {
		ids, err := q.FiscalUsedEstablishments(ctx, db.FiscalUsedEstablishmentsParams{OrgID: org, Ids: withdrawn})
		if err != nil {
			return site.Directory{}, nil, err
		}
		for _, id := range ids {
			used[id] = true
		}
	}
	places := make([]site.Place, len(declared))
	for i, d := range declared {
		places[i] = site.Place{ID: d.ID, Entity: d.Root, Declared: d.Active, Used: used[d.ID]}
	}
	dir, err := site.New(places, home, reach)
	if err != nil {
		return site.Directory{}, nil, app.ErrUnavailable
	}
	return dir, declared, nil
}

// located runs work for a member or a signed client whose reach may be only a
// part of the company. The work must take every establishment from dir.
func (s Store) located(ctx context.Context, p app.Principal, policy access.Policy, work func(pgx.Tx, site.Directory) error) error {
	var reach site.Reach
	if s.admitted != nil {
		reach = s.admitted.reach
	}
	return s.open(ctx, p, policy, func(tx pgx.Tx) (err error) {
		reach, err = s.Authority.FiscalReachTx(ctx, tx, p, policy)
		return err
	}, func(tx pgx.Tx) error {
		dir, _, err := s.directory(ctx, tx, p.Scope, reach)
		if err != nil {
			return err
		}
		return work(tx, dir)
	})
}

// Establishments lists what the caller may name in the other operations.
func (s Store) Establishments(ctx context.Context, p app.Principal) (app.Establishments, error) {
	out := app.Establishments{Items: []app.Establishment{}}
	if s.admitted != nil {
		return out, app.ErrUnavailable
	}
	var reach site.Reach
	err := s.open(ctx, p, app.Policy(false), func(tx pgx.Tx) (err error) {
		reach, err = s.Authority.FiscalReachTx(ctx, tx, p, app.Policy(false))
		return err
	}, func(tx pgx.Tx) error {
		dir, declared, err := s.directory(ctx, tx, p.Scope, reach)
		if err != nil {
			return err
		}
		_, err = dir.Select("")
		out.Required, out.Undecided, out.Company = errors.Is(err, site.ErrRequired), !dir.Decided(), reach.All
		facts, groups := map[string]app.Declared{}, map[string]int{}
		for _, d := range declared {
			facts[d.ID] = d
		}
		for _, place := range dir.Visible() {
			d := facts[place.ID]
			if groups[d.Root] == 0 {
				groups[d.Root] = len(groups) + 1
			}
			out.Items = append(out.Items, app.Establishment{ID: d.ID, Name: d.Name, Suffix: d.Suffix, Role: d.Role,
				Group: groups[d.Root], Default: dir.Identity(site.Default) == d.ID, Active: d.Active})
		}
		return nil
	})
	if err != nil {
		return app.Establishments{}, err
	}
	return out, nil
}

// ChooseDefault records once which establishment the earlier postings belong
// to (B-BR-FIS-201). It needs the role for the whole company.
func (s Store) ChooseDefault(ctx context.Context, p app.Principal, id, establishment string) (bool, error) {
	if s.admitted != nil {
		return false, app.ErrUnavailable
	}
	if establishment == "" || !app.ValidEstablishment(establishment, false) {
		return false, app.ErrInvalid
	}
	return s.change(ctx, p, id, defaultAction, establishment, func(q *db.Queries, _ pgx.Tx, dir site.Directory) error {
		if err := dir.Choose(establishment); err != nil {
			return err
		}
		return s.setDefault(ctx, q, p, id, establishment)
	})
}

func (s Store) setDefault(ctx context.Context, q *db.Queries, p app.Principal, id, establishment string) error {
	return q.FiscalSetDefaultEstablishment(ctx, db.FiscalSetDefaultEstablishmentParams{
		OrgID: p.Scope.OrgID().String(), EstablishmentID: establishment, OperationID: id, Member: p.Member})
}

// issuedBy refuses a document of an establishment that did not make the sale
// (B-BR-FIS-209). The caller already proved authority over the company.
func (s Store) issuedBy(ctx context.Context, tx pgx.Tx, p app.Principal, draftID, establishment string) error {
	key, err := db.New(tx).FiscalDraftEstablishment(ctx, db.FiscalDraftEstablishmentParams{OrgID: p.Scope.OrgID().String(), DraftID: draftID})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ErrMissing
	}
	if err != nil {
		return err
	}
	dir, _, err := s.directory(ctx, tx, p.Scope, site.Reach{All: true})
	if err != nil {
		return err
	}
	return dir.Record(key, establishment)
}

// child records one more row of a composite command. Its audit target points
// back to the parent, and its identifier is minted only on the first run.
func (s Store) child(ctx context.Context, tx pgx.Tx, p app.Principal, parent, action, target string, binding []any, work func(*db.Queries, string) error) error {
	id, err := jobs.NewUUIDv4()
	if err != nil {
		return app.ErrUnavailable
	}
	raw, err := json.Marshal(binding)
	if err != nil {
		return app.ErrUnavailable
	}
	hash := sha256.Sum256(raw)
	receipt := audit.Event{OperationID: id, Action: action, ActorID: p.Actor.AccountID, TargetType: target, TargetID: parent, RequestHash: hex.EncodeToString(hash[:])}
	replay, err := s.Audit.RecordChangeTx(ctx, tx, p.Scope, receipt, func(_ context.Context, tx pgx.Tx) error { return work(db.New(tx), id) })
	if err != nil {
		return err
	}
	if replay {
		return app.ErrConflict
	}
	return nil
}
