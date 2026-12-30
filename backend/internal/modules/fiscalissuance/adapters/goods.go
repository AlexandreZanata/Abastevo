package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
)

// PreviewGoods checks legal and ledger authority within the same locked
// transaction as the product revision read. No external I/O or persistence.
func (s Store) PreviewGoods(ctx context.Context, p app.Principal, in app.GoodsPreviewRequest) (app.GoodsPreview, error) {
	reader, ok := s.Authority.(app.ProviderReader)
	if s.admitted != nil || !ok {
		return app.GoodsPreview{}, app.ErrUnavailable
	}
	if orgapi.InPilot(ctx) {
		return app.GoodsPreview{}, app.ErrLegalDenied
	}
	if !in.ValidReferences() {
		return app.GoodsPreview{}, app.ErrInvalid
	}
	var result app.GoodsPreview
	err := s.transaction(ctx, p, app.Policy(false), func(tx pgx.Tx) error {
		issuer, err := reader.FiscalProviderTx(ctx, tx, p, in.EstablishmentID)
		if err != nil {
			return err
		}
		if err = s.issuedBy(ctx, tx, p, in.DraftID, in.EstablishmentID); err != nil {
			return err
		}
		v, at, err := goodsDraftTx(ctx, db.New(tx), p.Scope.OrgID().String(), in.DraftID)
		if err != nil {
			return err
		}
		chosen, err := draftPartyTx(ctx, db.New(tx), p.Scope.OrgID().String(), in.DraftID)
		if err != nil {
			return err
		}
		if err := chosen.AgreesGoods(in); err != nil {
			return err
		}
		snapshot, err := in.Snapshot(issuer, v, at)
		if err != nil {
			return err
		}
		prepare := nfe.PrepareGoods
		if in.IncludeQRPreview {
			prepare = nfe.PrepareGoodsWithQR
		}
		raw, err := prepare(snapshot)
		if err != nil {
			return app.ErrUnavailable
		}
		digest := sha256.Sum256(raw)
		result = app.GoodsPreview{
			DraftID: v.Draft.DraftID, SaleID: v.Draft.SaleID, Model: v.Draft.Model,
			SKU: v.SKU, Unit: v.Unit, Quantity: v.Draft.Quantity, Amount: v.Draft.Amount, ProductRevision: v.Revision,
			EntityID: issuer.EntityID, EntityRevision: issuer.EntityRevision,
			EstablishmentID: issuer.EstablishmentID, EstablishmentRevision: issuer.EstablishmentRevision,
			Layout: "4.00", Environment: 2, Issuance: "BLOCKED", XML: string(raw), SHA256: hex.EncodeToString(digest[:]),
		}
		return nil
	})
	if err != nil {
		return app.GoodsPreview{}, err
	}
	return result, nil
}
