package application

import (
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// GoodsDocumentReference binds each reviewed declaration to one sale. An
// item may occur several times, so order and sale IDs both matter.
type GoodsDocumentReference struct {
	productPrivate
	SaleID          string `json:"sale_id"`
	SKU             string `json:"sku"`
	ProductRevision int64  `json:"product_revision"`
}

type GoodsDocumentItem struct {
	productPrivate
	SaleID          string  `json:"sale_id"`
	SKU             string  `json:"sku"`
	ProductRevision int64   `json:"product_revision"`
	Unit            string  `json:"unit"`
	Quantity        int64   `json:"quantity_milli"`
	Amount          int64   `json:"amount_centavos"`
	Discount        int64   `json:"discount_centavos"`
	Freight         int64   `json:"freight_centavos"`
	Product         Product `json:"-"`
}

type GoodsDocumentPayment struct {
	productPrivate
	Method goods.Method `json:"method"`
	Amount int64        `json:"amount_centavos"`
}

// GoodsDocument is the recorded commercial sale. Its original payments
// remain unchanged even if their cash reconciliation changes.
type GoodsDocument struct {
	productPrivate
	Model          string                 `json:"model"`
	ExternalNumber string                 `json:"external_number"`
	Discount       int64                  `json:"discount_centavos"`
	Freight        int64                  `json:"freight_centavos"`
	Total          int64                  `json:"total_centavos"`
	Items          []GoodsDocumentItem    `json:"items"`
	Payments       []GoodsDocumentPayment `json:"payments"`
}

func (r GoodsPreviewRequest) validItemReferences() bool {
	if r.DocumentItems == nil {
		return true
	}
	if len(r.DocumentItems) == 0 || len(r.DocumentItems) > goods.MaxItems || r.Model == "65" && !r.IncludeQRPreview {
		return false
	}
	for _, ref := range r.DocumentItems {
		if !audit.ValidID(ref.SaleID) || !code.MatchString(ref.SKU) || ref.ProductRevision < 1 || ref.ProductRevision > product.MaxRevision {
			return false
		}
	}
	return true
}

// DocumentSnapshot rebuilds all items from the journal, using only the
// reviewed identities and revisions from the operator (B-BR-FIS-280).
func (r GoodsPreviewRequest) DocumentSnapshot(p Provider, v Product, at time.Time) (goods.Document, error) {
	if !r.ValidReferences() {
		return goods.Document{}, ErrInvalid
	}
	if v.Draft == nil || v.Draft.Document == nil || len(r.DocumentItems) == 0 {
		return goods.Document{}, ErrMissing
	}
	stored := v.Draft.Document
	if stored.Model != r.Model || len(stored.Items) != len(r.DocumentItems) {
		return goods.Document{}, ErrMissing
	}
	h, err := r.previewHeader(p, v, at)
	if err != nil {
		return goods.Document{}, err
	}
	h.SKU, h.Unit, h.Profile, h.QuantityMilli, h.AmountCentavos = "", "", product.Profile{}, 0, 0
	d := goods.Document{Head: h, Layout: goods.ItemsSimplesV1, DiscountCentavos: stored.Discount, FreightCentavos: stored.Freight}
	for i, line := range stored.Items {
		ref, decl := r.DocumentItems[i], line.Product
		if ref.SaleID != line.SaleID || ref.SKU != line.SKU || i == 0 && (line.SaleID != r.SaleID || line.SKU != r.SKU) {
			return goods.Document{}, ErrMissing
		}
		if ref.ProductRevision != line.ProductRevision {
			return goods.Document{}, ErrConflict
		}
		if decl.SKU != line.SKU || decl.Unit != line.Unit || decl.Revision != line.ProductRevision || decl.Status != "DECLARED" ||
			decl.Issuance != "BLOCKED" || decl.Profile == nil || decl.NCMReference == nil || decl.NCMReference.Edition == "" {
			return goods.Document{}, ErrUnavailable
		}
		if !decl.NCMReference.Listed {
			return goods.Document{}, ErrInvalid
		}
		d.Items = append(d.Items, goods.Item{SKU: line.SKU, Unit: line.Unit, QuantityMilli: line.Quantity, AmountCentavos: line.Amount, Profile: *decl.Profile})
	}
	for _, pay := range stored.Payments {
		d.Payments = append(d.Payments, goods.Payment{Method: pay.Method, AmountCentavos: pay.Amount})
	}
	shares, totals, ok := d.Allocate()
	if !ok || totals.Document != stored.Total {
		return goods.Document{}, ErrUnavailable
	}
	for i, s := range shares {
		if s.Discount != stored.Items[i].Discount || s.Freight != stored.Items[i].Freight {
			return goods.Document{}, ErrUnavailable
		}
	}
	if d.ConsumerRequired() {
		return goods.Document{}, ErrConsumerRequired
	}
	if !d.Valid() {
		return goods.Document{}, ErrInvalid
	}
	return d, nil
}
