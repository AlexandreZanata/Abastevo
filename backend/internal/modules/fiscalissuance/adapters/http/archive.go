package http

import (
	"context"
	"encoding/json"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type archiveList struct {
	Month  string `json:"month"`
	Cursor string `json:"cursor,omitempty"`
}

func (archiveList) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *archiveList) UnmarshalJSON(raw []byte) error {
	type plain archiveList
	var parsed plain
	if err := decodeCashPage(raw, &parsed, "month"); err != nil {
		return err
	}
	*v = archiveList(parsed)
	return nil
}

type archiveOpen struct {
	DocumentID string `json:"document_id"`
}

func (archiveOpen) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *archiveOpen) UnmarshalJSON(raw []byte) error {
	type plain archiveOpen
	var parsed plain
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	if err := checkFields(raw, false, "document_id"); err != nil {
		return err
	}
	*v = archiveOpen(parsed)
	return nil
}

type archiveHold struct {
	orgapi.Command
	app.HoldInput
}

func (v *archiveHold) UnmarshalJSON(raw []byte) error {
	type plain archiveHold
	var parsed plain
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	if err := checkFields(raw, false, "schema_version", "operation_id", "document_id", "action", "reason", "expected_hold_revision"); err != nil {
		return err
	}
	*v = archiveHold(parsed)
	return nil
}

// RegisterArchive mounts the stored documents (B-BR-FIS-251 to 253). Reading
// needs a role and never a paid plan.
func RegisterArchive(r chi.Router, service app.Archive, cookies company.Handler, gateway orgapi.Gateway, auth access.Authorization) error {
	if service == nil || auth.Structure != nil {
		return app.ErrUnavailable
	}
	router, gateway, err := organization.CompanyEntry(r, cookies, gateway)
	if err != nil {
		return err
	}
	read := app.DocumentPolicy(app.ReadDocument)
	if err := register(router, "archive/list", gateway, auth, read, func(ctx context.Context, p app.Principal, in archiveList) (any, error) {
		principal := orgapi.Principal{Scope: p.Scope, MembershipID: p.Member, Actor: orgapi.Actor{AccountID: p.Actor.AccountID}}
		const route = prefix + "archive/list"
		filter := "fiscal.archive.v1:" + in.Month
		raw, err := gateway.OpenCursor(principal, route, filter, in.Cursor)
		if err != nil {
			return nil, orgapi.Malformed
		}
		var pos app.ArchivePosition
		if raw != "" && json.Unmarshal([]byte(raw), &pos) != nil {
			return nil, orgapi.Malformed
		}
		page, err := service.ArchiveList(ctx, p, app.ArchiveQuery{Month: in.Month}, pos)
		if err != nil || !page.More {
			return page, err
		}
		key, err := json.Marshal(page.Next)
		if err != nil {
			return nil, app.ErrUnavailable
		}
		page.Cursor, err = gateway.SealCursor(principal, route, filter, string(key))
		return page, err
	}); err != nil {
		return err
	}
	if err := register(router, "archive/open", gateway, auth, read, func(ctx context.Context, p app.Principal, in archiveOpen) (any, error) {
		file, err := service.ArchiveOpen(ctx, p, in.DocumentID)
		if err != nil {
			return nil, err
		}
		return file, nil
	}); err != nil {
		return err
	}
	return register(router, "archive/hold", gateway, auth, app.DocumentPolicy(app.HoldDocument), func(ctx context.Context, p app.Principal, in archiveHold) (any, error) {
		if in.Command.Revision != nil {
			return nil, app.ErrInvalid
		}
		again, err := service.ArchiveHold(ctx, p, in.OperationID, in.HoldInput)
		return receipt{in.OperationID, again}, err
	})
}
