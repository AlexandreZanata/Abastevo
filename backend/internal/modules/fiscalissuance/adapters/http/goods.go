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

type goodsPreview app.GoodsPreviewRequest

func (goodsPreview) Credentials() orgapi.Session { return orgapi.Session{} }
func (goodsPreview) MaxRequestBytes() int64      { return client.MaxBody }
func (v *goodsPreview) UnmarshalJSON(raw []byte) error {
	var input app.GoodsPreviewRequest
	if len(raw) > client.MaxBody || !utf8.Valid(raw) || httpapi.DecodeJSON(raw, &input) != nil {
		return orgapi.Malformed
	}
	keys := [...]string{
		"draft_id", "sale_id", "legal_entity_id", "entity_revision",
		"establishment_id", "establishment_revision", "product_revision", "sku",
		"model", "scenario", "issued_at", "series",
		"number", "numeric_code", "issuer_ie", "issuer_postal_code",
		"issuer_street", "issuer_number", "issuer_district", "buyer_cnpj",
		"buyer_postal_code", "buyer_street", "buyer_number", "buyer_district",
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return orgapi.Malformed
	}
	if rows, ok := obj["document_items"]; ok {
		var items []json.RawMessage
		if json.Unmarshal(rows, &items) != nil || len(items) == 0 {
			return orgapi.Malformed
		}
		for _, item := range items {
			if checkFields(item, false, "sale_id", "sku", "product_revision") != nil {
				return orgapi.Malformed
			}
		}
		delete(obj, "document_items")
	}
	if flag, ok := obj["include_qr_preview"]; ok {
		if bytes.Equal(flag, []byte("null")) {
			return orgapi.Malformed
		}
		delete(obj, "include_qr_preview")
	}
	if document, ok := obj["consumer_document"]; ok {
		// Present means identified. An anonymous sale omits the key.
		if bytes.Equal(document, []byte("null")) || input.ConsumerDocument == "" {
			return orgapi.Malformed
		}
		delete(obj, "consumer_document")
	}
	if len(obj) != len(keys) {
		return orgapi.Malformed
	}
	for _, k := range keys {
		if obj[k] == nil || bytes.Equal(obj[k], []byte("null")) {
			return orgapi.Malformed
		}
	}
	*v = goodsPreview(input)
	return nil
}
