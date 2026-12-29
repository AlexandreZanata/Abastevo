package http

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

const (
	placeA = "7b0e2a54-0000-4000-8000-000000002001"
	placeB = "7b0e2a54-0000-4000-8000-000000002002"
)

// B-BR-FIS-202. An omitted establishment keeps each earlier request, and a
// present one is never read as an omission.
func TestEstablishmentIsOptionalAndExact(t *testing.T) {
	for name, c := range map[string]struct {
		body   string
		target func() any
	}{
		"overview":  {`{"cursor":"x"}`, func() any { return new(overview) }},
		"report":    {`{"month":"2026-12"}`, func() any { return new(report) }},
		"breakdown": {`{"month":"2026-12","include_expenses":true}`, func() any { return new(report) }},
		"stock":     {`{"sku":"A-1"}`, func() any { return new(stockRead) }},
		"card":      {`{"sku":"A-1","revision":2}`, func() any { return new(stockHistory) }},
		"cash":      {`{"month":"2026-12","cursor":"x"}`, func() any { return new(cashOverview) }},
		"movements": {`{"month":"2026-12","status":"PENDING"}`, func() any { return new(movementsRequest) }},
		"agenda":    {`{"period":"OVERDUE"}`, func() any { return new(cashAgenda) }},
		"compare":   {`{"lines":[{"reference":"SYNTHETIC","direction":"IN","amount_centavos":1}]}`, func() any { return new(statementCompare) }},
		"posting":   {`{"schema_version":1,"operation_id":"` + placeA + `","kind":"SERVICE","amount_centavos":1}`, func() any { return new(posting) }},
	} {
		if err := httpapi.DecodeJSON([]byte(c.body), c.target()); err != nil {
			t.Errorf("%s changed: %v", name, err)
		}
		with := func(field string) string { return strings.TrimSuffix(c.body, "}") + "," + field + "}" }
		var in struct {
			ID string `json:"establishment_id"`
		}
		target := c.target()
		if err := httpapi.DecodeJSON([]byte(with(`"establishment_id":"`+placeA+`"`)), target); err != nil {
			t.Errorf("%s refused an establishment: %v", name, err)
			continue
		}
		if raw, err := json.Marshal(target); err != nil || json.Unmarshal(raw, &in) != nil || name != "stock" && name != "card" && in.ID != placeA {
			t.Errorf("%s lost the establishment", name)
		}
		for _, bad := range []string{`"establishment_id":null`, `"establishment_id":""`, `"Establishment_id":"` + placeA + `"`,
			`"establishment_id":"` + placeA + `","establishment_id":"` + placeB + `"`, `"establishment":"` + placeA + `"`} {
			if httpapi.DecodeJSON([]byte(with(bad)), c.target()) == nil {
				t.Errorf("%s accepted %s", name, bad)
			}
		}
	}
}

// B-BR-FIS-205. A transfer names both sides, and nothing else has a destination.
func TestTransferCommand(t *testing.T) {
	const canon = `{"kind":"TRANSFER","sku":"A-1","quantity_milli":1500,"expected_revision":3,"establishment_id":"` + placeA + `","destination_id":"` + placeB + `"}`
	const head = `{"schema_version":1,"operation_id":"` + placeA + `",`
	decode := func(tail string) (posting, error) {
		var p posting
		err := httpapi.DecodeJSON([]byte(head+tail), &p)
		return p, err
	}
	p, err := decode(canon[1:])
	if err != nil || !p.Input.Valid() || !machinePostingFields([]byte(head+canon[1:])) {
		t.Fatal("transfer refused", err)
	}
	if raw, err := json.Marshal(p.Input); err != nil || string(raw) != canon {
		t.Fatalf("receipt binding %s", raw)
	}
	for _, change := range [][2]string{
		{`,"destination_id":"` + placeB + `"`, ``}, {placeB, placeA}, {placeB, site.Company}, {placeB, site.Default}, {placeB, strings.ToUpper(placeB) + "0"},
		{`"establishment_id":"` + placeA + `",`, ``}, {`"establishment_id":"` + placeA, `"establishment_id":"` + site.Company},
		{`:1500`, `:0`}, {`:1500`, `:-1`}, {`,"expected_revision":3`, ``}, {`:3,`, `:0,`}, {`"sku":"A-1",`, ``},
		{`"sku"`, `"unit":"UN","sku"`}, {`"sku"`, `"amount_centavos":1,"sku"`}, {`"sku"`, `"original_id":"` + placeB + `","sku"`},
		{`"TRANSFER"`, `"SALE"`}, {`"TRANSFER"`, `"PURCHASE"`}, {`"destination_id"`, `"Destination_id"`}, {`"destination_id":"` + placeB + `"`, `"destination_id":null`},
	} {
		if p, err := decode(strings.Replace(canon[1:], change[0], change[1], 1)); err == nil && p.Input.Valid() {
			t.Errorf("accepted %v", change)
		}
	}
	// Only a read can ask for the company as a whole.
	if p, err := decode(`"kind":"SERVICE","amount_centavos":1,"establishment_id":"` + site.Company + `"}`); err == nil && p.Input.Valid() {
		t.Error("posted to the whole company")
	}
}

func TestDefaultEstablishmentCommand(t *testing.T) {
	const body = `{"schema_version":1,"operation_id":"` + placeA + `","establishment_id":"` + placeB + `"}`
	var in establishmentDefault
	if err := httpapi.DecodeJSON([]byte(body), &in); err != nil || in.EstablishmentID != placeB || in.OperationID != placeA {
		t.Fatal(err)
	}
	for _, bad := range []string{`{}`, strings.Replace(body, placeB, "", 1), strings.Replace(body, `"establishment_id"`, `"Establishment_id"`, 1), strings.Replace(body, "}", `,"force":true}`, 1)} {
		if httpapi.DecodeJSON([]byte(bad), new(establishmentDefault)) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for raw, ok := range map[string]bool{`{}`: true, `null`: false, `[]`: false, `{"establishment_id":"` + placeA + `"}`: false} {
		if (httpapi.DecodeJSON([]byte(raw), new(establishmentList)) == nil) != ok {
			t.Errorf("list %s", raw)
		}
	}
}

// B-BR-FIS-204 and 208. The panel names the missing right. A signed client
// that asks for the whole company only learns that it may not.
func TestCompanyTotalRefusal(t *testing.T) {
	w := httptest.NewRecorder()
	machineError(w, site.ErrWhole)
	if w.Code != 403 || strings.TrimSpace(w.Body.String()) != `{"code":"FORBIDDEN"}` {
		t.Fatal(w.Code, w.Body)
	}
	panel := httptest.NewRecorder()
	orgapi.WriteError(panel, httptest.NewRequest("POST", "/", nil), mapped(site.ErrWhole, "fiscal.ledger.manage"))
	if panel.Code != 403 || !strings.Contains(panel.Body.String(), "fiscal.ledger.manage") {
		t.Fatal(panel.Code, panel.Body)
	}
	if errors.Is(mapped(site.ErrUnknown, ""), app.ErrMissing) {
		t.Fatal("leaked an internal error")
	}
}
