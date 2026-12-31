//go:build integration

package backoffice

import (
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	staffpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/adapters"
	staffhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/adapters/http"
	staffapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/staff/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// mountBadges serves the staff routes as the API composes them.
func (p *panel) mountBadges() {
	handler := staffhttp.AdminHandler{Admin: p.suite.Admin, Service: &staffapp.Service{
		Store: staffpg.NewStore(p.suite.Pool), Runner: p.suite.Admin.Service.Store, Clock: time.Now, NewID: jobs.NewUUIDv4,
	}}
	p.router.Group(func(r chi.Router) {
		r.Use(p.suite.Admin.AdminMiddleware()...)
		handler.RegisterRoutes(r)
	})
}

// B-BR-STF-07: whoever opens an account sees the badges it holds, with the state
// of now, so one that was given long ago can still be revoked.
func TestBadges_STF07_AccountListsWhatItHolds(t *testing.T) {
	p := newPanel(t, nil)
	p.mountBadges()
	const holder, other = "5b000000-0000-4000-8000-000000000001", "5b000000-0000-4000-8000-000000000002"
	path := func(account string) string { return "/v1/admin/accounts/" + account + "/roles" }
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'aaaa-1111-aaaa','active'),($2,'bbbb-2222-bbbb','active')`, holder, other)
	const reason = "synthetic badge reason"
	current := p.call(p.owner, "POST", path(holder), map[string]any{"role": "support_agent", "reason": reason}, 201)["id"].(string)
	revoked := p.call(p.owner, "POST", path(holder), map[string]any{"role": "station_reviewer", "reason": reason}, 201)["id"].(string)
	p.call(p.owner, "POST", "/v1/admin/role-assignments/"+revoked+"/revoke", map[string]any{"reason": reason}, 200)
	lapsed := "5b000000-0000-4000-8000-000000000003"
	// Newer than the one still held, and ACTIVE in the table too.
	p.exec(`INSERT INTO staff_assignments(id,account_id,role,state,start_at,end_at,reason,created_at)
		VALUES($1,$2,'project_creator','ACTIVE',now()-interval '3 hours',now()-interval '1 minute',$3,now()+interval '1 minute')`, lapsed, holder, reason)

	reader := p.employee("Leitura", "", "accounts.read")
	list := func(account string) (out []map[string]any) {
		t.Helper()
		items, ok := p.call(reader, "GET", path(account), nil, 200)["items"].([]any)
		if !ok {
			t.Fatalf("%s has no list", account)
		}
		for _, item := range items {
			out = append(out, item.(map[string]any))
		}
		return out
	}
	want := []struct {
		id, role, label, state string
		ended, revoked         bool
	}{
		{current, "support_agent", "Suporte", "ACTIVE", false, false},
		{lapsed, "project_creator", "Criador do projeto", "EXPIRED", true, false},
		{revoked, "station_reviewer", "Revisão de postos", "REVOKED", false, true},
	}
	got := list(holder)
	if len(got) != len(want) {
		t.Fatalf("list %v", got)
	}
	for i, w := range want {
		g := got[i]
		if len(g) != 7 || g["id"] != w.id || g["role"] != w.role || g["label"] != w.label || g["state"] != w.state || g["start_at"] == nil ||
			(g["end_at"] != nil) != w.ended || (g["revoked_at"] != nil) != w.revoked {
			t.Errorf("item %d: %v, want %+v", i, g, w)
		}
	}
	if got := list(other); len(got) != 0 {
		t.Errorf("an account without badges lists %v", got)
	}

	// A badge that is still held is never pushed out by the history.
	p.exec(`INSERT INTO staff_assignments(id,account_id,role,state,start_at,reason,created_at,revoked_at,revoke_reason)
		SELECT gen_random_uuid(),$1,'community_moderator','REVOKED',now(),$2,now()+n*interval '1 minute',now(),$2 FROM generate_series(1,120) n`, holder, reason)
	if got := list(holder); len(got) != 100 || got[0]["id"] != current {
		t.Errorf("%d items, first %v", len(got), got[0])
	}

	stranger := p.employee("Indicadores", "", "usage.read", "accounts.badges")
	p.refused(stranger, "GET", path(holder), nil, 403, "admin.forbidden")
	p.refused(person{}, "GET", path(holder), nil, 401, "admin.denied")
	p.refused(reader, "GET", path("not-a-uuid"), nil, 400, "staff.invalid")
	p.refused(reader, "POST", path(holder), map[string]any{"role": "support_agent", "reason": reason}, 403, "admin.forbidden")
}
