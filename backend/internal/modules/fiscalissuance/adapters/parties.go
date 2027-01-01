package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/party"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

const (
	partyAction       = "fiscal.party.saved"
	partyEraseAction  = "fiscal.party.erased"
	partyChoiceAction = "fiscal.draft.party_chosen"
)

func (s Store) Parties(ctx context.Context, p app.Principal, in app.PartyQuery) (app.PartyList, error) {
	out := app.PartyList{Items: []app.PartyRow{}}
	if s.admitted != nil {
		return out, app.ErrUnavailable
	}
	if !in.Valid() {
		return out, app.ErrInvalid
	}
	err := s.journal(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		if err := dir.Whole(); err != nil {
			return err
		}
		q, org := db.New(tx), p.Scope.OrgID().String()
		query := db.FiscalPartiesParams{OrgID: org, Role: in.Role, Name: in.Search, AfterParty: in.After.PartyID, AfterRevision: in.After.Revision}
		if party.DocumentKind(in.Search) != "" {
			query.Name, query.Document = "", in.Search
		}
		if in.After.PartyID != "" {
			found, err := q.FiscalPartyPosition(ctx, db.FiscalPartyPositionParams{OrgID: org, PartyID: in.After.PartyID, Revision: in.After.Revision})
			if err != nil {
				return err
			}
			if !found {
				return app.ErrConflict
			}
		}
		rows, err := q.FiscalParties(ctx, query)
		if err != nil {
			return err
		}
		if out.More = len(rows) > app.PartyPage; out.More {
			rows = rows[:app.PartyPage]
			last := rows[app.PartyPage-1]
			out.Next = app.PartyPosition{PartyID: last.PartyID, Revision: last.Revision}
		}
		for _, r := range rows {
			out.Items = append(out.Items, app.PartyRow{ID: r.PartyID, Revision: r.Revision, Role: r.Role, Name: r.Name,
				Kind: party.DocumentKind(r.Document), Document: party.Mask(r.Document), City: r.MunicipalityCode})
		}
		return nil
	})
	if err != nil {
		return app.PartyList{}, err
	}
	return out, nil
}

// partyTx reads one revision. A missing record means that the party was
// erased: the row policy allows no other deletion.
func partyTx(ctx context.Context, q *db.Queries, org string, view app.PartyView) (app.PartyView, error) {
	row, err := q.FiscalPartyDetails(ctx, db.FiscalPartyDetailsParams{OrgID: org, PartyID: view.ID, Revision: view.Revision})
	if errors.Is(err, pgx.ErrNoRows) {
		view.State = app.PartyErased
		return view, nil
	}
	if err != nil {
		return app.PartyView{}, err
	}
	found := party.Party{Role: row.Role, Name: row.Name, Document: row.Document, Indicator: row.IeIndicator, StateRegistration: row.StateRegistration,
		Street: row.Street, StreetNumber: row.StreetNumber, Complement: row.Complement, District: row.District, PostalCode: row.PostalCode,
		City: row.MunicipalityCode, SupplierID: row.SupplierID}
	if !found.Valid() {
		return app.PartyView{}, app.ErrUnavailable
	}
	view.State, view.Kind, view.Party = app.PartyActive, party.DocumentKind(found.Document), &found
	return view, nil
}

func (s Store) ReadParty(ctx context.Context, p app.Principal, id string) (app.PartyView, error) {
	if s.admitted != nil {
		return app.PartyView{}, app.ErrUnavailable
	}
	if !audit.ValidID(id) {
		return app.PartyView{}, app.ErrInvalid
	}
	var out app.PartyView
	err := s.transaction(ctx, p, app.Policy(false), func(tx pgx.Tx) error {
		q, org := db.New(tx), p.Scope.OrgID().String()
		last, err := latestParty(ctx, q, org, id)
		if err != nil {
			return err
		}
		out, err = partyTx(ctx, q, org, app.PartyView{ID: id, Revision: last.Revision, At: last.RecordedAt.Time.UTC()})
		if err == nil && out.State != last.State {
			return app.ErrUnavailable
		}
		return err
	})
	if err != nil {
		return app.PartyView{}, err
	}
	return out, nil
}

