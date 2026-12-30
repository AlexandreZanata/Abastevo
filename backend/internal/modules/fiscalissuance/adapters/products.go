package adapters

import (
	"context"
	"errors"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/ncm"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// productTx always resolves a known merchandise SKU. A declaration is
// independent of the balance and does not acquire a posting date or change
// the valuation. Revisions survive depletion and subsequent restocking.
func productTx(ctx context.Context, q *db.Queries, org, sku string) (app.Product, error) {
	unit, err := q.FiscalItemUnit(ctx, db.FiscalItemUnitParams{OrgID: org, Sku: sku})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Product{}, app.ErrMissing
	}
	if err != nil {
		return app.Product{}, err
	}
	v := app.Product{SKU: sku, Unit: unit, Status: "MISSING", Issuance: "BLOCKED"}
	row, err := q.FiscalProductLatest(ctx, db.FiscalProductLatestParams{OrgID: org, Sku: sku})
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return app.Product{}, err
	}
	return declaredProduct(v, row)
}

func declaredProduct(v app.Product, row db.FiscalProductLatestRow) (app.Product, error) {
	profile := product.Profile{Description: row.Description, NCM: row.Ncm, Origin: row.Origin, GTIN: row.Gtin, CEST: row.Cest}
	if row.Revision < 1 || row.Revision > product.MaxRevision || !profile.Valid() {
		return app.Product{}, app.ErrUnavailable
	}
	reference, ok := ncm.Lookup(profile.NCM)
	if !ok {
		return app.Product{}, app.ErrUnavailable
	}
	v.Status, v.Revision, v.Profile = "DECLARED", row.Revision, &profile
	v.NCMReference = &reference
	return v, nil
}

func (s Store) ReadProduct(ctx context.Context, p app.Principal, in app.ProductLookup) (app.Product, error) {
	if s.admitted != nil {
		return app.Product{}, app.ErrUnavailable
	}
	if !in.Valid() {
		return app.Product{}, app.ErrInvalid
	}
	var out app.Product
	err := s.transaction(ctx, p, app.Policy(false), func(tx pgx.Tx) error {
		org := p.Scope.OrgID().String()
		q := db.New(tx)
		if in.DraftID == "" {
			var err error
			out, err = productTx(ctx, q, org, in.SKU)
			return err
		}
		var err error
		out, _, err = reviewGoodsDraftTx(ctx, q, org, in.DraftID, true)
		return err
	})
	if err != nil {
		return app.Product{}, err
	}
	return out, nil
}

// The private numbering journal understands only the sealed one-sale format.
func goodsDraftTx(ctx context.Context, q *db.Queries, org, draftID string) (app.Product, time.Time, error) {
	return reviewGoodsDraftTx(ctx, q, org, draftID, false)
}

// The panel may review an entire commercial sale. The numbering journal
// must refuse it before preparing or sealing any single-item bytes.
func reviewGoodsDraftTx(ctx context.Context, q *db.Queries, org, draftID string, allowDocument bool) (app.Product, time.Time, error) {
	row, err := q.FiscalGoodsDraft(ctx, db.FiscalGoodsDraftParams{OrgID: org, DraftID: draftID})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Product{}, time.Time{}, app.ErrMissing
	}
	if err != nil {
		return app.Product{}, time.Time{}, err
	}
	if row.ExternalNumber != "" && !allowDocument {
		return app.Product{}, time.Time{}, app.ErrMissing
	}
	if !row.ReviewAt.Valid || !audit.ValidID(row.SaleID) || row.QuantityMilli < 1 || row.QuantityMilli > ledger.MaxQuantityMilli ||
		row.Revenue < 1 || row.Revenue > ledger.MaxValueCentavos {
		return app.Product{}, time.Time{}, app.ErrUnavailable
	}
	out, err := productTx(ctx, q, org, row.Sku)
	if err != nil {
		return app.Product{}, time.Time{}, err
	}
	if out.Unit != row.Unit {
		return app.Product{}, time.Time{}, app.ErrUnavailable
	}
	out.Draft = &app.GoodsDraft{DraftID: draftID, SaleID: row.SaleID, Model: row.Model, Quantity: row.QuantityMilli, Amount: row.Revenue}
	if row.ExternalNumber != "" {
		out.Draft.Document, err = goodsDocumentTx(ctx, q, org, row)
		if err != nil {
			return app.Product{}, time.Time{}, err
		}
	}
	return out, row.ReviewAt.Time, nil
}

func (s Store) SaveProduct(ctx context.Context, p app.Principal, id string, in app.ProductInput) (bool, error) {
	if s.admitted != nil {
		return false, app.ErrUnavailable
	}
	if !in.Valid() {
		return false, app.ErrInvalid
	}
	org := p.Scope.OrgID().String()
	return s.change(ctx, p, id, productAction, in, func(q *db.Queries, _ pgx.Tx, _ site.Directory) error {
		v, err := productTx(ctx, q, org, in.SKU)
		if err != nil {
			return err
		}
		if v.Revision != in.ExpectedRevision || v.Revision == product.MaxRevision {
			return app.ErrConflict
		}
		profile := in.Profile
		return q.FiscalProductDeclare(ctx, db.FiscalProductDeclareParams{
			OrgID: org, OperationID: id, Member: p.Member, Sku: v.SKU, Revision: v.Revision + 1,
			Description: profile.Description, Ncm: profile.NCM, Origin: profile.Origin, Gtin: profile.GTIN, Cest: profile.CEST})
	})
}
