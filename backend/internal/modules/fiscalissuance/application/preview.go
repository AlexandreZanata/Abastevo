package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/jackc/pgx/v5"
)

// RTCMissing names the codes that an incomplete RTC group lacks (B-BR-FIS-104),
// never a value. It is also an ErrInvalid.
type RTCMissing struct{ Fields []string }

func (RTCMissing) Error() string { return "fiscal: incomplete RTC group" }
func (RTCMissing) Unwrap() error { return ErrInvalid }

// ProviderReader checks access to the legal profile in the same transaction
// that authorizes a company ledger read. There is no signed-client path.
type ProviderReader interface {
	FiscalProviderTx(context.Context, pgx.Tx, Principal, string) (Provider, error)
}

var ErrLegalDenied = errors.New("fiscal: legal profile unavailable")

// Do not let fmt, slog or an accidental JSON diagnostic serialize buyer
// and provider identifiers. Only the authorized response has a wire format.
type privatePreview struct{}

func (privatePreview) String() string               { return "[private DPS preview]" }
func (p privatePreview) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, p.String()) }
func (p privatePreview) LogValue() slog.Value       { return slog.StringValue(p.String()) }

type privatePreviewInput struct{ privatePreview }

func (p privatePreviewInput) LogValue() slog.Value { return p.privatePreview.LogValue() }

func (p privatePreviewInput) MarshalJSON() ([]byte, error) {
	return []byte(`"[private DPS preview]"`), nil
}

type Provider struct {
	privatePreviewInput
	EntityID, EstablishmentID, CNPJ, City, Name string
	EntityRevision, EstablishmentRevision       int64
}

// DPSPreviewInput carries transient declarations only. The provider CNPJ,
// clock and gross amount have to come from the locked source records.
type DPSPreviewInput struct {
	privatePreviewInput
	DraftReview
	SaleID                string `json:"sale_id"`
	EntityID              string `json:"legal_entity_id"`
	EntityRevision        int64  `json:"entity_revision"`
	EstablishmentID       string `json:"establishment_id"`
	EstablishmentRevision int64  `json:"establishment_revision"`
	IssueCity             string `json:"issue_city"`
	Profile               string `json:"profile"`
	IssuedAt              string `json:"issued_at"`
	Series                int    `json:"series"`
	Number                int64  `json:"number"`
	ProviderIM            string `json:"provider_im"`
	MunicipalCode         string `json:"municipal_code"`
	Description           string `json:"description"`
	SimplesBasisPoints    *int   `json:"simples_basis_points"`
	BuyerCNPJ             string `json:"buyer_cnpj"`
	BuyerName             string `json:"buyer_name"`
	BuyerCity             string `json:"buyer_city"`
	BuyerPostalCode       string `json:"buyer_postal_code"`
	BuyerStreet           string `json:"buyer_street"`
	BuyerNumber           string `json:"buyer_number"`
	BuyerDistrict         string `json:"buyer_district"`
	NBS                   string `json:"nbs"`
	Operation             string `json:"operation"`
	CST                   string `json:"cst"`
	Classification        string `json:"classification"`
}

// DPSVariant holds the facts of B-BR-FIS-264. It lives outside the input that
// the private journal seals, so a kept DPS can never be a variant.
type DPSVariant struct {
	privatePreviewInput
	BuyerCPF            string `json:"buyer_cpf"`
	WithheldBasisPoints int    `json:"iss_withheld_basis_points"`
	DiscountCentavos    int64  `json:"unconditional_discount_centavos"`
}

type DPSPreviewRequest struct {
	DPSPreviewInput
	Variant *DPSVariant `json:"variant,omitempty"`
}

func (i DPSPreviewInput) ValidReferences() bool {
	return audit.ValidID(i.DraftID) && audit.ValidID(i.SaleID) && audit.ValidID(i.EntityID) && audit.ValidID(i.EstablishmentID) &&
		i.EntityRevision > 0 && i.EstablishmentRevision > 0 && i.Facts.Valid()
}

