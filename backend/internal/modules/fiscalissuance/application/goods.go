package application

import (
	"cmp"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// The input carries transient declarations. Never reflect them into a
// diagnostic, audit payload or request replay store.
type privateGoods struct{}

func (privateGoods) String() string               { return "[private goods preview]" }
func (p privateGoods) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, p.String()) }
func (p privateGoods) LogValue() slog.Value       { return slog.StringValue(p.String()) }

type privateGoodsInput struct{ privateGoods }

func (privateGoodsInput) MarshalJSON() ([]byte, error) {
	return []byte(`"[private goods preview]"`), nil
}

// GoodsPreviewInput holds the declarations of one sale. The model 55 journal
// seals these exact fields as its v1 record, so a presentation option never
// belongs here. See GoodsPreviewRequest.
type GoodsPreviewInput struct {
	privateGoodsInput
	DraftID               string `json:"draft_id"`
	SaleID                string `json:"sale_id"`
	EntityID              string `json:"legal_entity_id"`
	EntityRevision        int64  `json:"entity_revision"`
	EstablishmentID       string `json:"establishment_id"`
	EstablishmentRevision int64  `json:"establishment_revision"`
	ProductRevision       int64  `json:"product_revision"`
	SKU                   string `json:"sku"`
	Model                 string `json:"model"`
	Scenario              string `json:"scenario"`
	IssuedAt              string `json:"issued_at"`
	Series                int    `json:"series"`
	Number                int    `json:"number"`
	NumericCode           string `json:"numeric_code"`
	IssuerIE              string `json:"issuer_ie"`
	IssuerPostalCode      string `json:"issuer_postal_code"`
	IssuerStreet          string `json:"issuer_street"`
	IssuerNumber          string `json:"issuer_number"`
	IssuerDistrict        string `json:"issuer_district"`
	BuyerCNPJ             string `json:"buyer_cnpj"`
	BuyerPostalCode       string `json:"buyer_postal_code"`
	BuyerStreet           string `json:"buyer_street"`
	BuyerNumber           string `json:"buyer_number"`
	BuyerDistrict         string `json:"buyer_district"`
}

// GoodsPreviewRequest is the private HTTP rehearsal of those declarations.
// The QR option (B-BR-FIS-048) and the consumer CPF or CNPJ (B-BR-FIS-101)
// belong to model 65 only. The private numbering worker receives them through
// ReserveConsumer and seals them in its version 2 record (B-BR-FIS-211).
type GoodsPreviewRequest struct {
	GoodsPreviewInput
	DocumentItems    []GoodsDocumentReference `json:"document_items,omitempty"`
	IncludeQRPreview bool                     `json:"include_qr_preview"`
	ConsumerDocument string                   `json:"consumer_document"`
}

// Specific refusals of the rehearsal. Each one is also an ErrInvalid.
var (
	ErrScenarioPeriod   = fmt.Errorf("%w: no reviewed scenario on this date", ErrInvalid)
	ErrConsumerRequired = fmt.Errorf("%w: consumer identification required", ErrInvalid)
	ErrConsumerDocument = fmt.Errorf("%w: consumer document", ErrInvalid)
)

type GoodsPreview struct {
	privateGoods
	Document              *GoodsDocument `json:"document,omitempty"`
	DraftID               string         `json:"draft_id"`
	SaleID                string         `json:"sale_id"`
	EntityID              string         `json:"legal_entity_id"`
	EntityRevision        int64          `json:"entity_revision"`
	EstablishmentID       string         `json:"establishment_id"`
	EstablishmentRevision int64          `json:"establishment_revision"`
	ProductRevision       int64          `json:"product_revision"`
	SKU                   string         `json:"sku"`
	Model                 string         `json:"model"`
	Quantity              int64          `json:"quantity_milli"`
	Amount                int64          `json:"amount_centavos"`
	Unit                  string         `json:"unit"`
	Layout                string         `json:"layout"`
	Environment           int            `json:"environment"`
	Issuance              string         `json:"issuance"`
	Signed                bool           `json:"signed"`
	Reserved              bool           `json:"reserved"`
	XML                   string         `json:"xml"`
	SHA256                string         `json:"sha256"`
}

func (i GoodsPreviewInput) ValidReferences() bool {
	return audit.ValidID(i.DraftID) && audit.ValidID(i.SaleID) && audit.ValidID(i.EntityID) && audit.ValidID(i.EstablishmentID) &&
		i.EntityRevision >= 1 && i.EntityRevision <= product.MaxRevision && i.EstablishmentRevision >= 1 && i.EstablishmentRevision <= product.MaxRevision &&
		i.ProductRevision >= 1 && i.ProductRevision <= product.MaxRevision && code.MatchString(i.SKU) && (i.Model == "55" || i.Model == "65")
}

