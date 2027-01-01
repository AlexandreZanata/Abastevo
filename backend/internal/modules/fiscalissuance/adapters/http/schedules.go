package http

import (
	"context"
	"encoding/json"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

type cashTerms struct {
	EntryID string `json:"entry_id"`
}

func (cashTerms) Credentials() orgapi.Session { return orgapi.Session{} }
func (v *cashTerms) UnmarshalJSON(raw []byte) error {
	type plain cashTerms
	var parsed plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &parsed) != nil || checkFields(raw, false, "entry_id") != nil {
		return orgapi.Malformed
	}
	*v = cashTerms(parsed)
	return nil
}

type cashSchedule struct {
	orgapi.Command
	app.ScheduleInput
}

func (v *cashSchedule) UnmarshalJSON(raw []byte) error {
	type plain cashSchedule
	var parsed plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &parsed) != nil || checkFields(raw, false, "schema_version", "operation_id", "revision", "entry_id", "schedule_revision", "installments") != nil {
		return orgapi.Malformed
	}
	var wire struct {
		Installments []json.RawMessage `json:"installments"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return orgapi.Malformed
	}
	for _, line := range wire.Installments {
		if checkFields(line, false, "due_date", "amount_centavos") != nil {
			return orgapi.Malformed
		}
	}
	*v = cashSchedule(parsed)
	return nil
}

type cashAgenda struct {
	app.AgendaQuery
	Cursor string `json:"cursor,omitempty"`
}

func (cashAgenda) Credentials() orgapi.Session { return orgapi.Session{} }
func (v *cashAgenda) UnmarshalJSON(raw []byte) error {
	type plain cashAgenda
	var parsed plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &parsed) != nil || checkFields(raw, true, placed(parsed.EstablishmentID, "period")...) != nil {
		return orgapi.Malformed
	}
	*v = cashAgenda(parsed)
	return nil
}

func (v cashAgenda) filter() string { return placeFilter(v.Period, v.EstablishmentID) }

func registerSchedules(router chi.Router, service app.ScheduleWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, "cash/terms", gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, in cashTerms) (any, error) {
		return service.Terms(ctx, p, in.EntryID)
	}); err != nil {
		return err
	}
	if err := register(router, "cash/schedule", gateway, auth, app.CashPolicy(true), func(ctx context.Context, p app.Principal, in cashSchedule) (any, error) {
		if in.Revision == nil {
			return nil, orgapi.Malformed
		}
		replay, err := service.RecordSchedule(ctx, p, in.OperationID, *in.Revision, in.ScheduleInput)
		return receipt{in.OperationID, replay}, err
	}); err != nil {
		return err
	}
	const path = "cash/agenda"
	return register(router, path, gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, in cashAgenda) (any, error) {
		c := cashCursor(gateway, p, path, in.filter())
		var pos app.AgendaPosition
		raw, err := gateway.OpenCursor(c.subject, c.route, c.filter, in.Cursor)
		if err != nil || raw != "" && json.Unmarshal([]byte(raw), &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := service.Agenda(ctx, p, in.AgendaQuery, pos)
		if err != nil {
			return nil, err
		}
		if v.More {
			data, e := json.Marshal(v.Next)
			if e != nil {
				return nil, app.ErrUnavailable
			}
			v.Cursor, err = gateway.SealCursor(c.subject, c.route, c.filter, string(data))
		}
		return v, err
	})
}
