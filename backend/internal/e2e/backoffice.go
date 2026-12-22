package e2e

import (
	"net/http"
	"time"
)

// backoffice gives a Premium benefit and takes it back, both on the record,
// and an employee who only moderates cannot do it.
func backoffice(t T, target *Target) {
	person, owner := NewAccount(t, target, ""), NewAdmin(t, target)
	grants := "/v1/admin/accounts/" + person.ID + "/grants"
	benefit := Body{"tier": "PRO", "days": 30}
	owner.Get("/v1/admin/session").Want(http.StatusOK).Is("owner", true)
	person.premium().Is("state", "NONE", "capabilities", []any{})

	// The page is the only way in: another origin, a missing token or a network
	// outside the fence get nothing, and the last one not even a hint.
	for name, value := range map[string]string{"X-Admin-CSRF": "", "Origin": "https://attacker.example.invalid"} {
		stolen := owner.changeRequest(grants, benefit)
		stolen.Header.Set(name, value)
		owner.Send(stolen).Refused(http.StatusForbidden, "admin.csrf")
	}
	outsider := NewClient(t, target)
	outsider.Header = owner.Header
	outsider.Get("/v1/admin/session").Want(http.StatusNotFound)
	NewClient(t, target).Post("/v1/admin/session", Body{"key": target.Stack.adminKey}).Want(http.StatusNotFound)
	person.premium().Is("state", "NONE", "capabilities", []any{})

	before := time.Now()
	grant := owner.change(grants, benefit).Want(http.StatusCreated).Is("grant.account_id", person.ID, "grant.tier", "PRO", "grant.state", "ACTIVE", "replaced", nil)
	id := grant.Text("grant.id")
	status := person.premium().Is("state", "ACTIVE", "reason", "verified-admin", "tiers.0.source", "admin", "capabilities.0", "cloud.sync")
	if until := when(t, status.Text("valid_until")); until.Before(before.Add(30*24*time.Hour-time.Minute)) || until.After(time.Now().Add(30*24*time.Hour+time.Minute)) {
		t.Errorf("a grant of 30 days ends at %s", until)
	}
	owner.change(grants, benefit).Refused(http.StatusConflict, "entitlement.exists")

	// An employee invited to moderate comments.
	role := owner.change("/v1/admin/team/roles", Body{"name": "Moderação " + NewID(t)[:8], "permissions": []string{"forum.comments"}})
	if role.Status != http.StatusCreated && role.Status != http.StatusOK {
		t.Fatalf("role: %d %s", role.Status, role.Raw)
	}
	invited := owner.change("/v1/admin/team/members", Body{"name": "Pessoa Ensaio", "role_ids": []string{role.Text("id")}}).Want(http.StatusCreated)
	guest := backofficeClient(t, target)
	accepted := guest.Post("/v1/admin/team/accept", Body{"invitation": invited.Text("invitation")}).Want(http.StatusCreated)
	guest.Post("/v1/admin/team/accept", Body{"invitation": invited.Text("invitation")}).Refused(http.StatusUnauthorized, "admin.denied")
	employee := signInAdmin(t, target, accepted.Text("key"))
	employee.Get("/v1/admin/session").Want(http.StatusOK).Is("owner", false, "permissions", []any{"forum.comments"})
	employee.Get("/v1/admin/forum/comments").Want(http.StatusOK)
	employee.Get("/v1/admin/audit").Refused(http.StatusForbidden, "admin.forbidden")
	employee.change("/v1/admin/grants/"+id+"/revoke", nil).Refused(http.StatusForbidden, "admin.forbidden")
	person.premium().Is("state", "ACTIVE")

	owner.change("/v1/admin/grants/"+id+"/revoke", nil).Want(http.StatusOK).Is("state", "REVOKED")
	person.premium().Is("state", "NONE", "capabilities", []any{})
	owner.change("/v1/admin/grants/"+id+"/revoke", nil).Refused(http.StatusConflict, "entitlement.already-revoked")
	owner.Get("/v1/admin/audit?action=admin.grant.create&target_id="+id).Want(http.StatusOK).Is("items.0.reason", changeReason, "items.0.after.account_id", person.ID)
	owner.Get("/v1/admin/audit?action=admin.grant.revoke&target_id="+id).Want(http.StatusOK).Is("items.0.reason", changeReason)

	// A suspended employee loses the session at once.
	owner.change("/v1/admin/team/members/"+invited.Text("member_id")+"/suspend", nil)
	employee.Get("/v1/admin/session").Refused(http.StatusUnauthorized, "admin.denied")
}
