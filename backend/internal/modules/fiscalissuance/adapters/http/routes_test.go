package http

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestPostingOptionalFields(t *testing.T) {
	const base = `{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000005203","kind":"EXPENSE","amount_centavos":200`
	var v posting
	if err := httpapi.DecodeJSON([]byte(base+"}"), &v); err != nil || !v.Input.Valid() {
		t.Fatal("valid expense rejected")
	}
	for _, injected := range []string{
		`"origin":"unknown"`, `"quantity_milli":null`, `"original_id":""`,
		`"sku":""`, `"unit":""`, `"amount_centavos":200`, `"expected_revision":null`,
	} {
		var input posting
		if err := httpapi.DecodeJSON([]byte(base+","+injected+"}"), &input); err == nil {
			t.Errorf("ambiguous fields accepted: %s", injected)
		}
	}
}
