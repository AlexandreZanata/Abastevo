package adapters

import (
	"context"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// ReviewService deliberately bypasses saved overview cursors. The current
// journal determines whether the draft is still open at this read.
func (s Store) ReviewService(ctx context.Context, p app.Principal, in app.DraftReview) (app.ServiceReview, error) {
	if s.admitted != nil {
		return app.ServiceReview{}, app.ErrUnavailable
	}
	if !audit.ValidID(in.DraftID) || !in.Valid() {
		return app.ServiceReview{}, app.ErrInvalid
	}
	var result app.ServiceReview
	err := s.located(ctx, p, app.Policy(false), func(tx pgx.Tx, dir site.Directory) error {
		place, e := db.New(tx).FiscalDraftEstablishment(ctx, db.FiscalDraftEstablishmentParams{OrgID: p.Scope.OrgID().String(), DraftID: in.DraftID})
		if errors.Is(e, pgx.ErrNoRows) || e == nil && dir.Record(place, "") != nil {
			return app.ErrMissing
		}
		if e != nil {
			return e
		}
		result, _, e = reviewServiceTx(ctx, tx, p, in)
		return e
	})
	if err != nil {
		return app.ServiceReview{}, err
	}
	return result, nil
}

func reviewServiceTx(ctx context.Context, tx pgx.Tx, p app.Principal, in app.DraftReview) (app.ServiceReview, time.Time, error) {
	row, err := db.New(tx).FiscalReviewService(ctx, db.FiscalReviewServiceParams{
		OrgID: p.Scope.OrgID().String(), DraftID: in.DraftID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ServiceReview{}, time.Time{}, app.ErrMissing
	}
	if err != nil {
		return app.ServiceReview{}, time.Time{}, err
	}
	findings, err := in.Findings(row.ReviewDay)
	if err != nil || !row.ReviewAt.Valid || !audit.ValidID(row.SaleID) || row.Revenue <= 0 || row.Revenue > ledger.MaxValueCentavos {
		return app.ServiceReview{}, time.Time{}, app.ErrUnavailable
	}
	return app.ServiceReview{
		DraftID: in.DraftID, SaleID: row.SaleID, Amount: row.Revenue,
		Day: row.ReviewDay, Issuance: "BLOCKED", Findings: findings,
	}, row.ReviewAt.Time, nil
}