func (i DPSPreviewInput) Snapshot(p Provider, row ServiceReview, at time.Time) (dps.Snapshot, error) {
	s, err := i.bind(p, row, at)
	if err != nil {
		return dps.Snapshot{}, err
	}
	if !s.Valid() {
		return dps.Snapshot{}, ErrInvalid
	}
	return s, nil
}

// Rehearse binds a variant to the same records as an ordinary preview.
func (r DPSPreviewRequest) Rehearse(p Provider, row ServiceReview, at time.Time) (dps.Variant, error) {
	if r.Variant == nil {
		return dps.Variant{}, ErrInvalid
	}
	s, err := r.bind(p, row, at)
	if err != nil {
		return dps.Variant{}, err
	}
	v := dps.Variant{Service: s, BuyerCPF: r.Variant.BuyerCPF,
		WithheldBasisPoints: r.Variant.WithheldBasisPoints, DiscountCentavos: r.Variant.DiscountCentavos}
	if !v.Valid() {
		return dps.Variant{}, ErrInvalid
	}
	return v, nil
}

func (i DPSPreviewInput) bind(p Provider, row ServiceReview, at time.Time) (dps.Snapshot, error) {
	if !i.ValidReferences() {
		return dps.Snapshot{}, ErrInvalid
	}
	if i.EntityID != p.EntityID || i.EstablishmentID != p.EstablishmentID || i.SaleID != row.SaleID || i.DraftID != row.DraftID {
		return dps.Snapshot{}, ErrMissing
	}
	if i.EntityRevision != p.EntityRevision || i.EstablishmentRevision != p.EstablishmentRevision {
		return dps.Snapshot{}, ErrConflict
	}
	findings, err := i.Facts.Findings(row.Day)
	if err != nil || row.Issuance != "BLOCKED" || at.IsZero() {
		return dps.Snapshot{}, ErrUnavailable
	}
	if findings[0] != "NATIONAL_REVIEW" || p.City != i.ProviderCity {
		return dps.Snapshot{}, ErrInvalid
	}
	issued, err := time.Parse(time.RFC3339, i.IssuedAt)
	if err != nil || issued.Format(time.RFC3339) != i.IssuedAt || issued.After(at) {
		return dps.Snapshot{}, ErrInvalid
	}
	if missing := dps.MissingRTC(i.Facts.Competence, i.NBS, i.Operation, i.CST, i.Classification); missing != nil {
		return dps.Snapshot{}, RTCMissing{missing}
	}
	s := dps.Snapshot{Facts: i.Facts, IssuedAt: issued, Series: i.Series, Number: i.Number, GrossCentavos: row.Amount,
		ProviderCNPJ: p.CNPJ, ProviderIM: i.ProviderIM, IssueCity: i.IssueCity, Description: i.Description, MunicipalCode: i.MunicipalCode,
		NBS: i.NBS, Profile: i.Profile, SimplesBasisPoints: i.SimplesBasisPoints,
		Buyer: dps.Buyer{CNPJ: i.BuyerCNPJ, Name: i.BuyerName, City: i.BuyerCity, PostalCode: i.BuyerPostalCode, Street: i.BuyerStreet, Number: i.BuyerNumber, District: i.BuyerDistrict}}
	if i.Operation != "" {
		s.RTC = &dps.RTC{Operation: i.Operation, CST: i.CST, Classification: i.Classification}
	}
	return s, nil
}

type DPSPreview struct {
	privatePreview
	DraftID               string `json:"draft_id"`
	SaleID                string `json:"sale_id"`
	EntityID              string `json:"legal_entity_id"`
	EntityRevision        int64  `json:"entity_revision"`
	EstablishmentID       string `json:"establishment_id"`
	EstablishmentRevision int64  `json:"establishment_revision"`
	Amount                int64  `json:"amount_centavos"`
	Day                   string `json:"review_day"`
	Issuance              string `json:"issuance"`
	Signed                bool   `json:"signed"`
	Reserved              bool   `json:"reserved"`
	Layout                string `json:"layout"`
	Environment           int    `json:"environment"`
	XML                   string `json:"xml"`
	SHA256                string `json:"sha256"`
}
