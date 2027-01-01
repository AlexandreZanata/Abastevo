package http

import (
	"bytes"
	"context"
	"encoding/json"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type cashOverview struct {
	app.CashQuery
	Cursor string `json:"cursor,omitempty"`
}

func (cashOverview) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *cashOverview) UnmarshalJSON(raw []byte) error {
	type plain cashOverview
	var parsed plain
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	if err := checkFields(raw, true, placed(parsed.EstablishmentID, "month")...); err != nil {
		return err
	}
	*v = cashOverview(parsed)
	return nil
}

func (v cashOverview) filter() string { return placeFilter(v.Month, v.EstablishmentID) }

type cashHistory struct {
	EntryID string `json:"entry_id"`
	Cursor  string `json:"cursor,omitempty"`
}

func (cashHistory) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *cashHistory) UnmarshalJSON(raw []byte) error {
	type plain cashHistory
	var parsed plain
	if err := decodeCashPage(raw, &parsed, "entry_id"); err != nil {
		return err
	}
	*v = cashHistory(parsed)
	return nil
}

func decodeCashPage(raw []byte, dst any, filter string) error {
	if err := httpapi.DecodeJSON(raw, dst); err != nil {
		return err
	}
	return checkFields(raw, true, filter)
}

type cashRecord struct {
	orgapi.Command
	app.CashInput
}

func (v *cashRecord) UnmarshalJSON(raw []byte) error {
	type plain cashRecord
	var parsed plain
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	required := []string{"schema_version", "operation_id", "entry_id", "revision", "kind"}
	switch parsed.Kind {
	case "ALLOCATE":
		required = placed(parsed.EstablishmentID, "schema_version", "operation_id", "revision", "kind", "direction", "method", "reference", "allocations", "amount_centavos")
		var nested struct{ Allocations []json.RawMessage }
		if json.Unmarshal(raw, &nested) != nil || !parsed.CashInput.Valid() || parsed.Revision == nil || *parsed.Revision != parsed.Allocations[0].Revision {
			return orgapi.Malformed
		}
		for _, line := range nested.Allocations {
			if checkFields(line, false, "entry_id", "revision", "principal_centavos", "interest_centavos", "discount_centavos", "fee_centavos") != nil {
				return orgapi.Malformed
			}
		}
	case "WRITE_OFF":
		required = placed(parsed.EstablishmentID, append(required, "amount_centavos", "write_off_reason")...)
		if !parsed.CashInput.Valid() {
			return orgapi.Malformed
		}
	case "SETTLE", "REFUND":
		required = append(required, "amount_centavos", "method", "reference")
		if parsed.Transaction != nil {
			required = append(required, "transaction_centavos")
		}
	case "MATCH":
		required = append(required, "original_id", "amount_centavos", "direction", "reference")
	case "REVERSE":
		required = append(required, "original_id")
	default:
		return orgapi.Malformed
	}
	if parsed.OccurredOn != "" {
		required = append(required, "occurred_on")
	}
	if err := checkFields(raw, false, required...); err != nil {
		return err
	}
	*v = cashRecord(parsed)
	return nil
}

// Require the exact wire shape before omitted, null and empty strings can
// collapse into the same command. Only the first page allows an empty cursor.
// The gateway and application still validate the decoded scalar values.
func checkFields(raw []byte, page bool, required ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if page {
		if bytes.Equal(fields["cursor"], []byte("null")) {
			return orgapi.Malformed
		}
		delete(fields, "cursor")
	}
	if len(fields) != len(required) {
		return orgapi.Malformed
	}
	for _, key := range required {
		value := fields[key]
		if value == nil || bytes.Equal(value, []byte("null")) || bytes.Equal(value, []byte(`""`)) {
			return orgapi.Malformed
		}
	}
	return nil
}

type cashCursors struct {
	gateway       orgapi.Gateway
	subject       orgapi.Principal
	route, filter string
}

func cashCursor(g orgapi.Gateway, p app.Principal, path, filter string) cashCursors {
	return cashCursors{gateway: g, subject: orgapi.Principal{Scope: p.Scope, MembershipID: p.Member, Actor: orgapi.Actor{AccountID: p.Actor.AccountID}}, route: prefix + path, filter: "cash.v1:" + filter}
}

func (c cashCursors) open(token string) (app.CashPosition, error) {
	var pos app.CashPosition
	raw, err := c.gateway.OpenCursor(c.subject, c.route, c.filter, token)
	if err != nil || raw != "" && json.Unmarshal([]byte(raw), &pos) != nil {
		return pos, orgapi.Malformed
	}
	return pos, nil
}

func (c cashCursors) seal(page *app.CashPage) error {
	if !page.More {
		return nil
	}
	raw, err := json.Marshal(page.Next)
	if err != nil {
		return app.ErrUnavailable
	}
	// The request was already accepted, so a refusal here is a fault of ours.
	if page.Cursor, err = c.gateway.SealCursor(c.subject, c.route, c.filter, string(raw)); err != nil {
		return app.ErrUnavailable
	}
	return nil
}

func registerCash(router chi.Router, service app.CashWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := registerMovements(router, service, gateway, auth); err != nil {
		return err
	}
	const list = "cash/read"
	const history = "cash/history"
	if err := register(router, list, gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, in cashOverview) (any, error) {
		cursor := cashCursor(gateway, p, list, in.filter())
		pos, err := cursor.open(in.Cursor)
		if err != nil {
			return nil, err
		}
		out, err := service.CashRead(ctx, p, in.CashQuery, pos)
		if err != nil {
			return nil, err
		}
		if err = cursor.seal(&out.CashPage); err != nil {
			return nil, err
		}
		return out, nil
	}); err != nil {
		return err
	}
	if err := register(router, history, gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, in cashHistory) (any, error) {
		cursor := cashCursor(gateway, p, history, in.EntryID)
		pos, err := cursor.open(in.Cursor)
		if err != nil {
			return nil, err
		}
		out, err := service.CashHistory(ctx, p, in.EntryID, pos)
		if err != nil {
			return nil, err
		}
		if err = cursor.seal(&out.CashPage); err != nil {
			return nil, err
		}
		return out, nil
	}); err != nil {
		return err
	}
	return register(router, "cash/record", gateway, auth, app.CashPolicy(true), func(ctx context.Context, p app.Principal, in cashRecord) (any, error) {
		if in.Revision == nil {
			return nil, orgapi.Malformed
		}
		again, err := service.RecordCash(ctx, p, in.OperationID, *in.Revision, in.CashInput)
		return receipt{in.OperationID, again}, err
	})
}
