//go:build integration

package backoffice

import (
	"testing"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// B-BR-MODULE-01, B-BR-MODULE-06: only the owner sees the health of the modules,
// each one with the name that a person knows.
func TestModuleHealthIsForTheOwner(t *testing.T) {
	p := newPanel(t, nil)
	const path = "/v1/admin/module-health"
	every := make([]string, 0, len(admindomain.Permissions))
	for _, permission := range admindomain.Permissions {
		every = append(every, string(permission))
	}
	p.refused(p.employee("Everything", "", every...), "GET", path, nil, 403, "admin.forbidden")
	p.refused(person{}, "GET", path, nil, 401, "admin.denied")

	empty := p.call(p.owner, "GET", path, nil, 200)
	if empty["looked_at"] != nil || len(empty["incidents"].([]any)) != 0 {
		t.Fatalf("before the first look the page answers %v", empty)
	}
	p.exec(`INSERT INTO module_signals VALUES ('forum','http',true,'BROKEN',1,0,now(),'BROKEN','answered=3 failed=3 slow=0 refused=0')`)
	p.exec(`INSERT INTO module_incidents VALUES (gen_random_uuid(),'forum','http','BROKEN','answered=3 failed=3 slow=0 refused=0','abc',now(),NULL)`)
	view := p.call(p.owner, "GET", path, nil, 200)
	incident := view["incidents"].([]any)[0].(map[string]any)
	if view["looked_at"] == nil || incident["label"] != "Fórum" || incident["closed_at"] != nil {
		t.Fatalf("the page answers %v", incident)
	}
	for _, module := range view["modules"].([]any) {
		if module := module.(map[string]any); module["module"] == "forum" && module["level"] == "BROKEN" && module["declared"] == true {
			return
		}
	}
	t.Fatal("the broken module is not on the page")
}
