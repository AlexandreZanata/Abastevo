package application

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

type ProductWorkspace interface {
	ReadProduct(context.Context, Principal, ProductLookup) (Product, error)
	SaveProduct(context.Context, Principal, string, ProductInput) (bool, error)
}

type productPrivate struct{}

func (productPrivate) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "[private fiscal product]")
}
func (productPrivate) LogValue() slog.Value { return slog.StringValue("[private fiscal product]") }

type ProductLookup struct {
	productPrivate
	SKU     string `json:"sku,omitempty"`
	DraftID string `json:"draft_id,omitempty"`
}

func (i ProductLookup) Valid() bool {
	return (i.DraftID == "" && code.MatchString(i.SKU)) || (i.SKU == "" && audit.ValidID(i.DraftID))
}

type ProductInput struct {
	productPrivate
	SKU              string          `json:"sku"`
	ExpectedRevision int64           `json:"expected_revision"`
	Profile          product.Profile `json:"profile"`
}

func (i ProductInput) Valid() bool {
	return code.MatchString(i.SKU) && i.ExpectedRevision >= 0 && i.ExpectedRevision <= product.MaxRevision && i.Profile.Valid()
}

type GoodsDraft struct {
	productPrivate
	Document *GoodsDocument `json:"document,omitempty"`
	DraftID  string         `json:"draft_id"`
	SaleID   string         `json:"sale_id"`
	Model    string         `json:"model"`
	Quantity int64          `json:"quantity_milli"`
	Amount   int64          `json:"amount_centavos"`
}

type Product struct {
	productPrivate
	SKU          string                `json:"sku"`
	Unit         string                `json:"unit"`
	Revision     int64                 `json:"revision"`
	Status       string                `json:"status"`
	Issuance     string                `json:"issuance"`
	Profile      *product.Profile      `json:"profile,omitempty"`
	NCMReference *product.NCMReference `json:"ncm_reference,omitempty"`
	Draft        *GoodsDraft           `json:"draft,omitempty"`
}
