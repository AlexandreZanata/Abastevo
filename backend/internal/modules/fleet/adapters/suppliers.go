package adapters

import (
	"context"
	"errors"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fleet"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	supplierCreatedAction  = "fleet.supplier.created"
	supplierUpdatedAction  = "fleet.supplier.updated"
	supplierArchivedAction = "fleet.supplier.archived"
	supplierTarget         = "supplier"
)

func SupplierAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: supplierCreatedAction, TargetType: supplierTarget}, {Action: supplierUpdatedAction, TargetType: supplierTarget}, {Action: supplierArchivedAction, TargetType: supplierTarget}}
}

// SupplierAuthority proves the caller's current organization-wide right in
// the transaction that reads or writes the registry.
type SupplierAuthority interface {
	CheckSupplierTx(context.Context, pgx.Tx, kernel.OrgScope, app.FleetActor, string, access.Policy) error
}

// SupplierStore owns the private supplier registry (EMP-FLEET-009). It only
// reads the public station catalog.
type SupplierStore struct {
	Pool      *pgxpool.Pool
	Authority SupplierAuthority
	Audit     auditing.TransactionRunner
}

var _ app.SupplierService = SupplierStore{}

func (s SupplierStore) transaction(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, policy access.Policy, work func(pgx.Tx, *q.Queries) error) error {
	if err := validCall(scope, actor, member); err != nil {
		return err
	}
	if s.Pool == nil || s.Authority == nil || s.Audit == nil {
		return app.ErrUnavailable
	}
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckSupplierTx(ctx, tx, scope, actor, member, policy); err != nil {
			return err
		}
		return work(tx, q.New(tx))
	})
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.ConstraintName == "org_suppliers_document" {
			return app.ErrDocumentTaken
		}
		if errors.Is(err, audit.ErrReused) {
			return app.ErrOperationReused
		}
		return storeError(ctx, err)
	}
	return nil
}

func (s SupplierStore) change(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member, action, operation, supplier, digest string, expected int64, effect func(*q.Queries) (int64, error)) (bool, error) {
	replayed := false
	err := s.transaction(ctx, scope, actor, member, app.SupplierPolicy(true), func(tx pgx.Tx, _ *q.Queries) error {
		if digest == "" {
			return app.ErrUnavailable
		}
		event := audit.Event{OperationID: operation, ActorID: actor.AccountID, Action: action, TargetType: supplierTarget, TargetID: supplier, RequestHash: digest}
		var err error
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			queries := q.New(tx)
			if expected > 0 {
				current, err := queries.SupplierRevision(ctx, q.SupplierRevisionParams{OrgID: scope.OrgID().String(), ID: supplier})
				if err != nil {
					return err
				}
				if current.Archived || current.Revision != expected {
					return app.ErrConflict
				}
			}
			n, err := effect(queries)
			if err == nil && n != 1 {
				return app.ErrConflict
			}
			return err
		})
		return err
	})
	return replayed && err == nil, err
}

func (s SupplierStore) Save(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, command app.SupplierSave) (bool, error) {
	v, org, id := command.Content(), scope.OrgID().String(), command.SupplierID()
	kinds := make([]string, 0, len(v.Kinds))
	for _, kind := range v.Kinds {
		kinds = append(kinds, string(kind))
	}
	action := supplierUpdatedAction
	if command.Create() {
		action = supplierCreatedAction
	}
	return s.change(ctx, scope, actor, member, action, command.OperationID(), id, command.Digest(scope), command.Expected(), func(queries *q.Queries) (int64, error) {
		if v.StationID != "" {
			known, err := queries.SupplierStationExists(ctx, v.StationID)
			if err != nil {
				return 0, err
			}
			if !known {
				return 0, fleet.ErrInvalid
			}
		}
		if command.Create() {
			return 1, queries.CreateSupplier(ctx, q.CreateSupplierParams{OrgID: org, ID: id, Kinds: kinds, Name: v.Name, LegalName: v.LegalName, DocumentKind: v.DocumentKind, Document: v.Document,
				Municipality: v.Municipality, State: v.State, Contact: v.Contact, StationID: v.StationID, Member: member})
		}
		return queries.UpdateSupplier(ctx, q.UpdateSupplierParams{OrgID: org, ID: id, Kinds: kinds, Name: v.Name, LegalName: v.LegalName, DocumentKind: v.DocumentKind, Document: v.Document,
			Municipality: v.Municipality, State: v.State, Contact: v.Contact, StationID: v.StationID, KeepDocument: command.KeepDocument(), Expected: command.Expected()})
	})
}

