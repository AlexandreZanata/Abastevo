//go:build integration

package backoffice

import (
	"net/http"
	"testing"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

// B-BR-HEALTH-10: the owner and who has sources.read see how every source is. The audit
// permission, even with all the others, does not open the list.
func TestTheListOfSourcesOpensOnlyWithItsPermission(t *testing.T) {
	const path = "/v1/admin/sources"
	p := newPanel(t, nil)
	if _, err := p.f.Admin.Exec(t.Context(), `INSERT INTO source_checks (source, checked_on, state, reason, since, edition, edition_on, detail, answer, failure, failed_days, checked_at)
		VALUES ('anp-survey', '2026-12-24', 'HEALTHY', '', '2026-12-01', '', '2026-12-12', '', 'ok', '', 0, '2026-12-24T11:00:00Z'),
		       ('anp-survey', '2026-12-25', 'HELD', 'price-jump', '2026-12-25', '', '2026-12-12', '2026-12-13 price-jump', 'ok', '', 0, '2026-12-25T11:00:00Z'),
		       ('ibge-cities', '2026-12-25', 'HEALTHY', '', '2026-12-01', '', NULL, '', 'failed', 'timeout', 2, '2026-12-25T11:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	var others []string
	for _, permission := range admindomain.Permissions {
		if permission != "sources.read" {
			others = append(others, string(permission))
		}
	}
	p.refused(p.employee("Auditoria", "", "audit.read"), http.MethodGet, path, nil, 403, "admin.forbidden")
	p.refused(p.employee("Todas as outras", "", others...), http.MethodGet, path, nil, 403, "admin.forbidden")
	p.refused(person{}, http.MethodGet, path, nil, 401, "admin.denied")

	for name, who := range map[string]person{"owner": p.owner, "administrator": p.employee("Administração", "", "sources.read")} {
		items, _ := p.call(who, http.MethodGet, path, nil, 200)["items"].([]any)
		if len(items) != len(sourcehealth.Sources()) {
			t.Fatalf("%s sees %d sources, want %d", name, len(items), len(sourcehealth.Sources()))
		}
		seen := map[string]map[string]any{}
		for i, item := range items {
			one := item.(map[string]any)
			seen[one["source"].(string)] = one
			if one["source"] != sourcehealth.Sources()[i].ID {
				t.Errorf("%s: place %d has %v", name, i, one["source"])
			}
		}
		for source, want := range map[string]map[string]any{
			"anp-survey":  {"state": "HELD", "reason": "price-jump", "since": "2026-12-25", "data_on": "2026-12-12", "failed_days": 0.0, "hand_made": false, "checked_at": "2026-12-25T11:00:00Z"},
			"ibge-cities": {"state": "HEALTHY", "reason": "", "since": "2026-12-01", "data_on": nil, "failed_days": 2.0, "hand_made": false, "checked_at": "2026-12-25T11:00:00Z"},
			"road-tolls":  {"state": nil, "reason": "", "since": nil, "data_on": nil, "failed_days": 0.0, "hand_made": true, "checked_at": nil},
		} {
			if len(seen[source]) != len(want)+1 {
				t.Errorf("%s: %s has other fields: %v", name, source, seen[source])
			}
			for field, value := range want {
				if got, ok := seen[source][field]; !ok || got != value {
					t.Errorf("%s: %s.%s = %v, want %v", name, source, field, got, value)
				}
			}
		}
	}
	// The list only reads: no other method exists.
	if w := p.send(p.owner, http.MethodPost, path, map[string]any{}); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST answers %d", w.Code)
	}
}

// B-BR-BO-101: the first screen counts what the alert would tell, a held survey
// included, for who may open the list.
func TestOverviewCountsTheSourcesThatNeedAPerson(t *testing.T) {
	p := newPanel(t, nil)
	reader := p.employee("Administração", "", "sources.read")
	auditor := p.employee("Auditoria", "", "audit.read")
	count := func(who person) any {
		for _, item := range p.call(who, http.MethodGet, "/v1/admin/overview", nil, 200)["items"].([]any) {
			if item := item.(map[string]any); item["area"] == "sources" {
				return item["count"]
			}
		}
		return nil
	}
	if got := count(p.owner); got != 0.0 {
		t.Fatalf("no check was made and the count is %v", got)
	}
	p.exec(`INSERT INTO source_checks (source, checked_on, state, reason, since, edition, edition_on, detail, answer, failure, failed_days, checked_at)
		SELECT source, day::date, state, reason, day::date, '', NULL, '', 'ok', '', 0, day::timestamptz + interval '11 hours'
		FROM (VALUES ('anp-survey', '2026-12-24', 'HEALTHY', ''), ('anp-survey', '2026-12-25', 'HELD', 'price-jump'),
		             ('anp-registry', '2026-12-25', 'HEALTHY', ''), ('fuel-quality', '2026-12-25', 'HEALTHY', 'import-off'),
		             ('road-tolls', '2026-12-25', 'LATE', 'older-than-limit'), ('anp-fines', '2026-12-25', 'LATE', 'import-off'),
		             ('anp-enforcement', '2026-12-25', 'OFF', 'switched-off'),
		             ('left-the-catalogue', '2026-12-25', 'LATE', 'older-than-limit')) v(source, day, state, reason)`)
	for name, who := range map[string]person{"owner": p.owner, "administrator": reader} {
		if got := count(who); got != 2.0 {
			t.Errorf("%s sees %v, want the held survey and the late table", name, got)
		}
	}
	if got := count(auditor); got != nil {
		t.Errorf("a person who cannot open the list sees %v", got)
	}
}
