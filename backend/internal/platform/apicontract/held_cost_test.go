package apicontract

import (
	"encoding/json"
	"testing"
)

// B-BR-EMP-637: each held cost queue binds its own review permission with
// exact closed shapes.
func TestHeldCostContractShapesAndGuards(t *testing.T) {
	doc := loadSpec(t)
	for queue, permission := range map[string]string{"fuelings": "fuel.fueling.review", "expenses": "exp.expense.review"} {
		for suffix, want := range map[string]struct {
			write           bool
			request, result string
		}{
			"/list":                     {false, "EnterpriseMeterReviewListRequest", "EnterpriseHeldCostPage"},
			"/{review_item_id}/read":    {false, "EnterpriseMeterReadRequest", "EnterpriseHeldCostView"},
			"/{review_item_id}/resolve": {true, "EnterpriseMeterReviewResolveRequest", "EnterpriseMeterReviewResolveResult"},
		} {
			path := "/v1/orgs/{org_id}/sync/reviews/" + queue + suffix
			item := doc.Paths.Value(path)
			if item == nil || item.Post == nil {
				t.Fatal("held cost route missing", path)
			}
			raw, _ := json.Marshal(item.Post.Extensions["x-abastevo-organization"])
			var rule struct {
				Permission      string `json:"permission"`
				Write           bool   `json:"write"`
				Fresh           bool   `json:"fresh"`
				RequireRevision bool   `json:"require_revision"`
				CompanyOnly     bool   `json:"company_only"`
				Success         int    `json:"success"`
			}
			if json.Unmarshal(raw, &rule) != nil || rule.Permission != permission || rule.Write != want.write || rule.Fresh != want.write || rule.RequireRevision != want.write || !rule.CompanyOnly || rule.Success != 200 {
				t.Fatal("held cost route guard drift", path, string(raw))
			}
			request := item.Post.RequestBody.Value.Content.Get("application/json")
			response := item.Post.Responses.Value("200").Value.Content.Get("application/json")
			if request.Schema.Ref != "#/components/schemas/"+want.request || response.Schema.Ref != "#/components/schemas/"+want.result {
				t.Fatal("held cost route schema drift", path)
			}
			for name, c := range map[string]struct {
				schema  string
				example any
			}{"request": {want.request, request.Example}, "response": {want.result, response.Example}} {
				raw, _ := json.Marshal(c.example)
				var value map[string]any
				if json.Unmarshal(raw, &value) != nil {
					t.Fatal("held cost example missing", path, name)
				}
				if err := doc.Components.Schemas[c.schema].Value.VisitJSON(value); err != nil {
					t.Fatal("invalid held cost example", path, name, err)
				}
				value["reviewer_override"] = "synthetic"
				if doc.Components.Schemas[c.schema].Value.VisitJSON(value) == nil {
					t.Fatal("open held cost shape", path, name)
				}
			}
		}
	}
	read := doc.Paths.Value("/v1/orgs/{org_id}/sync/reviews/fuelings/{review_item_id}/read").Post.Responses.Value("200").Value.Content.Get("application/json")
	raw, _ := json.Marshal(read.Example)
	view := doc.Components.Schemas["EnterpriseHeldCostView"].Value
	for name, change := range map[string]func(map[string]any){
		"another owner":       func(v map[string]any) { v["operation_type"] = "trip.start" },
		"unknown code":        func(v map[string]any) { v["code"] = "ASSET_BUSY" },
		"third revision":      func(v map[string]any) { v["revision"] = float64(3) },
		"cost without amount": func(v map[string]any) { delete(v["cost"].(map[string]any), "paid_centavos") },
		"numeric amount":      func(v map[string]any) { v["cost"].(map[string]any)["paid_centavos"] = float64(29520) },
		"author account":      func(v map[string]any) { v["author"].(map[string]any)["account_id"] = "x" },
		"open block":          func(v map[string]any) { v["blocked_reason"] = "SOMETHING" },
	} {
		var value map[string]any
		_ = json.Unmarshal(raw, &value)
		change(value)
		if view.VisitJSON(value) == nil {
			t.Fatal("held cost view admitted", name)
		}
	}
}
