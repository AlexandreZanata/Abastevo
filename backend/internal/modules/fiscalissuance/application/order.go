package application

import (
	"regexp"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
)

const Commercial ledger.Kind = "COMMERCIAL"

var commercialNumber = regexp.MustCompile("^[1-9][0-9]{0,8}$")

type Order struct {
	Model          string         `json:"model"`
	ExternalNumber string         `json:"external_number"`
	Discount       int64          `json:"discount_centavos"`
	Freight        int64          `json:"freight_centavos"`
	Items          []OrderItem    `json:"items"`
	Payments       []OrderPayment `json:"payments"`
}
type OrderItem struct {
	SKU      string `json:"sku"`
	Unit     string `json:"unit"`
	Quantity int64  `json:"quantity_milli"`
	Amount   int64  `json:"amount_centavos"`
}
type OrderPayment struct {
	Method string `json:"method"`
	Amount int64  `json:"amount_centavos"`
}

// Allocate derives net sales from the same ordered gross items as the
// rehearsal. No independently supplied tax, payment total or bank data.
func (o Order) Allocate() ([]goods.Shares, int64, error) {
	if !commercialNumber.MatchString(o.ExternalNumber) || o.Model != "55" && o.Model != "65" ||
		o.Model == "65" && o.Freight != 0 || len(o.Items) < 1 || len(o.Items) > goods.MaxItems ||
		len(o.Payments) < 1 || len(o.Payments) > goods.MaxPayments {
		return nil, 0, ErrInvalid
	}
	d := goods.Document{DiscountCentavos: o.Discount, FreightCentavos: o.Freight}
	for _, item := range o.Items {
		if !code.MatchString(item.SKU) || item.Quantity < 1 || item.Quantity > ledger.MaxQuantityMilli ||
			(item.Unit != "UN" && item.Unit != "L" && item.Unit != "KG" && item.Unit != "M") {
			return nil, 0, ErrInvalid
		}
		d.Items = append(d.Items, goods.Item{AmountCentavos: item.Amount})
	}
	shares, total, ok := d.Allocate()
	if !ok || o.Discount > ledger.MaxValueCentavos || o.Freight > ledger.MaxValueCentavos || o.Model == "65" && total.Document >= 1_000_000 {
		return nil, 0, ErrInvalid
	}
	for i, s := range shares {
		if o.Items[i].Amount-s.Discount+s.Freight < 1 {
			return nil, 0, ErrInvalid
		}
	}
	left := total.Document
	for _, p := range o.Payments {
		if !goods.Method(p.Method).Valid() || p.Amount < 1 || p.Amount > left {
			return nil, 0, ErrInvalid
		}
		left -= p.Amount
	}
	if left != 0 {
		return nil, 0, ErrInvalid
	}
	return shares, total.Document, nil
}
