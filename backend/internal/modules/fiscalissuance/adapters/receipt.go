package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/jackc/pgx/v5"
)

// authorizeReceipt checks current reach under the organization lock. Exact
// retries use only entry IDs bound by the audit hash. A signed status read
// can also ask about an entry posted by someone else. Neither requires a
// writable period or an unchanged balance (B-BR-FIS-007, 193, 207 and 208).
func (s Store) authorizeReceipt(ctx context.Context, tx pgx.Tx, p app.Principal, dir site.Directory, id, action string, entries []string) error {
	switch action {
	case productAction, partyAction, partyChoiceAction:
		// These operations have already passed the company-wide guard.
		return nil
	case defaultAction:
		return dir.Whole()
	case entryAction:
		entries = []string{id}
	case draftAction, scheduleAction:
		if len(entries) != 1 {
			return app.ErrUnavailable
		}
	case cashAction, reconcileAction:
		if len(entries) == 0 {
			return app.ErrUnavailable
		}
	default:
		return app.ErrUnavailable
	}
	q, org := db.New(tx), p.Scope.OrgID().String()
	places, err := q.FiscalReceiptPlaces(ctx, db.FiscalReceiptPlacesParams{OrgID: org, EntryIds: entries})
	if err != nil {
		return err
	}
	if len(places) != len(entries) {
		return app.ErrUnavailable
	}
	for _, place := range places {
		if err := dir.Record(place.EstablishmentID, ""); err != nil {
			if action == reconcileAction {
				return app.ErrConflict
			}
			return app.ErrMissing
		}
		if action == draftAction {
			return s.mayPrepare(ctx, tx, p, place.EstablishmentID)
		}
		if action == entryAction && place.Commercial {
			return s.orderAuthority(ctx, tx, p, place.EstablishmentID)
		}
		if place.OpeningCash {
			if err := s.panelCash(ctx, tx, p, place.EstablishmentID); err != nil {
				return err
			}
		}
		if place.OtherID != "" && dir.Record(place.OtherID, "") != nil {
			return app.ErrMissing
		}
	}
	return nil
}
