package apicontract

import (
	"strings"
	"testing"
)

// B-BR-EMP-870. The record type is fixed by the route. No caller-supplied
// author, URL or company identifier can become a selector.
func TestOwnReturnsClosedPrivateContract(t *testing.T) {
	doc := loadSpec(t)
	for _, source := range []string{"expenses", "fuelings", "trips"} {
		item := doc.Paths.Value("/v1/orgs/{org_id}/" + source + "/mine/returns/list")
		if item == nil || item.Post == nil {
			t.Fatal("missing returns route", source)
		}
		op := item.Post
		if op.RequestBody.Value.Content.Get("application/json").Schema.Ref != "#/components/schemas/EnterpriseOwnReturnsRequest" ||
			op.Responses.Value("200").Value.Content.Get("application/json").Schema.Ref != "#/components/schemas/EnterpriseOwnReturnsPage" {
			t.Fatal("returns schema changed", source)
		}
	}
	id := "7b0e2a54-0000-4000-8000-000000000001"
	request := doc.Components.Schemas["EnterpriseOwnReturnsRequest"].Value
	for _, body := range []map[string]any{{}, {"limit": 20, "notice_id": id}, {"limit": 100, "cursor": "opaque_ABC-123"}} {
		if err := request.VisitJSON(body); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []map[string]any{{"record_id": id}, {"membership_id": id}, {"org_id": id}, {"link": "/open"}, {"notice_id": id, "cursor": "abc"}, {"notice_id": "bad"}, {"limit": 0}, {"cursor": "a/b"}, {"cursor": ""}} {
		if request.VisitJSON(bad) == nil {
			t.Fatal("unexpected selector accepted")
		}
	}
	page := doc.Components.Schemas["EnterpriseOwnReturnsPage"].Value
	record := map[string]any{"record_id": id, "reason": strings.Repeat("ã", 280), "returned_at": "2026-01-01T00:00:00Z"}
	result := map[string]any{"items": []any{record}, "next_cursor": "", "data_mode": "PILOT"}
	if err := page.VisitJSON(result); err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]any{"author": id, "reviewer": id, "reason": strings.Repeat("ã", 281), "link_path": "/open"} {
		before, present := record[field]
		record[field] = value
		if page.VisitJSON(result) == nil {
			t.Fatal("invalid private projection allowed", field)
		}
		if present {
			record[field] = before
		} else {
			delete(record, field)
		}
	}
}
