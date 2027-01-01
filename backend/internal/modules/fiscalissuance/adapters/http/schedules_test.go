package http

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

func TestScheduleExactShape(t *testing.T) {
	const (
		key   = `"entry_id":"7b0e2a54-0000-4000-8000-000000002301"`
		base  = `{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000002311","revision":1,` + key + `,"schedule_revision":0,"installments":`
		line  = `{"due_date":"2029-02-28","amount_centavos":99}`
		valid = base + `[` + line + `]}`
	)
	for _, input := range []string{valid, base + `[]}`} {
		var in cashSchedule
		if httpapi.DecodeJSON([]byte(input), &in) != nil || in.Installments == nil || in.Revision == nil || *in.Revision != 1 {
			t.Fatal("lost terms")
		}
	}
	for i, input := range []string{
		base + `[null]}`, base + `null}`, base + `[[1]]}`, base + `[{}]}`,
		strings.Replace(valid, `"amount_centavos":99`, `"amount_centavos":99,"\u0061mount_centavos":1`, 1),
		strings.Replace(valid, "due_date", "Due_date", 1), strings.Replace(valid, "99}", "1.5}", 1),
		strings.Replace(valid, "99}", "null}", 1), strings.Replace(valid, "99}", `99,"extra":0}`, 1),
		strings.Replace(valid, "schedule_revision", "Schedule_revision", 1),
		strings.Replace(valid, `"revision":1,`, "", 1), strings.Replace(valid, `"schedule_revision":0`, `"schedule_revision":null`, 1),
	} {
		if httpapi.DecodeJSON([]byte(input), new(cashSchedule)) == nil {
			t.Errorf("invalid %d accepted", i)
		}
	}
	for _, tc := range []struct {
		dst  any
		body string
	}{
		{new(cashAgenda), `{"period":"OVERDUE"}`}, {new(cashTerms), "{" + key + "}"}, {new(cashSchedule), valid},
	} {
		wire := strings.TrimSuffix(tc.body, "}") + strings.Repeat(" ", client.MaxBody-len(tc.body)) + "}"
		if httpapi.DecodeJSON([]byte(wire), tc.dst) != nil || httpapi.DecodeJSON([]byte(strings.Replace(wire, "{", "{ ", 1)), tc.dst) == nil {
			t.Error("object size not enforced")
		}
	}
}

func (f *fiscalPages) Agenda(_ context.Context, _ app.Principal, in app.AgendaQuery, pos app.AgendaPosition) (app.Agenda, error) {
	f.calls++
	if pos.Number != 0 && (pos.Number != 5 || pos.Today != "2028-02-29" || pos.Receivable != "12345") {
		return app.Agenda{}, app.ErrInvalid
	}
	return app.Agenda{Period: in.Period, More: pos.Number == 0, Next: app.AgendaPosition{Number: 5, Today: "2028-02-29", Receivable: "12345"}}, nil
}

func TestFiscalAgendaCursorBinding(t *testing.T) {
	f := new(fiscalPages)
	req := app.SignedRequest{Action: "cash/agenda", Origin: "https://example.test", Body: []byte(`{"period":"OVERDUE"}`)}
	req.Proof.Client = "71d5d342-d450-464f-890a-52cefeac8224"
	read := func() (any, error) { return invoke(t.Context(), f, app.Principal{}, req, bytes.Repeat([]byte{36}, 32)) }
	v, err := read()
	if err != nil || !v.(app.Agenda).More {
		t.Fatal("missing agenda page", err)
	}
	cursor := v.(app.Agenda).Cursor
	req.Body = []byte(fmt.Sprintf(`{"period":"OVERDUE","cursor":%q}`, cursor))
	v, err = read()
	if err != nil || v.(app.Agenda).More || v.(app.Agenda).Cursor != "" {
		t.Fatal("lost agenda cursor", err)
	}
	req.Body = bytes.Replace(req.Body, []byte("OVERDUE"), []byte("UNDATED"), 1)
	if _, err := read(); !errors.Is(err, orgapi.Malformed) {
		t.Fatal("swapped periods")
	}
	req.Body = bytes.Replace(req.Body, []byte("UNDATED"), []byte("OVERDUE"), 1)
	req.Proof.Client = "71d5d342-d450-464f-890a-52cefeac8223"
	if _, err := read(); !errors.Is(err, orgapi.Malformed) || f.calls != 2 {
		t.Fatal("swapped grants")
	}
}
