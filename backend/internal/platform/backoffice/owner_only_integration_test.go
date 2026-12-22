//go:build integration

package backoffice

import (
	"context"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	pautaadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters/http"
	usageadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters"
	usagehttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters/http"
	usageapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
)

// BO-01, BO-04: the owner report and the affiliate ledger show money and the
// state of the service. No role opens them, not even one with every permission,
// and the first screen keeps its own route and answer.
func TestOwnerReportAndAffiliatesRefuseEveryRole(t *testing.T) {
	p := newPanel(t, nil)
	p.router.Group(func(r chi.Router) {
		r.Use(p.suite.Admin.AdminMiddleware()...)
		pautaadmin.Admin{Guard: p.suite.Admin}.RegisterRoutes(r)
		r.Get(usagehttp.OwnerOverviewPath, usagehttp.Overview(usageapp.Dashboard{
			Store: usageadapters.Store{Pool: p.suite.Pool}, Now: time.Now, Schema: func(context.Context) bool { return true },
		}))
	})
	const affiliates = "/v1/admin/pauta/affiliates"
	every := make([]string, 0, len(admindomain.Permissions))
	for _, permission := range admindomain.Permissions {
		every = append(every, string(permission))
	}
	change := map[string]any{
		"code": "SAMPLE-1", "partner_id": "20000000-0000-4000-8000-000000000001", "bps": 750,
		"active": true, "revision": 0, "reason": "synthetic reason",
	}
	employee := p.employee("Everything", "", every...)
	for _, who := range []struct {
		person person
		status int
		code   string
	}{{employee, 403, "admin.forbidden"}, {person{}, 401, "admin.denied"}} {
		p.refused(who.person, "GET", usagehttp.OwnerOverviewPath+"?days=7", nil, who.status, who.code)
		p.refused(who.person, "GET", affiliates, nil, who.status, who.code)
		p.refused(who.person, "POST", affiliates, change, who.status, who.code)
	}
	if work := p.call(employee, "GET", "/v1/admin/overview", nil, 200); work["items"] == nil || work["accounts_total"] != nil {
		t.Fatalf("first screen answers %v", work)
	}

	report := p.call(p.owner, "GET", usagehttp.OwnerOverviewPath+"?days=7", nil, 200)
	if report["accounts_total"] == nil || report["health"] == nil || report["items"] != nil {
		t.Fatalf("owner report answers %v", report)
	}
	if page := p.call(p.owner, "GET", affiliates, nil, 200); page["enabled"] != false {
		t.Fatalf("affiliates answer %v", page)
	}
	p.refused(p.owner, "POST", affiliates, change, 404, "admin.not-found")
	if n := p.scan(`SELECT count(*)::text FROM pauta_affiliates`); n != "0" {
		t.Fatalf("%s partners while the program is off", n)
	}
}
