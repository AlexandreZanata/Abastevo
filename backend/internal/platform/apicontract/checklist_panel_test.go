package apicontract

import (
	"encoding/json"
	"slices"
	"testing"
)

// EMP-CHECK-004 (B-BR-EMP-506/507, EDR-328/329): the run queue page carries
// exactly the run read's item and a closed request. The organization context
// keeps a closed hint vocabulary covering the checklist and F8 panels.
func TestChecklistRunQueueAndContentHintContractsAreExact(t *testing.T) {
	doc := loadSpec(t)
	path := doc.Paths.Value("/v1/orgs/{org_id}/checklists/runs/list")
	if path == nil || path.Post == nil || path.Post.RequestBody == nil {
		t.Fatal("missing run queue route")
	}
	if ref := path.Post.RequestBody.Value.Content.Get("application/json").Schema.Ref; ref != "#/components/schemas/EnterpriseChecklistRunListRequest" {
		t.Fatal("run queue request schema", ref)
	}
	if ref := path.Post.Responses.Value("200").Value.Content.Get("application/json").Schema.Ref; ref != "#/components/schemas/EnterpriseChecklistRunPage" {
		t.Fatal("run queue response schema", ref)
	}
	request := doc.Components.Schemas["EnterpriseChecklistRunListRequest"].Value
	for name, v := range map[string]map[string]any{"empty": {}, "limit": {"limit": float64(100)}, "cursor": {"limit": float64(1), "cursor": "sealed"}} {
		if err := request.VisitJSON(v); err != nil {
			t.Fatal("valid queue request refused", name, err)
		}
	}
	for name, v := range map[string]map[string]any{"zero": {"limit": float64(0)}, "large": {"limit": float64(101)}, "empty cursor": {"cursor": ""},
		"outcome filter": {"outcome": "BLOCKING"}, "asset filter": {"asset_id": "7b0e2a54-0000-4000-8000-000000009721"}, "org": {"org_id": "x"}} {
		if request.VisitJSON(v) == nil {
			t.Fatal("invalid queue request admitted", name)
		}
	}
	page := doc.Components.Schemas["EnterpriseChecklistRunPage"]
	if page == nil || page.Value == nil || page.Value.Example == nil {
		t.Fatal("missing run queue page or example")
	}
	if ref := page.Value.Properties["items"].Value.Items.Ref; ref != "#/components/schemas/EnterpriseChecklistRun" || page.Value.Properties["items"].Value.MaxItems == nil || *page.Value.Properties["items"].Value.MaxItems != 100 {
		t.Fatal("run queue items are not the run read's item", ref)
	}
	raw, _ := json.Marshal(page.Value.Example)
	var example map[string]any
	if json.Unmarshal(raw, &example) != nil || page.Value.VisitJSON(example) != nil {
		t.Fatal("invalid run queue example")
	}
	for _, field := range []string{"note", "reason", "author_membership_id", "photo", "unit_id"} {
		v := map[string]any{}
		_ = json.Unmarshal(raw, &v)
		v["items"].([]any)[0].(map[string]any)[field] = "synthetic"
		if page.Value.VisitJSON(v) == nil {
			t.Fatal("run queue item admitted", field)
		}
		v = map[string]any{}
		_ = json.Unmarshal(raw, &v)
		v[field] = "synthetic"
		if page.Value.VisitJSON(v) == nil {
			t.Fatal("run queue page admitted", field)
		}
	}
	prepare := doc.Components.Schemas["EnterpriseAccountContextView"].Value.Properties["fiscal_document_preparation"].Value
	if prepare.VisitJSON(true) != nil || prepare.VisitJSON(false) == nil || prepare.VisitJSON("true") == nil {
		t.Fatal("unexpected preparation hint")
	}
	hints := doc.Components.Schemas["EnterpriseAccountContextView"].Value.Properties["permissions"].Value
	var enum []string
	for _, v := range hints.Items.Value.Enum {
		enum = append(enum, v.(string))
	}
	slices.Sort(enum)
	want := []string{
		"agree.agreement.manage",
		"agree.authorization.issue",
		"audit.event.read",
		"auth.delegation.manage",
		"auth.role.assign",
		"back.support.approve",
		"budg.budget.manage",
		"check.incident.manage",
		"check.template.manage",
		"data.key.manage",
		"data.usage.read",
		"doc.document.view_content",
		"exp.expense.read",
		"exp.expense.record",
		"exp.expense.review",
		"fin.payment.record",
		"fin.period.close",
		"fin.period.reopen",
		"find.finding.read",
		"find.finding.resolve",
		"fiscal.document.approve",
		"fiscal.document.export",
		"fiscal.document.read",
		"fiscal.ledger.manage",
		"fiscal.ledger.read",
		"fleet.asset.assign",
		"fleet.asset.manage",
		"fleet.asset.read",
		"fleet.reservation.manage",
		"fleet.supplier.manage",
		"fuel.fueling.read",
		"fuel.fueling.review",
		"gps.geofence.manage",
		"gps.location.read_live",
		"gps.track.read",
		"idn.employee.manage",
		"idn.employee.read",
		"idn.invitation.manage",
		"idn.membership.manage",
		"import.batch.run",
		"integ.connection.manage",
		"kpi.dashboard.read",
		"maint.plan.manage",
		"maint.workorder.manage",
		"maint.workorder.review",
		"meter.reading.correct",
		"org.group.manage",
		"org.legal_entity.manage",
		"org.lifecycle.manage",
		"org.ownership.transfer",
		"org.settings.manage",
		"org.settings.read",
		"org.structure.manage",
		"route.plan.manage",
		"rpt.export.run",
		"stock.movement.record",
		"stock.tank.manage",
		"subs.plan.manage",
		"subs.plan.read",
		"trip.mission.manage",
		"trip.trip.close_for_other",
		"trip.trip.read",
		"trip.trip.review",
	}
	if !slices.Equal(enum, want) || hints.MaxItems == nil || *hints.MaxItems != uint64(len(want)) || !hints.UniqueItems {
		t.Fatal("context hint vocabulary", enum)
	}
}
