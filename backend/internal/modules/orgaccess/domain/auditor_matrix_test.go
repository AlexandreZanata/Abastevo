package domain_test

import (
	"slices"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// B-BR-EMP-865, EDR-455: AUDITOR reads the audit trail and nothing else of the
// company. org.ownership.respond is no company reading: every role holds it so
// a person can answer a transfer addressed to them (EDR-048). The literal is
// independent of the catalog source.
func TestAuditorHoldsOnlyTheAuditTrail(t *testing.T) {
	documented := []d.Permission{"audit.event.read", "org.ownership.respond"}
	catalog := d.SystemCatalog()
	if roles, permissions := catalog.Versions(); roles != "org-roles-v1" || permissions != "org-permissions-v10" {
		t.Fatal("catalog version changed: revisit the auditor column", roles, permissions)
	}
	rules, err := catalog.Rules(d.Auditor)
	if err != nil {
		t.Fatal(err)
	}
	var held []d.Permission
	for _, rule := range rules {
		held = append(held, rule.Permission())
		if rule.Coverage() != d.AssignedScope {
			t.Fatal("auditor rule is not organization/unit-scoped", rule.Permission())
		}
		want := []d.Requirement{d.ActiveMembership, d.LiveScopedAssignment, d.OrganizationAndPlan, d.RecordRules}
		got := rule.Requirements()
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatal("auditor rule restrictions drifted", rule.Permission(), got)
		}
	}
	if !slices.Equal(held, documented) {
		t.Fatal("auditor permissions differ from the documented column", held)
	}
	// Every other key, reads included, is denied.
	for _, key := range catalog.Permissions() {
		rule, err := catalog.Lookup(d.Auditor, key)
		if err != nil {
			t.Fatal(err)
		}
		if (rule.Coverage() != d.Denied) != slices.Contains(documented, key) {
			t.Fatal("auditor coverage outside the documented column", key)
		}
	}
	for _, role := range catalog.Roles() {
		if rule, _ := catalog.Lookup(role.Key, "org.ownership.respond"); rule.Coverage() != d.AssignedScope {
			t.Fatal("the personal answer to a transfer is no longer common to every role", role.Key)
		}
	}
}
