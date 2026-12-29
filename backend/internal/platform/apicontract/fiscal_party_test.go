package apicontract

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	grants "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// B-BR-FIS-230 to 236. The documented examples are what the server accepts
// and answers, and no signed client reaches a party.
func TestFiscalPartyContract(t *testing.T) {
	doc := loadSpec(t)
	type obj = map[string]any
	type command struct {
		OperationID string `json:"operation_id"`
		Version     int    `json:"schema_version"`
	}
	var (
		list   struct{ Role, Search string }
		page   fiscal.PartyList
		read   struct{ Party_id string }
		view   fiscal.PartyView
		draft  struct{ Draft_id string }
		choice fiscal.DraftParty
	)
	save := new(struct {
		command
		fiscal.PartyInput
	})
	erase := new(struct {
		command
		fiscal.PartyErasure
	})
	choose := new(struct {
		command
		fiscal.PartyChoice
	})
	examples := map[string]obj{}
	for action, dst := range map[string][2]any{
		"list": {&list, &page}, "read": {&read, &view}, "save": {save, nil}, "erase": {erase, nil}, "draft": {&draft, &choice}, "choose": {choose, nil},
	} {
		if grants.RequiredScope("parties/"+action) != "" {
			t.Fatal("machine scope for a party", action)
		}
		item := doc.Paths.Value("/v1/orgs/{org_id}/fiscal/parties/" + action)
		if item == nil || item.Post == nil {
			t.Fatal("missing party route", action)
		}
		op := item.Post
		request, response := op.RequestBody.Value.Content.Get("application/json"), op.Responses.Value("200").Value.Content.Get("application/json")
		raw, err := json.Marshal(request.Example)
		if err != nil || httpapi.DecodeJSON(raw, dst[0]) != nil || request.Schema.Value.VisitJSON(request.Example) != nil {
			t.Fatal("request example", action, err)
		}
		examples[action] = request.Example.(obj)
		if err := response.Schema.Value.VisitJSON(response.Example); err != nil {
			t.Fatal("response example", action, err)
		}
		if dst[1] == nil {
			continue
		}
		raw, err = json.Marshal(response.Example)
		if err != nil || httpapi.DecodeJSON(raw, dst[1]) != nil {
			t.Fatal("response DTO", action, err)
		}
		var back any
		if raw, err = json.Marshal(dst[1]); err != nil || json.Unmarshal(raw, &back) != nil || response.Schema.Value.VisitJSON(back) != nil {
			t.Fatal("response DTO drift", action, err)
		}
	}
	if !save.Valid() || !erase.Valid() || !choose.Valid() || !(fiscal.PartyQuery{Role: list.Role, Search: list.Search}).Valid() ||
		page.Items[0].ID != view.ID || *view.Party != save.Party || choice.Frozen.Revision != choose.Revision || choice.Frozen.ID != view.ID {
		t.Fatal("examples disagree with each other")
	}

	check := func(name string, valid bool, body obj) {
		t.Helper()
		if (doc.Components.Schemas["EnterpriseFiscal"+name].Value.VisitJSON(body) == nil) != valid {
			t.Fatalf("%s expected valid=%v for %v", name, valid, body)
		}
	}
	for name, sample := range map[string]obj{"PartySave": examples["save"], "PartyErase": examples["erase"], "PartyRead": examples["read"], "PartyDraftRead": examples["draft"], "Party": examples["save"]["party"].(obj)} {
		for key := range sample {
			bad := maps.Clone(sample)
			bad[key] = nil
			check(name, false, bad)
			delete(bad, key)
			check(name, false, bad)
		}
		bad := maps.Clone(sample)
		bad["phone"] = "1"
		check(name, false, bad)
	}
	for field, values := range map[string][]any{
		"role": {"", "OTHER"}, "name": {"", "A", " Ana", "Ana ", "a\nb", "東京", strings.Repeat("a", 161)}, "document": {"529.982.247-25", "1", "zzbuyer0000140", "00000000000"},
		"ie_indicator": {"", "3", float64(9)}, "state_registration": {"1", "ISENTO", strings.Repeat("1", 15)}, "street": {" Rua", strings.Repeat("a", 61)},
		"postal_code": {"00000000", "7889000"}, "municipality_code": {"5407925", "510792"}, "supplier_id": {"x"},
	} {
		for _, value := range values {
			bad := maps.Clone(examples["save"]["party"].(obj))
			bad[field] = value
			check("Party", false, bad)
		}
	}
	for _, field := range []string{"party_id", "party_revision"} {
		bad := maps.Clone(examples["choose"])
		delete(bad, field)
		check("PartyChoose", false, bad)
	}
	erased := obj{"party_id": view.ID, "revision": 2.0, "state": "ERASED", "recorded_at": "2026-12-29T12:00:00Z", "document_kind": ""}
	check("PartyView", true, erased)
	erased["party"] = examples["save"]["party"]
	check("PartyView", false, erased)
	check("PartyView", false, obj{"party_id": view.ID, "revision": 2.0, "state": "ACTIVE", "document_kind": ""})
	row := obj{"party_id": view.ID, "revision": 1.0, "role": "CUSTOMER", "name": "Ana Teste", "document_kind": "CPF", "document_masked": "***.***.***-25", "municipality_code": ""}
	check("PartyRow", true, row)
	row["document_masked"] = "52998224725"
	check("PartyRow", false, row)
}
