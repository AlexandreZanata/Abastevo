package http

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const (
	supplierPrefix      = "/v1/orgs/{org_id}/fleet/suppliers"
	SupplierCreatePath  = supplierPrefix + "/create"
	SupplierUpdatePath  = supplierPrefix + "/{supplier_id}/update"
	SupplierArchivePath = supplierPrefix + "/{supplier_id}/archive"
	SupplierListPath    = supplierPrefix + "/list"
	SupplierNamesPath   = supplierPrefix + "/names/list"
)

// supplierRecords covers the whole registry: the organization is the target.
type supplierRecords struct{}

func (supplierRecords) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String()}, nil
}
func (supplierRecords) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || subject.Scope() != scope || facts.Validate(scope) != nil || facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || len(rules) == 0 ||
		policy != app.SupplierPolicy(false) && policy != app.SupplierPolicy(true) && policy != app.Policy(false) {
		return access.ErrUnavailable
	}
	return nil
}

// supplierContent is replaced as a whole: a field left out is a field
// emptied, except the document, which the list does not return in full.
type supplierContent struct {
	Kinds        []d.SupplierKind `json:"kinds"`
	Name         string           `json:"name"`
	LegalName    string           `json:"legal_name"`
	Document     *string          `json:"document"`
	Municipality string           `json:"municipality"`
	State        string           `json:"state"`
	Contact      string           `json:"contact"`
	StationID    string           `json:"station_id"`
}

func (v supplierContent) supplier() d.Supplier {
	document := ""
	if v.Document != nil {
		document = *v.Document
	}
	return d.Supplier{Kinds: v.Kinds, Name: v.Name, LegalName: v.LegalName, Document: document, Municipality: v.Municipality, State: v.State, Contact: v.Contact, StationID: v.StationID}
}

type supplierSaveRequest struct {
	companyRequest
	SchemaVersion int    `json:"schema_version"`
	OperationID   string `json:"operation_id"`
	Revision      *int64 `json:"revision"`
	supplierContent
}

func (v supplierSaveRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID, Revision: v.Revision}
}
func (v *supplierSaveRequest) UnmarshalJSON(raw []byte) error {
	type plain supplierSaveRequest
	var input plain
	if err := decodeAsset(raw, &input); err != nil {
		return err
	}
	*v = supplierSaveRequest(input)
	return nil
}

type supplierArchiveRequest struct {
	companyRequest
	SchemaVersion int    `json:"schema_version"`
	OperationID   string `json:"operation_id"`
	Revision      *int64 `json:"revision"`
}

func (v supplierArchiveRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID, Revision: v.Revision}
}
func (v *supplierArchiveRequest) UnmarshalJSON(raw []byte) error {
	type plain supplierArchiveRequest
	var input plain
	if err := decodeAsset(raw, &input); err != nil {
		return err
	}
	*v = supplierArchiveRequest(input)
	return nil
}

type supplierListRequest struct {
	companyRequest
	orgapi.Page
	Archived bool           `json:"archived,omitempty"`
	Kind     d.SupplierKind `json:"kind,omitempty"`
	Text     string         `json:"text,omitempty"`
}

func (v *supplierListRequest) UnmarshalJSON(raw []byte) error {
	type plain supplierListRequest
	var input plain
	if err := decodeAsset(raw, &input); err != nil {
		return err
	}
	*v = supplierListRequest(input)
	return nil
}

func supplierMapped(err error) error {
	if errors.Is(err, app.ErrDocumentTaken) {
		return orgapi.SupplierDocumentTaken
	}
	return assetMapped(err)
}

func supplierItem(v app.SupplierView) map[string]any {
	document := v.Document
	if v.DocumentKind == d.CPFDocument && len(document) == 11 {
		document = "***.***.***-" + document[9:]
	}
	item := map[string]any{"supplier_id": v.ID, "revision": v.Revision, "kinds": v.Kinds, "name": v.Name, "updated_at": orgtime.FormatInstant(v.UpdatedAt)}
	for key, value := range map[string]string{"legal_name": v.LegalName, "document_kind": v.DocumentKind, "document": document, "municipality": v.Municipality, "state": v.State, "contact": v.Contact, "station_id": v.StationID, "station_name": v.StationName} {
		if value != "" {
			item[key] = value
		}
	}
	optionalInstant(item, "archived_at", v.ArchivedAt)
	return item
}

func supplierRule(policy access.Policy, revision bool, status int) orgapi.Rule {
	return orgapi.Rule{Permission: string(policy.Permission), Write: policy.Fresh, Fresh: policy.Fresh, RequireRevision: revision, CompanyOnly: true, Success: status}
}

