package adapters

import (
	"context"
	"errors"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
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
	err := s.transaction(ctx, p, app.Policy(false), func(tx pgx.Tx) error {
		row, err := db.New(tx).FiscalReviewService(ctx, db.FiscalReviewServiceParams{
			OrgID: p.Scope.OrgID().String(), DraftID: in.DraftID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrMissing
		}
		if err != nil {
			return err
		}
		findings, err := in.Findings(row.ReviewDay)
		if err != nil || !audit.ValidID(row.SaleID) || row.Revenue <= 0 || row.Revenue > ledger.MaxValueCentavos {
			return app.ErrUnavailable
		}
		result = app.ServiceReview{
			DraftID: in.DraftID, SaleID: row.SaleID, Amount: row.Revenue,
			Day: row.ReviewDay, Issuance: "BLOCKED", Findings: findings,
		}
		return nil
	})
	if err != nil {
		return app.ServiceReview{}, err
	}
	return result, nil
}
