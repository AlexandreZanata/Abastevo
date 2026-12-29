package http

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestReviewExactFields(t *testing.T) {
	const prefix = `{"draft_id":"7b0e2a54-0000-4000-8000-000000002301","service_city":"5107925","provider_city":"5107925","regime":"UNKNOWN","competence":"2028-02-29",`
	const code = `"service_code":"010101"`
	const body = prefix + code + "}"
	var in draftReview
	if httpapi.DecodeJSON([]byte(body), &in) != nil || !in.Valid() || in.ServiceCode != "010101" {
		t.Fatal("invalid service representation")
	}
	for i, b := range []string{
		"{}", "null", prefix + `"service_code":null}`, prefix + `"service_code":10101}`,
		prefix + code + `,"\u0073ervice_code":"010101"}`, prefix + code + `,"amount_centavos":1}`,
		strings.Replace(body, "regime", "Regime", 1), strings.Replace(body, "5107925", "", 1),
		strings.Replace(body, code, strings.Repeat(" ", client.MaxBody)+code, 1),
		body + body,
	} {
		if httpapi.DecodeJSON([]byte(b), new(draftReview)) == nil {
			t.Errorf("accepted malformed review %d", i)
		}
	}
}