func latestParty(ctx context.Context, q *db.Queries, org, id string) (db.FiscalPartyLatestRow, error) {
	last, err := q.FiscalPartyLatest(ctx, db.FiscalPartyLatestParams{OrgID: org, PartyID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return last, app.ErrMissing
	}
	if err == nil && (!last.RecordedAt.Valid || last.Revision < 1 || last.Revision > party.MaxRevision) {
		return last, app.ErrUnavailable
	}
	return last, err
}

// SaveParty appends a revision (B-BR-FIS-231). The organization write lock
// serializes it with every other save, choice and erasure.
func (s Store) SaveParty(ctx context.Context, p app.Principal, id string, in app.PartyInput) (bool, error) {
	if s.admitted != nil {
		return false, app.ErrUnavailable
	}
	if !in.Valid() || in.Nonce == id {
		return false, app.ErrInvalid
	}
	org, v := p.Scope.OrgID().String(), in.Party
	return s.change(ctx, p, id, partyAction, in, func(q *db.Queries, _ pgx.Tx, _ site.Directory) error {
		last, err := latestParty(ctx, q, org, in.ID)
		if errors.Is(err, app.ErrMissing) && in.Expected == 0 {
			err = nil
		}
		if err != nil {
			return err
		}
		if last.State == app.PartyErased {
			return app.ErrMissing
		}
		if last.Revision != in.Expected {
			return app.ErrConflict
		}
		if v.Document != "" {
			taken, err := q.FiscalPartyDocumentTaken(ctx, db.FiscalPartyDocumentTakenParams{OrgID: org, Document: v.Document, PartyID: in.ID})
			if err != nil {
				return err
			}
			if taken {
				return app.ErrPartyDocument
			}
		}
		if v.SupplierID != "" {
			matches, err := q.FiscalPartySupplier(ctx, db.FiscalPartySupplierParams{OrgID: org, SupplierID: v.SupplierID, Document: v.Document})
			if errors.Is(err, pgx.ErrNoRows) || err == nil && !matches {
				return app.ErrPartySupplier
			}
			if err != nil {
				return err
			}
		}
		next := last.Revision + 1
		if err := q.FiscalPartyRevision(ctx, db.FiscalPartyRevisionParams{OrgID: org, OperationID: id, Member: p.Member, PartyID: in.ID, Revision: next, State: app.PartyActive}); err != nil {
			return err
		}
		return q.FiscalPartyRecord(ctx, db.FiscalPartyRecordParams{OrgID: org, PartyID: in.ID, Revision: next, Role: v.Role, Name: v.Name,
			Document: v.Document, IeIndicator: v.Indicator, StateRegistration: v.StateRegistration, Street: v.Street, StreetNumber: v.StreetNumber,
			Complement: v.Complement, District: v.District, PostalCode: v.PostalCode, MunicipalityCode: v.City, SupplierID: v.SupplierID})
	})
}

// EraseParty removes the values of a person (B-BR-FIS-236). It does not pass
// through change, because a company without a subscription must also be able
// to answer a request of that person.
func (s Store) EraseParty(ctx context.Context, p app.Principal, id string, in app.PartyErasure) (bool, error) {
	if s.admitted != nil {
		return false, app.ErrUnavailable
	}
	if !audit.ValidID(id) || !in.Valid() {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	raw, err := json.Marshal([]any{1, org, p.Member, partyEraseAction, in})
	if err != nil {
		return false, app.ErrUnavailable
	}
	digest := sha256.Sum256(raw)
	event := audit.Event{OperationID: id, ActorID: p.Actor.AccountID, Action: partyEraseAction, TargetType: "fiscal.party", TargetID: in.ID, RequestHash: hex.EncodeToString(digest[:])}
	var replay bool
	err = s.transaction(ctx, p, app.Policy(true), func(tx pgx.Tx) error {
		var e error
		replay, e = s.Audit.RecordChangeTx(ctx, tx, p.Scope, event, func(ctx context.Context, tx pgx.Tx) error {
			q := db.New(tx)
			last, err := latestParty(ctx, q, org, in.ID)
			if err != nil {
				return err
			}
			if last.State == app.PartyErased {
				return app.ErrMissing
			}
			if last.Revision != in.Expected {
				return app.ErrConflict
			}
			if err := q.FiscalPartyRevision(ctx, db.FiscalPartyRevisionParams{OrgID: org, OperationID: id, Member: p.Member, PartyID: in.ID, Revision: last.Revision + 1, State: app.PartyErased}); err != nil {
				return err
			}
			// Every earlier revision has one record. Fewer deleted rows would
			// leave the person behind an answer that says otherwise.
			n, err := q.FiscalPartyErase(ctx, db.FiscalPartyEraseParams{OrgID: org, PartyID: in.ID})
			if err == nil && n != last.Revision {
				return app.ErrUnavailable
			}
			return err
		})
		return e
	})
	return replay, err
}

// draftPartyTx resolves the frozen choice of an open draft.
func draftPartyTx(ctx context.Context, q *db.Queries, org, draftID string) (app.DraftParty, error) {
	row, err := q.FiscalPartyDraft(ctx, db.FiscalPartyDraftParams{OrgID: org, DraftID: draftID})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.DraftParty{}, app.ErrMissing
	}
	if err != nil {
		return app.DraftParty{}, err
	}
	out := app.DraftParty{DraftID: draftID, Model: row.Model, Choice: row.Choice, Reserved: row.Reserved}
	if row.PartyID == "" {
		return out, nil
	}
	view, err := partyTx(ctx, q, org, app.PartyView{ID: row.PartyID, Revision: row.PartyRevision})
	if err != nil {
		return app.DraftParty{}, err
	}
	out.Frozen = &view
	return out, nil
}

func (s Store) DraftParty(ctx context.Context, p app.Principal, draftID string) (app.DraftParty, error) {
	if s.admitted != nil {
		return app.DraftParty{}, app.ErrUnavailable
	}
	if !audit.ValidID(draftID) {
		return app.DraftParty{}, app.ErrInvalid
	}
	var out app.DraftParty
	err := s.transaction(ctx, p, app.Policy(false), func(tx pgx.Tx) error {
		var err error
		out, err = draftPartyTx(ctx, db.New(tx), p.Scope.OrgID().String(), draftID)
		return err
	})
	if err != nil {
		return app.DraftParty{}, err
	}
	return out, nil
}

// ChooseParty freezes the current revision of a customer on an open draft, or
// removes the choice (B-BR-FIS-233).
func (s Store) ChooseParty(ctx context.Context, p app.Principal, id string, in app.PartyChoice) (bool, error) {
	if s.admitted != nil {
		return false, app.ErrUnavailable
	}
	if !in.Valid() {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	return s.change(ctx, p, id, partyChoiceAction, in, func(q *db.Queries, _ pgx.Tx, _ site.Directory) error {
		draft, err := draftPartyTx(ctx, q, org, in.DraftID)
		if err != nil {
			return err
		}
		if draft.Reserved {
			return app.ErrDraftReserved
		}
		if draft.Choice != in.Expected || in.PartyID == "" && draft.Frozen == nil {
			return app.ErrConflict
		}
		if in.PartyID != "" {
			last, err := latestParty(ctx, q, org, in.PartyID)
			if err != nil {
				return err
			}
			if last.State == app.PartyErased {
				return app.ErrMissing
			}
			if last.Revision != in.Revision {
				return app.ErrConflict
			}
			view, err := partyTx(ctx, q, org, app.PartyView{ID: in.PartyID, Revision: in.Revision})
			if err != nil {
				return err
			}
			if view.Party == nil || !view.Party.Buys() {
				return app.ErrInvalid
			}
		}
		return q.FiscalPartyChoose(ctx, db.FiscalPartyChooseParams{OrgID: org, OperationID: id, Member: p.Member, DraftID: in.DraftID,
			Choice: draft.Choice + 1, PartyID: in.PartyID, PartyRevision: in.Revision})
	})
}