func (s SupplierStore) Archive(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, command app.SupplierArchive) (bool, error) {
	return s.change(ctx, scope, actor, member, supplierArchivedAction, command.OperationID(), command.SupplierID(), command.Digest(scope), command.Expected(), func(queries *q.Queries) (int64, error) {
		return queries.ArchiveSupplier(ctx, q.ArchiveSupplierParams{OrgID: scope.OrgID().String(), ID: command.SupplierID(), Expected: command.Expected()})
	})
}

func readKinds(raw []string) ([]fleet.SupplierKind, error) {
	out := make([]fleet.SupplierKind, 0, len(raw))
	for _, value := range raw {
		kind, err := fleet.ParseSupplierKind(value)
		if err != nil {
			return nil, app.ErrUnavailable
		}
		out = append(out, kind)
	}
	return out, nil
}

func (s SupplierStore) List(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member string, filter app.SupplierFilter) ([]app.SupplierView, string, error) {
	if err := filter.Validate(); err != nil {
		return nil, "", err
	}
	document := ""
	if _, normalized, err := fleet.SupplierDocument(filter.Text); err == nil {
		document = normalized
	}
	items, next := make([]app.SupplierView, 0, filter.Limit), ""
	err := s.transaction(ctx, scope, actor, member, app.SupplierPolicy(false), func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ListSuppliers(ctx, q.ListSuppliersParams{OrgID: scope.OrgID().String(), Archived: filter.Archived, Kind: string(filter.Kind), Text: filter.Text, Document: document, AfterID: filter.After, RowLimit: int32(filter.Limit + 1)})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if len(items) == filter.Limit {
				next = items[filter.Limit-1].ID
				return nil
			}
			kinds, err := readKinds(row.Kinds)
			if err != nil || !row.UpdatedAt.Valid {
				return app.ErrUnavailable
			}
			v := app.SupplierView{ID: row.ID, Revision: row.Revision, StationName: kernel.PublicStationName(row.StationName, ""), UpdatedAt: row.UpdatedAt.Time.UTC(),
				Supplier: fleet.Supplier{Kinds: kinds, Name: row.Name, LegalName: row.LegalName, DocumentKind: row.DocumentKind, Document: row.Document, Municipality: row.Municipality, State: row.State, Contact: row.Contact, StationID: row.StationID}}
			if row.ArchivedAt.Valid {
				at := row.ArchivedAt.Time.UTC()
				v.ArchivedAt = &at
			}
			items = append(items, v)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return items, next, nil
}

func (s SupplierStore) Names(ctx context.Context, scope kernel.OrgScope, actor app.FleetActor, member, after string, limit int) ([]app.SupplierName, string, error) {
	if err := (app.SupplierFilter{After: after, Limit: limit}).Validate(); err != nil {
		return nil, "", err
	}
	items, next := make([]app.SupplierName, 0, limit), ""
	err := s.transaction(ctx, scope, actor, member, app.Policy(false), func(_ pgx.Tx, queries *q.Queries) error {
		rows, err := queries.ListSupplierNames(ctx, q.ListSupplierNamesParams{OrgID: scope.OrgID().String(), AfterID: after, RowLimit: int32(limit + 1)})
		if err != nil {
			return err
		}
		for _, row := range rows {
			if len(items) == limit {
				next = items[limit-1].ID
				return nil
			}
			kinds, err := readKinds(row.Kinds)
			if err != nil {
				return err
			}
			items = append(items, app.SupplierName{ID: row.ID, Name: row.Name, Kinds: kinds, Archived: row.Archived})
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return items, next, nil
}
