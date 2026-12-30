package adapters

import (
	"context"
	"errors"
	"fmt"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/pautaaffiliate"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/application"
	"github.com/jackc/pgx/v5"
)

// unavailable keeps the error of the database for the class in the log.
func unavailable(err error) error { return fmt.Errorf("%w: %w", auth.ErrUnavailable, err) }

func (s Store) Save(ctx context.Context, tx pgx.Tx, in app.Partner) (*app.Partner, error) {
	if !s.Enabled {
		return nil, auth.ErrNotFound
	}
	owner, err := uid(in.PartnerID)
	if err != nil {
		return nil, auth.ErrInvalid
	}
	db := q.New(tx)
	status, err := db.LockAccount(ctx, owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrNotFound
	}
	if err != nil {
		return nil, unavailable(err)
	}
	if status != "active" && (in.Active || in.Revision == 0) {
		return nil, auth.ErrConflict
	}
	var previous *app.Partner
	var changed int64
	if in.Revision == 0 {
		changed, err = db.CreatePartner(ctx, q.CreatePartnerParams{Code: in.Code, PartnerID: owner, Bps: in.BPS, Active: in.Active})
	} else {
		row, readErr := db.ReadPartner(ctx, in.Code)
		if errors.Is(readErr, pgx.ErrNoRows) {
			return nil, auth.ErrNotFound
		}
		if readErr != nil {
			return nil, unavailable(readErr)
		}
		if row.Revision != in.Revision || row.PartnerID != owner {
			return nil, auth.ErrConflict
		}
		previous = &app.Partner{PartnerID: in.PartnerID, Code: in.Code, Active: row.Active, BPS: row.Bps, Revision: row.Revision}
		changed, err = db.UpdatePartner(ctx, q.UpdatePartnerParams{Code: in.Code, PartnerID: owner, Bps: in.BPS, Active: in.Active, Revision: in.Revision})
	}
	if err != nil {
		return nil, unavailable(err)
	}
	if changed != 1 {
		return nil, auth.ErrConflict
	}
	return previous, nil
}

func (s Store) Summary(ctx context.Context, tx pgx.Tx, after string, live bool) ([]app.Summary, error) {
	rows, err := q.New(tx).PartnerSummary(ctx, q.PartnerSummaryParams{AfterCode: after, Live: live})
	if err != nil {
		return nil, unavailable(err)
	}
	items := make([]app.Summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, app.Summary{
			Partner:   app.Partner{Code: row.Code, PartnerID: row.PartnerID.String(), BPS: row.Bps, Active: row.Active, Revision: row.Revision},
			Checkouts: row.Checkouts, ViaCode: row.Checkouts - row.ViaCookie, ViaCookie: row.ViaCookie,
			Invoices: row.Invoices, Gross: row.Gross, Refunded: row.Refunded, Commission: row.Commission,
		})
	}
	return items, nil
}
