package apicontract

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// The community reads of the coin program are anonymous and their closed
// shapes have no field for an account, a balance, a token or the reader's
// position (B-BR-COIN-21..24).
func TestCoinCommunityReadsStayPublicAndPrivate(t *testing.T) {
	doc, _ := companyRoutes(t)
	private := regexp.MustCompile(`"(account_id|balance|contributor_ref|contributor_id|attribution_token|amount_milli_brl|latitude|longitude|show_guardian)"`)
	for path, name := range map[string]string{"/v1/community/goal": "CommunityCityGoal", "/v1/community/missions": "CommunityMissionPage",
		"/v1/community/drivers/monthly": "CommunityMonthlyRanking", "/v1/stations/{station_id}/guardian": "StationGuardianView"} {
		read := doc.Paths.Value(path).Get
		if read.Security == nil || len(*read.Security) != 0 {
			t.Errorf("%s is not anonymous", path)
		}
		answer := read.Responses.Value("200").Value
		if schema := answer.Content.Get("application/json").Schema; schema.Ref != "#/components/schemas/"+name {
			t.Errorf("%s answers %s", path, schema.Ref)
		}
		if policy := answer.Headers["Cache-Control"]; policy == nil {
			t.Errorf("%s states no cache policy", path)
		}
		raw, err := json.Marshal(doc.Components.Schemas[name].Value)
		if err != nil {
			t.Fatal(err)
		}
		if found := private.Find(raw); found != nil {
			t.Errorf("%s has the field %s", name, found)
		}
	}
	guardian := doc.Components.Schemas["StationGuardianView"].Value
	for body, valid := range map[string]bool{
		`{"guardian":null}`: true,
		`{"guardian":{"public_alias":"aaaa-2222-aaaa","public_name":null,"days":3,"has_photo":false}}`:                  true,
		`{"guardian":{"public_alias":"aaaa-2222-aaaa","public_name":null,"days":2,"has_photo":false}}`:                  false,
		`{"guardian":null,"reason":"private"}`:                                                                          false,
		`{"guardian":{"public_alias":"aaaa-2222-aaaa","public_name":null,"days":3,"has_photo":false,"account_id":"x"}}`: false,
	} {
		if (visit(t, guardian, body) == nil) != valid {
			t.Errorf("%s: valid %v expected", body, valid)
		}
	}
}

// The contract names every permission of the catalog, and the commands of the
// review need the CSRF token, an idempotency key and a reason (B-BR-COIN-13).
func TestCoinReviewContract(t *testing.T) {
	doc, _ := companyRoutes(t)
	var documented []string
	for _, value := range doc.Components.Schemas["AdminPermission"].Value.Enum {
		documented = append(documented, value.(string))
	}
	for _, permission := range admindomain.Permissions {
		if !slices.Contains(documented, string(permission)) {
			t.Errorf("%s is not in the contract", permission)
		}
	}
	if len(documented) != len(admindomain.Permissions) {
		t.Errorf("%d permissions documented, %d exist", len(documented), len(admindomain.Permissions))
	}
	for _, path := range []string{"/v1/admin/coins/reviews/{id}/photo", "/v1/admin/coins/reviews/{id}/decide", "/v1/admin/coins/accounts/{id}/suspension"} {
		command := doc.Paths.Value(path).Post
		for _, header := range []string{"X-Admin-CSRF", "Idempotency-Key"} {
			if p := command.Parameters.GetByInAndName("header", header); p == nil || !p.Required {
				t.Errorf("%s does not require %s", path, header)
			}
		}
		body := command.RequestBody.Value.Content.Get("application/json").Schema.Value
		if !slices.Contains(body.Required, "reason") || body.AdditionalProperties.Has == nil || *body.AdditionalProperties.Has {
			t.Errorf("%s accepts a body without a reason or with unknown fields", path)
		}
	}
}

func visit(t *testing.T, schema *openapi3.Schema, body string) error {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatal(err)
	}
	return schema.VisitJSON(value)
}

// The own standing is private, takes the session and names nobody else
// (B-BR-COIN-25).
func TestOwnStandingContract(t *testing.T) {
	doc, _ := companyRoutes(t)
	item := doc.Paths.Value("/v1/community/drivers/standing")
	if item == nil || item.Post == nil || len(item.Operations()) != 1 {
		t.Fatal("POST only")
	}
	for _, status := range []int{200, 400, 401, 413, 429, 503} {
		if item.Post.Responses.Status(status) == nil {
			t.Errorf("no %d", status)
		}
	}
	view := doc.Components.Schemas["CommunityOwnStanding"].Value
	const area = `{"place":2,"visits":3,"visits_above":4}`
	for body, valid := range map[string]bool{
		`{"month":"2026-12","city":` + area + `,"state":` + area + `,"brazil":{"place":null,"visits":0,"visits_above":null},"guardian_of":[]}`:                                                               true,
		`{"month":"2026-12","city":` + area + `,"state":` + area + `,"brazil":` + area + `,"guardian_of":[{"station_id":"11111111-1111-4111-8111-111111111111","station_name":"Posto","days":3}]}`:           true,
		`{"month":"2026-12","city":` + area + `,"state":` + area + `,"brazil":{"place":2,"visits":3,"visits_above":4,"public_alias_above":"aaaa-2222-aaaa"},"guardian_of":[]}`:                               false,
		`{"month":"2026-12","city":` + area + `,"state":` + area + `,"brazil":` + area + `,"guardian_of":[{"station_id":"11111111-1111-4111-8111-111111111111","station_name":"Posto","days":3,"rival":1}]}`: false,
	} {
		if (visit(t, view, body) == nil) != valid {
			t.Errorf("%s: valid %v expected", body, valid)
		}
	}
}
