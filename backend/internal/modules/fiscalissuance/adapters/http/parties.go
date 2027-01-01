package http

import (
	"bytes"
	"context"
	"encoding/json"
	"unicode/utf8"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

var partyFields = []string{"role", "name", "document", "ie_indicator", "state_registration", "street", "street_number",
	"complement", "district", "postal_code", "municipality_code", "supplier_id"}

type partyList struct {
	Role   string `json:"role"`
	Search string `json:"search"`
	Cursor string `json:"cursor"`
}

func (partyList) Credentials() orgapi.Session { return orgapi.Session{} }
func (partyList) MaxRequestBytes() int64      { return client.MaxBody }

// An empty filter would read as no filter, so an optional field is present
// with a value or absent.
func (v *partyList) UnmarshalJSON(raw []byte) error {
	type wire partyList
	var input wire
	if len(raw) > client.MaxBody || !utf8.Valid(raw) || httpapi.DecodeJSON(raw, &input) != nil {
		return orgapi.Malformed
	}
	var present []string
	for name, value := range map[string]string{"role": input.Role, "search": input.Search, "cursor": input.Cursor} {
		if value != "" {
			present = append(present, name)
		}
	}
	if checkFields(raw, false, present...) != nil {
		return orgapi.Malformed
	}
	*v = partyList(input)
	return nil
}

type partyRead struct {
	ID string `json:"party_id"`
}

func (partyRead) Credentials() orgapi.Session { return orgapi.Session{} }
func (partyRead) MaxRequestBytes() int64      { return client.MaxBody }
func (v *partyRead) UnmarshalJSON(raw []byte) error {
	type wire partyRead
	return exact(raw, (*wire)(v), "party_id")
}

type partyDraft struct {
	ID string `json:"draft_id"`
}

func (partyDraft) Credentials() orgapi.Session { return orgapi.Session{} }
func (partyDraft) MaxRequestBytes() int64      { return client.MaxBody }
func (v *partyDraft) UnmarshalJSON(raw []byte) error {
	type wire partyDraft
	return exact(raw, (*wire)(v), "draft_id")
}

// exact decodes one bounded object that holds every named field and no other.
func exact(raw []byte, into any, fields ...string) error {
	if len(raw) > client.MaxBody || !utf8.Valid(raw) || httpapi.DecodeJSON(raw, into) != nil || checkFields(raw, false, fields...) != nil {
		return orgapi.Malformed
	}
	return nil
}

type partySave struct {
	orgapi.Command
	app.PartyInput
}

func (partySave) MaxRequestBytes() int64 { return client.MaxBody }
func (v *partySave) UnmarshalJSON(raw []byte) error {
	type wire partySave
	var input wire
	if err := exact(raw, &input, "schema_version", "operation_id", "privacy_nonce", "party_id", "expected_revision", "party"); err != nil {
		return err
	}
	var obj struct {
		Party map[string]json.RawMessage `json:"party"`
	}
	if json.Unmarshal(raw, &obj) != nil || len(obj.Party) != len(partyFields) {
		return orgapi.Malformed
	}
	for _, key := range partyFields {
		if obj.Party[key] == nil || bytes.Equal(obj.Party[key], []byte("null")) {
			return orgapi.Malformed
		}
	}
	*v = partySave(input)
	return nil
}

type partyErase struct {
	orgapi.Command
	app.PartyErasure
}

func (partyErase) MaxRequestBytes() int64 { return client.MaxBody }
func (v *partyErase) UnmarshalJSON(raw []byte) error {
	type wire partyErase
	return exact(raw, (*wire)(v), "schema_version", "operation_id", "party_id", "expected_revision")
}

type partyChoose struct {
	orgapi.Command
	app.PartyChoice
}

func (partyChoose) MaxRequestBytes() int64 { return client.MaxBody }
func (v *partyChoose) UnmarshalJSON(raw []byte) error {
	type wire partyChoose
	fields := []string{"schema_version", "operation_id", "draft_id", "expected_choice"}
	if exact(raw, (*wire)(v), fields...) == nil {
		return nil
	}
	return exact(raw, (*wire)(v), append(fields, "party_id", "party_revision")...)
}

func registerParties(router chi.Router, service app.PartyWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, "parties/list", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in partyList) (any, error) {
		subject := orgapi.Principal{Scope: p.Scope, MembershipID: p.Member, Actor: orgapi.Actor{AccountID: p.Actor.AccountID}}
		const route = prefix + "parties/list"
		// The filter binds the cursor as a digest input and is not stored in it.
		filter, err := json.Marshal([]string{"parties.v1", in.Role, in.Search})
		if err != nil {
			return nil, app.ErrUnavailable
		}
		query := app.PartyQuery{Role: in.Role, Search: in.Search}
		token, err := gateway.OpenCursor(subject, route, string(filter), in.Cursor)
		if err != nil || token != "" && json.Unmarshal([]byte(token), &query.After) != nil {
			return nil, orgapi.Malformed
		}
		page, err := service.Parties(ctx, p, query)
		if err != nil || !page.More {
			return page, err
		}
		key, err := json.Marshal(page.Next)
		if err != nil {
			return nil, app.ErrUnavailable
		}
		page.Cursor, err = gateway.SealCursor(subject, route, string(filter), string(key))
		return page, err
	}); err != nil {
		return err
	}
	if err := register(router, "parties/read", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in partyRead) (any, error) {
		return service.ReadParty(ctx, p, in.ID)
	}); err != nil {
		return err
	}
	if err := register(router, "parties/save", gateway, auth, app.Policy(true), func(ctx context.Context, p app.Principal, in partySave) (any, error) {
		again, err := service.SaveParty(ctx, p, in.OperationID, in.PartyInput)
		return receipt{in.OperationID, again}, err
	}); err != nil {
		return err
	}
	if err := register(router, "parties/erase", gateway, auth, app.ErasePolicy(), func(ctx context.Context, p app.Principal, in partyErase) (any, error) {
		again, err := service.EraseParty(ctx, p, in.OperationID, in.PartyErasure)
		return receipt{in.OperationID, again}, err
	}); err != nil {
		return err
	}
	if err := register(router, "parties/draft", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in partyDraft) (any, error) {
		return service.DraftParty(ctx, p, in.ID)
	}); err != nil {
		return err
	}
	return register(router, "parties/choose", gateway, auth, app.Policy(true), func(ctx context.Context, p app.Principal, in partyChoose) (any, error) {
		again, err := service.ChooseParty(ctx, p, in.OperationID, in.PartyChoice)
		return receipt{in.OperationID, again}, err
	})
}
