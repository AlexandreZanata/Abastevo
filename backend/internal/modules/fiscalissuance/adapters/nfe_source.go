package adapters

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

type privateNFe struct{}

func (privateNFe) String() string                 { return "[private NF-e record]" }
func (v privateNFe) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, v.String()) }
func (v privateNFe) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }
func (v privateNFe) LogValue() slog.Value         { return slog.StringValue(v.String()) }

// NFeApproval must be checked against an independent, scoped mandate. A
// caller-provided approval by itself grants no access to a sequence.
type NFeApproval struct {
	OperationID, ReviewerID, PreviewHash, LeafHash string
	FirstNumber, FirstLot, Lot, Expires            int64
	// Supersedes names the rejected attempt that this one corrects. Omit it
	// when empty: sealed version 1 sources must keep their exact bytes.
	Supersedes string `json:",omitempty"`
}

func (NFeApproval) String() string                 { return "[private NF-e approval]" }
func (v NFeApproval) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, v.String()) }
func (v NFeApproval) MarshalJSON() ([]byte, error) { return json.Marshal(v.String()) }
func (v NFeApproval) LogValue() slog.Value         { return slog.StringValue(v.String()) }

func (a NFeApproval) numbering(number int) goods.Numbering {
	return goods.Numbering{FirstNumber: a.FirstNumber, Number: int64(number), FirstLot: a.FirstLot, Lot: a.Lot}
}

func (a NFeApproval) valid(actor string, number int, now time.Time) bool {
	validHash := func(h string) bool {
		if len(h) != 2*sha256.Size {
			return false
		}
		raw, err := hex.DecodeString(h)
		return err == nil && hex.EncodeToString(raw) == h
	}
	return audit.ValidID(a.OperationID) && audit.ValidID(a.ReviewerID) && a.ReviewerID != actor &&
		(a.Supersedes == "" || audit.ValidID(a.Supersedes) && a.Supersedes != a.OperationID) &&
		a.numbering(number).Valid() && validHash(a.PreviewHash) && validHash(a.LeafHash) &&
		!now.IsZero() && a.Expires > now.Unix()
}

type nfeSource struct {
	privateNFe
	Approval   NFeApproval
	Input      app.GoodsPreviewInput
	Product    app.Product
	CNPJ, Name string
	XML        []byte
}

// Explicit v1 projection. The ordinary JSON encoders intentionally redact
// both the approval and the entire preview input. Use only before encryption
// or to reproduce the audit hash, never as a public response.
func (s nfeSource) privateBytes() ([]byte, error) {
	type approvalValue NFeApproval
	type storedInput struct {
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
	i := s.Input
	return json.Marshal(struct {
		Approval   approvalValue
		Input      storedInput
		Product    app.Product
		CNPJ, Name string
		XML        []byte
	}{approvalValue(s.Approval), storedInput{
		DraftID: i.DraftID, SaleID: i.SaleID, EntityID: i.EntityID, EntityRevision: i.EntityRevision,
		EstablishmentID: i.EstablishmentID, EstablishmentRevision: i.EstablishmentRevision, ProductRevision: i.ProductRevision,
		SKU: i.SKU, Model: i.Model, Scenario: i.Scenario, IssuedAt: i.IssuedAt, Series: i.Series, Number: i.Number, NumericCode: i.NumericCode,
		IssuerIE: i.IssuerIE, IssuerPostalCode: i.IssuerPostalCode, IssuerStreet: i.IssuerStreet, IssuerNumber: i.IssuerNumber, IssuerDistrict: i.IssuerDistrict,
		BuyerCNPJ: i.BuyerCNPJ, BuyerPostalCode: i.BuyerPostalCode, BuyerStreet: i.BuyerStreet, BuyerNumber: i.BuyerNumber, BuyerDistrict: i.BuyerDistrict,
	}, s.Product, s.CNPJ, s.Name, s.XML})
}

func nfeHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s nfeSource) binding(org, member, actor string) string {
	raw, err := s.privateBytes()
	if err != nil {
		return ""
	}
	return nfeHash([]byte("nfe55.v1:" + org + ":" + member + ":" + actor + ":" + nfeHash(raw)))
}

// The full issuer owns the lot sequence across series and organizations.
// The database pairs this key with series and nNF for invoice uniqueness.
func (s nfeSource) issuer() string {
	return nfeHash([]byte("NFE:2:51:55:" + s.CNPJ))
}

func (s nfeSource) snapshot(at time.Time) (goods.Snapshot, error) {
	i := s.Input
	p := app.Provider{EntityID: i.EntityID, EntityRevision: i.EntityRevision, EstablishmentID: i.EstablishmentID, EstablishmentRevision: i.EstablishmentRevision,
		CNPJ: s.CNPJ, Name: s.Name, City: "5107925"}
	snap, err := i.Snapshot(p, s.Product, at)
	if err != nil || snap.Model != "55" {
		return goods.Snapshot{}, app.ErrUnavailable
	}
	raw, err := nfe.PrepareGoods(snap)
	if err != nil || !bytes.Equal(raw, s.XML) || nfeHash(raw) != s.Approval.PreviewHash {
		return goods.Snapshot{}, app.ErrUnavailable
	}
	return snap, nil
}
