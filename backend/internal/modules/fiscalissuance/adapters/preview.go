package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfse"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
)

// PreviewService binds an unsigned synthetic preview to current data.
// It cannot reserve numbers, request signatures or contact a tax authority.
func (s Store) PreviewService(ctx context.Context, p app.Principal, in app.DPSPreviewInput) (app.DPSPreview, error) {
	reader, ok := s.Authority.(app.ProviderReader)
	if s.admitted != nil || !ok {
		return app.DPSPreview{}, app.ErrUnavailable
	}
	if orgapi.InPilot(ctx) {
		return app.DPSPreview{}, app.ErrLegalDenied
	}
	if !in.ValidReferences() {
		return app.DPSPreview{}, app.ErrInvalid
	}
	var result app.DPSPreview
	err := s.transaction(ctx, p, app.Policy(false), func(tx pgx.Tx) error {
		provider, err := reader.FiscalProviderTx(ctx, tx, p, in.EstablishmentID)
		if err != nil {
			return err
		}
		row, at, err := reviewServiceTx(ctx, tx, p, in.DraftReview)
		if err != nil {
			return err
		}
		chosen, err := draftPartyTx(ctx, db.New(tx), p.Scope.OrgID().String(), in.DraftID)
		if err != nil {
			return err
		}
		if err := chosen.AgreesService(in); err != nil {
			return err
		}
		snapshot, err := in.Snapshot(provider, row, at)
		if err != nil {
			return err
		}
		raw, err := nfse.PrepareDPS(snapshot)
		if err != nil {
			return app.ErrUnavailable
		}
		digest := sha256.Sum256(raw)
		result = app.DPSPreview{DraftID: row.DraftID, SaleID: row.SaleID, Amount: row.Amount, Day: row.Day, Issuance: row.Issuance,
			EntityID: provider.EntityID, EntityRevision: provider.EntityRevision, EstablishmentID: provider.EstablishmentID, EstablishmentRevision: provider.EstablishmentRevision,
			Environment: 2, Layout: "1.02", XML: string(raw), SHA256: hex.EncodeToString(digest[:])}
		return nil
	})
	if err != nil {
		return app.DPSPreview{}, err
	}
	return result, nil
}
