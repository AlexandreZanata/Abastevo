package adapters

import (
	"context"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

// goodsDocumentTx resolves all current product declarations in a single
// ordered query. Never read sale amounts or payments from the preview request.
func goodsDocumentTx(ctx context.Context, q *db.Queries, org string, head db.FiscalGoodsDraftRow) (*app.GoodsDocument, error) {
	lines, err := q.FiscalOrderPreviewLines(ctx, db.FiscalOrderPreviewLinesParams{OrgID: org, OrderID: head.SaleID})
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 || len(lines) > goods.MaxItems || lines[0].SaleID != head.SaleID {
		return nil, app.ErrUnavailable
	}
	out := app.GoodsDocument{Model: head.Model, ExternalNumber: head.ExternalNumber, Discount: head.DiscountCentavos, Freight: head.FreightCentavos, Total: head.TotalCentavos}
	var net int64
	for i, line := range lines {
		if int(line.LineNo) != i+1 || line.Revenue <= 0 || line.Revenue != line.GrossCentavos-line.DiscountCentavos+line.FreightCentavos {
			return nil, app.ErrUnavailable
		}
		net += line.Revenue
		v := app.Product{SKU: line.Sku, Unit: line.Unit, Status: "MISSING", Issuance: "BLOCKED"}
		if line.Revision != 0 {
			v, err = declaredProduct(v, db.FiscalProductLatestRow{Revision: line.Revision, Description: line.Description, Ncm: line.Ncm, Origin: line.Origin, Gtin: line.Gtin, Cest: line.Cest})
			if err != nil {
				return nil, err
			}
		}
		out.Items = append(out.Items, app.GoodsDocumentItem{SaleID: line.SaleID, SKU: line.Sku, Unit: line.Unit, Quantity: line.QuantityMilli,
			Amount: line.GrossCentavos, Discount: line.DiscountCentavos, Freight: line.FreightCentavos, ProductRevision: line.Revision, Product: v})
	}
	payments, err := q.FiscalOrderPreviewPayments(ctx, db.FiscalOrderPreviewPaymentsParams{OrgID: org, OrderID: head.SaleID})
	if err != nil {
		return nil, err
	}
	if len(payments) == 0 || len(payments) > goods.MaxPayments || net != out.Total {
		return nil, app.ErrUnavailable
	}
	for i, pay := range payments {
		method := goods.Method(pay.Method)
		if int(pay.PaymentNo) != i+1 || !method.Valid() || pay.AmountCentavos <= 0 {
			return nil, app.ErrUnavailable
		}
		out.Payments = append(out.Payments, app.GoodsDocumentPayment{Method: method, Amount: pay.AmountCentavos})
		net -= pay.AmountCentavos
	}
	if net != 0 {
		return nil, app.ErrUnavailable
	}
	return &out, nil
}
