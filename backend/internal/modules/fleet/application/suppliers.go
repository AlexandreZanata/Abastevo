package application

import (
	"context"
	"errors"
	"slices"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

var ErrDocumentTaken = errors.New("fleet: supplier document already used")

// SupplierPolicy gates the registry with its document and contact.
func SupplierPolicy(write bool) access.Policy {
	p := access.Policy{Permission: "fleet.supplier.manage", Capability: "organizations", Effect: access.Read}
	if write {
		p.Effect, p.Fresh = access.ConfigurationWrite, true
	}
	return p
}

// SupplierSave creates a supplier (SupplierID empty) or replaces the content
// of one the person read at Expected.
type SupplierSave struct {
	private
	operation, supplier string
	expected            int64
	content             fleet.Supplier
	keepDocument        bool
}

// NewSupplierSave replaces the whole content. The list masks a CPF, so an edit
// that does not send the document keeps the stored one.
func NewSupplierSave(operation, supplier string, expected int64, content fleet.Supplier, keepDocument bool) (SupplierSave, error) {
	normalized, err := fleet.NewSupplier(content)
	if err != nil || !canonicalID(operation) || !optionalID(supplier) || supplier == operation || (supplier == "") != (expected == 0) || expected < 0 || !optionalID(normalized.StationID) || keepDocument && (supplier == "" || normalized.Document != "") {
		return SupplierSave{}, fleet.ErrInvalid
	}
	return SupplierSave{operation: operation, supplier: supplier, expected: expected, content: normalized, keepDocument: keepDocument}, nil
}

func (c SupplierSave) KeepDocument() bool  { return c.keepDocument }
func (c SupplierSave) Create() bool        { return c.supplier == "" }
func (c SupplierSave) OperationID() string { return c.operation }
func (c SupplierSave) Expected() int64     { return c.expected }
func (c SupplierSave) Content() fleet.Supplier {
	v := c.content
	v.Kinds = slices.Clone(v.Kinds)
	return v
}
func (c SupplierSave) SupplierID() string {
	if c.Create() {
		return c.operation
	}
	return c.supplier
}
func (c SupplierSave) Digest(scope kernel.OrgScope) string {
	if scope.Validate() != nil || !canonicalID(c.operation) {
		return ""
	}
	v := c.content
	return digest(1, "fleet.supplier.save", scope.OrgID().String(), c.operation, c.supplier, c.expected, v.Kinds, v.Name, v.LegalName, v.DocumentKind, v.Document, v.Municipality, v.State, v.Contact, v.StationID, c.keepDocument)
}

type SupplierArchive struct {
	private
	operation, supplier string
	expected            int64
}

func NewSupplierArchive(operation, supplier string, expected int64) (SupplierArchive, error) {
	if !canonicalID(operation) || !canonicalID(supplier) || operation == supplier || expected < 1 {
		return SupplierArchive{}, fleet.ErrInvalid
	}
	return SupplierArchive{operation: operation, supplier: supplier, expected: expected}, nil
}
func (c SupplierArchive) OperationID() string { return c.operation }
func (c SupplierArchive) SupplierID() string  { return c.supplier }
func (c SupplierArchive) Expected() int64     { return c.expected }
func (c SupplierArchive) Digest(scope kernel.OrgScope) string {
	if scope.Validate() != nil || !canonicalID(c.operation) {
		return ""
	}
	return digest(1, "fleet.supplier.archive", scope.OrgID().String(), c.operation, c.supplier, c.expected)
}

// SupplierFilter selects one page in name order. Text matches a part of a
// name, or a whole document.
type SupplierFilter struct {
	private
	Archived    bool
	Kind        fleet.SupplierKind
	Text, After string
	Limit       int
}

func (f SupplierFilter) Validate() error {
	if f.Limit < 1 || f.Limit > 100 || !optionalID(f.After) || f.Text != "" && !fleet.ValidReason(f.Text) {
		return fleet.ErrInvalid
	}
	if f.Kind != "" {
		if _, err := fleet.ParseSupplierKind(string(f.Kind)); err != nil {
			return err
		}
	}
	return nil
}

type SupplierView struct {
	private
	fleet.Supplier
	ID, StationName string
	Revision        int64
	UpdatedAt       time.Time
	ArchivedAt      *time.Time
}

// SupplierName is what a member who records against a supplier may see.
type SupplierName struct {
	private
	ID, Name string
	Kinds    []fleet.SupplierKind
	Archived bool
}

type SupplierService interface {
	Save(context.Context, kernel.OrgScope, FleetActor, string, SupplierSave) (bool, error)
	Archive(context.Context, kernel.OrgScope, FleetActor, string, SupplierArchive) (bool, error)
	List(context.Context, kernel.OrgScope, FleetActor, string, SupplierFilter) ([]SupplierView, string, error)
	Names(context.Context, kernel.OrgScope, FleetActor, string, string, int) ([]SupplierName, string, error)
}