// RegisterSuppliers exposes the registry (fleet.supplier.manage, fresh to
// write) and the names that members who record against a supplier need
// (organization-wide fleet.asset.read).
func RegisterSuppliers(router chi.Router, service app.SupplierService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization) error {
	if router == nil || missing(service) || missing(authorization.Source) || missing(authorization.Capabilities) || authorization.Now == nil {
		return app.ErrUnavailable
	}
	owned, gateway, err := organization.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	records := supplierRecords{}
	authorization.Records = records
	save := func(ctx context.Context, p orgapi.Principal, supplier string, input supplierSaveRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		expected := int64(0)
		if (input.Revision == nil) != (supplier == "") {
			return nil, orgapi.Malformed
		}
		if input.Revision != nil {
			expected = *input.Revision
		}
		command, err := app.NewSupplierSave(input.OperationID, supplier, expected, input.supplier(), supplier != "" && input.Document == nil)
		if err != nil {
			return nil, supplierMapped(err)
		}
		replayed, err := service.Save(ctx, p.Scope, actor, p.MembershipID, command)
		if err != nil {
			return nil, supplierMapped(err)
		}
		return map[string]any{"supplier_id": command.SupplierID(), "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
	}
	write, read := app.SupplierPolicy(true), app.SupplierPolicy(false)
	if err := guarded.Register(owned, SupplierCreatePath, gateway, supplierRule(write, false, 201), authorization, write, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input supplierSaveRequest) (any, error) {
		return save(ctx, p, "", input)
	}); err != nil {
		return err
	}
	if err := guarded.Register(owned, SupplierUpdatePath, gateway, supplierRule(write, true, 200), authorization, write, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input supplierSaveRequest) (any, error) {
		supplier, err := pathID(ctx, "supplier_id")
		if err != nil {
			return nil, err
		}
		return save(ctx, p, supplier, input)
	}); err != nil {
		return err
	}
	if err := guarded.Register(owned, SupplierArchivePath, gateway, supplierRule(write, true, 200), authorization, write, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input supplierArchiveRequest) (any, error) {
		actor, err := currentActor(ctx)
		if err != nil {
			return nil, err
		}
		supplier, err := pathID(ctx, "supplier_id")
		if err != nil {
			return nil, err
		}
		if input.Revision == nil {
			return nil, orgapi.Malformed
		}
		command, err := app.NewSupplierArchive(input.OperationID, supplier, *input.Revision)
		if err != nil {
			return nil, supplierMapped(err)
		}
		replayed, err := service.Archive(ctx, p.Scope, actor, p.MembershipID, command)
		if err != nil {
			return nil, supplierMapped(err)
		}
		return map[string]any{"supplier_id": supplier, "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	if err := guarded.Register(owned, SupplierListPath, gateway, supplierRule(read, false, 200), authorization, read, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input supplierListRequest) (any, error) {
		page, err := input.Page.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		binding := fmt.Sprintf("fleet.suppliers.v1:%d:%t:%s:%x", page.Limit, input.Archived, input.Kind, sha256.Sum256([]byte(input.Text)))
		return supplierPage(ctx, p, gateway, SupplierListPath, binding, page, func(actor app.FleetActor, after string) ([]map[string]any, string, error) {
			rows, next, err := service.List(ctx, p.Scope, actor, p.MembershipID, app.SupplierFilter{Archived: input.Archived, Kind: input.Kind, Text: input.Text, After: after, Limit: page.Limit})
			items := make([]map[string]any, 0, len(rows))
			for _, v := range rows {
				items = append(items, supplierItem(v))
			}
			return items, next, err
		})
	}); err != nil {
		return err
	}
	names := app.Policy(false)
	return guarded.Register(owned, SupplierNamesPath, gateway, supplierRule(names, false, 200), authorization, names, records, func(ctx context.Context, p orgapi.Principal, _ access.Decision, input allocationListRequest) (any, error) {
		page, err := input.Page.Normalize()
		if err != nil {
			return nil, orgapi.Malformed
		}
		return supplierPage(ctx, p, gateway, SupplierNamesPath, fmt.Sprintf("fleet.supplier-names.v1:%d", page.Limit), page, func(actor app.FleetActor, after string) ([]map[string]any, string, error) {
			rows, next, err := service.Names(ctx, p.Scope, actor, p.MembershipID, after, page.Limit)
			items := make([]map[string]any, 0, len(rows))
			for _, v := range rows {
				items = append(items, map[string]any{"supplier_id": v.ID, "name": v.Name, "kinds": v.Kinds, "archived": v.Archived})
			}
			return items, next, err
		})
	})
}

func supplierPage(ctx context.Context, p orgapi.Principal, gateway orgapi.Gateway, path, binding string, page orgapi.Page, read func(app.FleetActor, string) ([]map[string]any, string, error)) (any, error) {
	actor, err := currentActor(ctx)
	if err != nil {
		return nil, err
	}
	after, err := gateway.OpenCursor(p, path, binding, page.Cursor)
	if err != nil || after != "" && !canonical(after) {
		return nil, orgapi.Malformed
	}
	items, next, err := read(actor, after)
	if err != nil {
		return nil, supplierMapped(err)
	}
	if next != "" {
		if next, err = gateway.SealCursor(p, path, binding, next); err != nil {
			return nil, orgapi.Unavailable
		}
	}
	return map[string]any{"items": items, "next_cursor": next, "data_mode": "SYNTHETIC"}, nil
}
