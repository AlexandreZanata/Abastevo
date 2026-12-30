package application

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/party"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// PartyPage is the most parties that one list answer holds.
const PartyPage = 50

var (
	// ErrPartyDocument is a conflict: another active party has the document.
	ErrPartyDocument = fmt.Errorf("fiscal: party document in use: %w", ErrConflict)
	// ErrPartySupplier refuses a supplier that is archived or another company.
	ErrPartySupplier = fmt.Errorf("%w: supplier link", ErrInvalid)
	// ErrPartyDiffers and ErrPartyErased refuse a preview (B-BR-FIS-234).
	ErrPartyDiffers = fmt.Errorf("%w: buyer differs from the chosen party", ErrInvalid)
	ErrPartyErased  = fmt.Errorf("%w: chosen party was erased", ErrInvalid)
)

// PartyWorkspace serves a company session only (B-BR-FIS-232). It is not part
// of Operations, the port of the signed clients.
type PartyWorkspace interface {
	Parties(context.Context, Principal, PartyQuery) (PartyList, error)
	ReadParty(context.Context, Principal, string) (PartyView, error)
	SaveParty(context.Context, Principal, string, PartyInput) (bool, error)
	EraseParty(context.Context, Principal, string, PartyErasure) (bool, error)
	DraftParty(context.Context, Principal, string) (DraftParty, error)
	ChooseParty(context.Context, Principal, string, PartyChoice) (bool, error)
}

type partyPrivate struct{}

func (partyPrivate) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[private fiscal party]") }
func (partyPrivate) LogValue() slog.Value       { return slog.StringValue("[private fiscal party]") }

// PartyPosition continues a list after one revision, without its name.
type PartyPosition struct {
	PartyID  string `json:"p"`
	Revision int64  `json:"r"`
}

type PartyQuery struct {
	partyPrivate
	Role, Search string
	After        PartyPosition
}

func (q PartyQuery) Valid() bool {
	return (q.Role == "" || q.Role == party.Customer || q.Role == party.Supplier) && (q.Search == "" || party.SearchText(q.Search)) &&
		(q.After == PartyPosition{} || audit.ValidID(q.After.PartyID) && q.After.Revision > 0)
}

type PartyRow struct {
	partyPrivate
	ID       string `json:"party_id"`
	Revision int64  `json:"revision"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Kind     string `json:"document_kind"`
	Document string `json:"document_masked"`
	City     string `json:"municipality_code"`
}

type PartyList struct {
	Items  []PartyRow    `json:"items"`
	More   bool          `json:"more"`
	Cursor string        `json:"next_cursor"`
	Next   PartyPosition `json:"-"`
}

const (
	PartyActive = "ACTIVE"
	PartyErased = "ERASED"
)

// PartyView is one revision. An erased party keeps only its identity. The
// choice of a draft has no recorded_at, because it freezes values and not time.
type PartyView struct {
	partyPrivate
	ID       string       `json:"party_id"`
	Revision int64        `json:"revision"`
	State    string       `json:"state"`
	At       time.Time    `json:"recorded_at,omitzero"`
	Kind     string       `json:"document_kind"`
	Party    *party.Party `json:"party,omitempty"`
}

type PartyInput struct {
	partyPrivate
	ID       string `json:"party_id"`
	Expected int64  `json:"expected_revision"`
	// Nonce enters the digest of the command and is never stored, so that the
	// audit cannot confirm a guessed document (B-BR-FIS-235).
	Nonce string      `json:"privacy_nonce"`
	Party party.Party `json:"party"`
}

func (i PartyInput) Valid() bool {
	return audit.ValidID(i.ID) && audit.ValidID(i.Nonce) && i.Nonce != i.ID && i.Expected >= 0 && i.Expected < party.MaxRevision &&
		i.Party.Valid() && (i.Party.SupplierID == "" || audit.ValidID(i.Party.SupplierID))
}

type PartyErasure struct {
	ID       string `json:"party_id"`
	Expected int64  `json:"expected_revision"`
}

func (i PartyErasure) Valid() bool {
	return audit.ValidID(i.ID) && i.Expected > 0 && i.Expected < party.MaxRevision
}

type PartyChoice struct {
	DraftID  string `json:"draft_id"`
	Expected int64  `json:"expected_choice"`
	// Both name the revision to freeze, or both are absent to remove it.
	PartyID  string `json:"party_id,omitempty"`
	Revision int64  `json:"party_revision,omitempty"`
}

func (i PartyChoice) Valid() bool {
	return audit.ValidID(i.DraftID) && i.Expected >= 0 && i.Expected < party.MaxRevision &&
		(i.PartyID == "" && i.Revision == 0 || audit.ValidID(i.PartyID) && i.Revision > 0 && i.Revision <= party.MaxRevision)
}

// DraftParty is the choice of an open draft. Frozen is absent without one.
type DraftParty struct {
	partyPrivate
	DraftID  string     `json:"draft_id"`
	Model    string     `json:"model"`
	Choice   int64      `json:"choice"`
	Reserved bool       `json:"reserved"`
	Frozen   *PartyView `json:"frozen,omitempty"`
}

const sorriso = "5107925"

// agrees compares the buyer that a rehearsal is about to write with the frozen
// revision (B-BR-FIS-234). A draft without a choice has nothing to compare.
func (d DraftParty) agrees(same func(party.Party) bool) error {
	if d.Frozen == nil {
		return nil
	}
	if d.Frozen.Party == nil {
		return ErrPartyErased
	}
	if !same(*d.Frozen.Party) {
		return ErrPartyDiffers
	}
	return nil
}

func (d DraftParty) AgreesGoods(in GoodsPreviewRequest) error {
	return d.agrees(func(p party.Party) bool {
		if in.Model == "65" {
			return in.ConsumerDocument == p.Document
		}
		// The rehearsal always writes a buyer in Sorriso who is not a
		// contributor, and has no field for a complement.
		return in.BuyerCNPJ == p.Document && in.BuyerPostalCode == p.PostalCode && in.BuyerStreet == p.Street &&
			in.BuyerNumber == p.StreetNumber && in.BuyerDistrict == p.District && p.Complement == "" &&
			p.City == sorriso && p.Indicator == party.NotContributor
	})
}

func (d DraftParty) AgreesService(in DPSPreviewRequest) error {
	return d.agrees(func(p party.Party) bool {
		document := in.BuyerCNPJ
		if in.Variant != nil && in.Variant.BuyerCPF != "" {
			if document != "" {
				return false
			}
			document = in.Variant.BuyerCPF
		}
		return document == p.Document && in.BuyerName == p.Name && in.BuyerCity == p.City && in.BuyerPostalCode == p.PostalCode &&
			in.BuyerStreet == p.Street && in.BuyerNumber == p.StreetNumber && in.BuyerDistrict == p.District && p.Complement == ""
	})
}