func (r GoodsPreviewRequest) ValidReferences() bool {
	return r.GoodsPreviewInput.ValidReferences() && r.validItemReferences() && (r.Model == "65" || !r.IncludeQRPreview && r.ConsumerDocument == "")
}

// Snapshot joins the authoritative stock, sale and establishment to
// explicitly confirmed rehearsal inputs. It never observes the cash balance.
func (i GoodsPreviewInput) Snapshot(p Provider, v Product, at time.Time) (goods.Snapshot, error) {
	if v.Draft != nil && v.Draft.Document != nil {
		return goods.Snapshot{}, ErrMissing
	}
	s, err := i.join(p, v, at)
	if err != nil || !s.Valid() {
		return goods.Snapshot{}, cmp.Or(err, ErrInvalid)
	}
	return s, nil
}

// Snapshot adds the optional consumer to the same join. It names the refusal
// that the operator can correct.
func (r GoodsPreviewRequest) Snapshot(p Provider, v Product, at time.Time) (goods.Snapshot, error) {
	if r.DocumentItems != nil || v.Draft != nil && v.Draft.Document != nil {
		return goods.Snapshot{}, ErrMissing
	}
	s, err := r.previewHeader(p, v, at)
	if err != nil {
		return goods.Snapshot{}, err
	}
	if s.ConsumerRequired() {
		return goods.Snapshot{}, ErrConsumerRequired
	}
	if !s.Valid() {
		return goods.Snapshot{}, ErrInvalid
	}
	return s, nil
}

func (r GoodsPreviewRequest) previewHeader(p Provider, v Product, at time.Time) (goods.Snapshot, error) {
	if !r.ValidReferences() {
		return goods.Snapshot{}, ErrInvalid
	}
	s, err := r.GoodsPreviewInput.join(p, v, at)
	if err != nil {
		return goods.Snapshot{}, err
	}
	if r.ConsumerDocument != "" {
		// The five buyer fields belong to model 55. Never merge two sources.
		if s.BuyerCNPJ != "" {
			return goods.Snapshot{}, ErrInvalid
		}
		if !goods.ConsumerDocument(r.ConsumerDocument, s.IssuerCNPJ) {
			return goods.Snapshot{}, ErrConsumerDocument
		}
		if len(r.ConsumerDocument) == 11 {
			s.BuyerCPF = r.ConsumerDocument
		} else {
			s.BuyerCNPJ = r.ConsumerDocument
		}
	} else if s.BuyerCNPJ != "" && s.Model == "65" {
		return goods.Snapshot{}, ErrInvalid
	}
	return s, nil
}

func (i GoodsPreviewInput) join(p Provider, v Product, at time.Time) (goods.Snapshot, error) {
	if !i.ValidReferences() {
		return goods.Snapshot{}, ErrInvalid
	}
	d := v.Draft
	if d == nil || i.EntityID != p.EntityID || i.EstablishmentID != p.EstablishmentID || i.SKU != v.SKU ||
		i.DraftID != d.DraftID || i.SaleID != d.SaleID || i.Model != d.Model {
		return goods.Snapshot{}, ErrMissing
	}
	if i.ProductRevision != v.Revision || i.EntityRevision != p.EntityRevision || i.EstablishmentRevision != p.EstablishmentRevision {
		return goods.Snapshot{}, ErrConflict
	}
	if at.IsZero() || v.Issuance != "BLOCKED" || v.Status != "DECLARED" || v.Profile == nil || v.NCMReference == nil || v.NCMReference.Edition == "" {
		return goods.Snapshot{}, ErrUnavailable
	}
	issued, err := time.Parse(time.RFC3339, i.IssuedAt)
	_, offset := issued.Zone()
	if err != nil || issued.Format(time.RFC3339) != i.IssuedAt || offset != -4*3600 {
		return goods.Snapshot{}, ErrInvalid
	}
	if goods.ScenarioAt(issued) == "" {
		return goods.Snapshot{}, ErrScenarioPeriod
	}
	if issued.After(at) || p.City != "5107925" || !v.NCMReference.Listed {
		return goods.Snapshot{}, ErrInvalid
	}
	return goods.Snapshot{Scenario: i.Scenario, Model: d.Model, Series: i.Series, Number: i.Number, NumericCode: i.NumericCode, IssuedAt: issued,
		IssuerName: p.Name, IssuerCNPJ: p.CNPJ, IssuerIE: i.IssuerIE, BuyerCNPJ: i.BuyerCNPJ,
		IssuerAddress: goods.Address{PostalCode: i.IssuerPostalCode, Street: i.IssuerStreet, Number: i.IssuerNumber, District: i.IssuerDistrict},
		BuyerAddress:  goods.Address{PostalCode: i.BuyerPostalCode, Street: i.BuyerStreet, Number: i.BuyerNumber, District: i.BuyerDistrict},
		SKU:           v.SKU, Unit: v.Unit, Profile: *v.Profile, AmountCentavos: d.Amount, QuantityMilli: d.Quantity}, nil
}
