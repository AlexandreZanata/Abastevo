package http

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

type draftPreview app.DPSPreviewInput

func (draftPreview) MaxRequestBytes() int64      { return client.MaxBody }
func (draftPreview) Credentials() orgapi.Session { return orgapi.Session{} }

// Empty strings explicitly omit the optional XML elements. Null and
// case-folded substitutes must never be coerced into defaults.
func (v *draftPreview) UnmarshalJSON(raw []byte) error {
	var in app.DPSPreviewInput
	if len(raw) > client.MaxBody || !utf8.Valid(raw) || httpapi.DecodeJSON(raw, &in) != nil {
		return orgapi.Malformed
	}
	keys := [...]string{
		"draft_id", "sale_id", "legal_entity_id", "entity_revision", "establishment_id", "establishment_revision",
		"competence", "regime", "provider_city", "service_city", "issue_city", "service_code", "profile", "issued_at",
		"series", "number", "provider_im", "municipal_code", "description", "simples_basis_points", "buyer_cnpj", "buyer_name",
		"buyer_city", "buyer_postal_code", "buyer_street", "buyer_number", "buyer_district", "nbs", "operation", "cst", "classification",
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != len(keys) {
		return orgapi.Malformed
	}
	for _, k := range keys {
		if fields[k] == nil || bytes.Equal(fields[k], []byte("null")) {
			return orgapi.Malformed
		}
	}
	*v = draftPreview(in)
	return nil
}
