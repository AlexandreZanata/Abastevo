package apicontract

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// Every hint the server can return must be declared: the composed PostGIS
// walk checks one member, and a new permission is easy to forget here.
func TestAccountContextContractDeclaresEveryPermissionHint(t *testing.T) {
	document, _ := companyRoutes(t)
	view := document.Components.Schemas["EnterpriseAccountContextView"].Value.Properties["permissions"].Value
	const org, member = "7b0e2a54-0000-4000-8000-000000000001", "7b0e2a54-0000-4000-8000-000000000601"
	id, err := kernel.ParseOrgID(org)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for _, role := range domain.SystemCatalog().Roles() {
		for scopeType, target := range map[domain.ScopeType]string{domain.OrgScope: org, domain.SelfScope: member} {
			assignment, err := domain.RehydrateAssignment(scope, domain.AssignmentSnapshot{OrgID: id, ID: "7b0e2a54-0000-4000-8000-000000000701",
				MembershipID: member, AssignedBy: member, Role: role.Key, Scope: scopeType, TargetID: target, ValidFrom: now.Add(-time.Hour), Revision: 1, Reason: "synthetic contract"})
			if err != nil {
				continue
			}
			hints, _, err := domain.ContextHints(scope, member, []domain.Assignment{assignment}, now, true)
			if err != nil {
				t.Fatal(role.Key, err)
			}
			for _, hint := range hints {
				seen[string(hint)] = true
				if !slices.Contains(view.Items.Value.Enum, any(string(hint))) {
					t.Errorf("%s can receive undeclared permission %s", role.Key, hint)
				}
			}
		}
	}
	if len(seen) < 40 || view.MaxItems == nil || int(*view.MaxItems) != len(view.Items.Value.Enum) {
		t.Fatal("incomplete permission contract", len(seen), view.MaxItems, len(view.Items.Value.Enum))
	}
}

// B-BR-EMP-701: the partial permissions have their own declared list.
func TestAccountContextContractDeclaresEveryPartialPermission(t *testing.T) {
	document, _ := companyRoutes(t)
	schema := document.Components.Schemas["EnterpriseAccountContextView"].Value
	view := schema.Properties["scoped_permissions"].Value
	const org, member, unit = "7b0e2a54-0000-4000-8000-000000000001", "7b0e2a54-0000-4000-8000-000000000601", "7b0e2a54-0000-4000-8000-000000000801"
	id, err := kernel.ParseOrgID(org)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for _, role := range domain.SystemCatalog().Roles() {
		assignment, err := domain.RehydrateAssignment(scope, domain.AssignmentSnapshot{OrgID: id, ID: "7b0e2a54-0000-4000-8000-000000000701",
			MembershipID: member, AssignedBy: member, Role: role.Key, Scope: domain.UnitScope, TargetID: unit, ValidFrom: now.Add(-time.Hour), Revision: 1, Reason: "synthetic contract"})
		if err != nil {
			continue
		}
		hints, err := domain.ScopedHints(scope, member, []domain.Assignment{assignment}, now, true)
		if err != nil {
			t.Fatal(role.Key, err)
		}
		for _, hint := range hints {
			seen[string(hint)] = true
			if !slices.Contains(view.Items.Value.Enum, any(string(hint))) {
				t.Errorf("%s can receive undeclared partial permission %s", role.Key, hint)
			}
		}
	}
	if !slices.Contains(schema.Required, "scoped_permissions") || len(seen) != len(view.Items.Value.Enum) || view.MaxItems == nil || int(*view.MaxItems) != len(seen) {
		t.Fatal("incomplete partial permission contract", len(seen), view.MaxItems, len(view.Items.Value.Enum))
	}
}

func TestAccountContextContractsRequireOwnAccountEntry(t *testing.T) {
	document, router := companyRoutes(t)
	if e := ValidateOrganizationRoutes(router, document); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"EnterpriseAccountContextListRequest", "EnterpriseAccountContextReadRequest", "EnterpriseAccountContext", "EnterpriseAccountContextListResult", "EnterpriseAccountContextGrant", "EnterpriseAccountContextView"} {
		schema := document.Components.Schemas[name].Value
		if e := schema.VisitJSON(enterpriseContractObject(t, schema.Example)); e != nil {
			t.Fatal(name, e)
		}
	}
	for _, name := range []string{"EnterpriseAccountContextListRequest", "EnterpriseAccountContextReadRequest"} {
		schema := document.Components.Schemas[name].Value
		for _, field := range []string{"account_id", "family_id", "access_token", "session_id", "roles", "permission"} {
			body := enterpriseContractObject(t, schema.Example)
			body[field] = "synthetic"
			if schema.VisitJSON(body) == nil {
				t.Fatal("caller authority accepted", name, field)
			}
		}
	}
	for _, action := range []string{"list", "read"} {
		path := "/v1/org-access/contexts/" + action
		t.Run(action+"/unguarded", func(t *testing.T) {
			d, r := companyRoutes(t)
			r.Post(path, func(http.ResponseWriter, *http.Request) {})
			if ValidateOrganizationRoutes(r, d) == nil {
				t.Fatal("unguarded current contexts")
			}
		})
		t.Run(action+"/binding", func(t *testing.T) {
			d, r := companyRoutes(t)
			d.Paths.Value(path).Post.Extensions["x-abastevo-account-context"] = map[string]any{"action": action, "cookie": true, "csrf": true, "success": 200}
			if ValidateOrganizationRoutes(r, d) == nil {
				t.Fatal("missing account binding")
			}
		})
		t.Run(action+"/alternate", func(t *testing.T) {
			d, r := companyRoutes(t)
			d.Paths.Value(path).Post.Extensions["x-abastevo-personal-invitation"] = map[string]any{}
			if ValidateOrganizationRoutes(r, d) == nil {
				t.Fatal("alternate authority metadata")
			}
		})
	}
}
