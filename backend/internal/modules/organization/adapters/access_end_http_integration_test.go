//go:build integration

package adapters_test

import (
	"bytes"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
)

// VAL-03: with one session, the next request already meets the change. Who lost
// the role is told the permission and gets no data, also with a page that was
// opened before. Who left reads what a stranger reads and keeps the other company,
// and what that person wrote stays with the company.
func TestAccessEndsOnTheNextRequestOfTheSameSession(t *testing.T) {
	fx := devicesFixture(t)
	grantEmployeeTables(t, fx.legalFixtureState)
	fx.f.GrantMembershipAccessCommands(t)
	fx.f.GrantOffboardingCommands(t)
	grantTeamTables(t, fx.legalFixtureState)
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+pgx.Identifier{fx.f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{53}, 32), Pool: fx.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	second := fx
	second.legalFixtureState = legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	if _, _, err := second.onboarding.Repository.ActivateOrganization(t.Context(), second.scope, second.actor, second.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	org := "/v1/orgs/" + fx.scope.OrgID().String()
	owner, person := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, fx, person, "ADMIN", "ORG", "ACTIVE")
	authored := matrixCall(t, fx, router, person, org+"/employees/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "display_name": "Synthetic Colleague"}, 201, "", "", nil)
	matrixAssign(t, fx, person, "FINANCE", "ORG", "ACTIVE")
	elsewhere := person
	elsewhere.employee, elsewhere.member = teamDriver(t, second.legalFixtureState, person.account)
	matrixAssign(t, second, elsewhere, "FINANCE", "ORG", "ACTIVE")

	list := func(where deviceFixtureState, body map[string]any, want int, code, permission string) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, person, "/v1/orgs/"+where.scope.OrgID().String()+"/employees/list", body, want, code, permission, nil)
	}
	next, _ := list(fx, map[string]any{"limit": 1}, 200, "", "")["next_cursor"].(string)
	if next == "" {
		t.Fatal("the first page has no next one")
	}
	page := map[string]any{"limit": 1, "cursor": next}
	list(fx, page, 200, "", "")

	matrixAssign(t, fx, person, "", "", "NONE")
	list(fx, page, 403, "FORBIDDEN", "idn.employee.read")
	list(fx, map[string]any{"limit": 1}, 403, "FORBIDDEN", "idn.employee.read")
	list(second, map[string]any{"limit": 1}, 200, "", "")

	matrixAssign(t, fx, person, "FINANCE", "ORG", "ACTIVE")
	list(fx, page, 200, "", "")
	ending := org + "/memberships/" + person.member + "/offboarding"
	open := matrixCall(t, fx, router, owner, ending+"/read", map[string]any{}, 200, "", "", nil)
	flags := []any{}
	for _, item := range open["items"].([]any) {
		flags = append(flags, item.(map[string]any)["key"])
	}
	matrixCall(t, fx, router, owner, ending+"/complete", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": open["revision"], "employee_revision": open["employee_revision"],
		"reason": "Synthetic ending", "handover_digest": open["handover_digest"], "flags": flags, "terminate_employee": false}, 200, "", "", nil)
	list(fx, page, 404, "NOT_FOUND", "")
	list(second, map[string]any{"limit": 1}, 200, "", "")
	kept := matrixCall(t, fx, router, owner, org+"/employees/"+authored["employee_id"].(string)+"/read", map[string]any{}, 200, "", "", nil)
	if kept["display_name"] != "Synthetic Colleague" {
		t.Fatal("the record of who left did not stay", kept)
	}
}
