package http

import (
	"encoding/json"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
)

const AccountContextPrefix = "/v1/org-access/contexts/"

type accountContextEndpoint struct {
	source   app.AccountContextReader
	cookies  company.Handler
	action   string
	features []string
}

func (e accountContextEndpoint) AccountContextRule() orgapi.AccountContextRule {
	return orgapi.AccountContextRule{Action: e.action, Cookie: true, CSRF: true, Binding: true, Success: 200}
}
func contextMetadata(v app.AccountContext) map[string]any {
	return map[string]any{"data_mode": v.DataMode, "id": v.ID, "name": v.Name, "membership_id": v.MembershipID, "state": v.State, "suspension_reason": v.SuspensionReason}
}
func (e accountContextEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Del("ETag")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 || r.URL.RawQuery != "" || r.URL.ForceQuery {
		orgapi.WriteError(w, r, orgapi.Malformed)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(15 * time.Second))
	raw, err := httpapi.ReadBody(r, company.MaxBodyBytes)
	var fields map[string]any
	if err != nil || json.Unmarshal(raw, &fields) != nil || fields == nil || !canonical(fields) {
		orgapi.WriteError(w, r, orgapi.Malformed)
		return
	}
	var list struct {
		privateRequest
		Limit      *int   `json:"limit"`
		AfterOrgID string `json:"after_org_id"`
	}
	var read struct {
		privateRequest
		OrganizationID string `json:"organization_id"`
		MembershipID   string `json:"membership_id"`
	}
	if e.action == "list" {
		err = httpapi.DecodeJSON(raw, &list)
	} else {
		err = httpapi.DecodeJSON(raw, &read)
	}
	if err != nil {
		orgapi.WriteError(w, r, orgapi.Malformed)
		return
	}
	e.cookies.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, ok := company.SessionFromContext(r.Context())
		if !ok {
			orgapi.WriteError(w, r, orgapi.Unauthenticated)
			return
		}
		actor := app.CompanyActor{AccountID: session.AccountID, SessionID: session.ID}
		var response map[string]any
		if e.action == "list" {
			limit := 50
			if list.Limit != nil {
				limit = *list.Limit
			}
			if limit < 1 || limit > 100 {
				orgapi.WriteError(w, r, orgapi.Malformed)
				return
			}
			if list.AfterOrgID != "" {
				id, err := kernel.ParseOrgID(list.AfterOrgID)
				if err != nil || id.String() != list.AfterOrgID {
					orgapi.WriteError(w, r, orgapi.Malformed)
					return
				}
			}
			page, err := e.source.ListAccountContexts(r.Context(), actor, limit, list.AfterOrgID)
			if err != nil {
				orgapi.WriteError(w, r, mapped(err))
				return
			}
			organizations := make([]map[string]any, 0, len(page.Organizations))
			for _, v := range page.Organizations {
				organizations = append(organizations, contextMetadata(v))
			}
			suspended := make([]map[string]any, 0, len(page.SuspendedNames))
			for _, name := range page.SuspendedNames {
				suspended = append(suspended, map[string]any{"name": name})
			}
			response = map[string]any{"account_id": session.AccountID, "organizations": organizations, "next_after_org_id": page.NextAfterOrgID, "suspended_memberships": suspended}
		} else {
			org, err := kernel.ParseOrgID(read.OrganizationID)
			if err != nil || org.String() != read.OrganizationID {
				orgapi.WriteError(w, r, orgapi.NotFound)
				return
			}
			member, err := kernel.ParseOrgID(read.MembershipID)
			if err != nil || member.String() != read.MembershipID {
				orgapi.WriteError(w, r, orgapi.NotFound)
				return
			}
			scope, err := kernel.NewOrgScope(org)
			if err != nil {
				orgapi.WriteError(w, r, orgapi.NotFound)
				return
			}
			v, err := e.source.ReadAccountContext(r.Context(), actor, scope, read.MembershipID)
			if err != nil {
				orgapi.WriteError(w, r, mapped(err))
				return
			}
			// B-BR-FIS-278. Keep the existing vocabulary for permissions.
			// Preparation is an optional write hint with its own proof gate.
			visible := e.named(v.Permissions)
			prepare := slices.Contains(visible, "fiscal.document.prepare")
			if prepare {
				visible = slices.DeleteFunc(slices.Clone(visible), func(key permissions.Permission) bool { return key == "fiscal.document.prepare" })
			}
			response = map[string]any{"account_id": session.AccountID, "organization": contextMetadata(v.Organization), "employee_id": v.EmployeeID, "time_zone": v.TimeZone, "permissions": visible, "scoped_permissions": e.named(v.ScopedPermissions), "invitation_grants": v.InvitationGrants, "invitation_validity_days": v.InvitationValidityDays}
			if prepare {
				response["fiscal_document_preparation"] = true
			}
			if slices.Contains(v.Permissions, "auth.role.assign") {
				response["role_guide"] = e.roleGuide()
			}
			// Absent when nothing optional is mounted, as before.
			if len(e.features) > 0 {
				response["features"] = e.features
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})).ServeHTTP(w, r)
}

// RegisterAccountContexts serves the own companies. features are the optional
// surfaces that this process mounts: a display hint, never authority.
func RegisterAccountContexts(router chi.Router, enabled bool, source app.AccountContextReader, cookies company.Handler, features ...string) error {
	if !enabled {
		return nil
	}
	if source == nil {
		return app.ErrUnavailable
	}
	for _, action := range []string{"list", "read"} {
		router.Method(http.MethodPost, AccountContextPrefix+action, accountContextEndpoint{source, cookies, action, features})
	}
	return nil
}

// named leaves out the permissions of a surface that this process does not
// mount, so that a closed Fiscal has no visible trace (B-BR-FIS-250).
func (e accountContextEndpoint) named(keys []permissions.Permission) []permissions.Permission {
	if slices.Contains(e.features, "fiscal") {
		return keys
	}
	return slices.DeleteFunc(slices.Clone(keys), func(key permissions.Permission) bool { return strings.HasPrefix(string(key), "fiscal.") })
}

// roleGuide describes the source catalog. Never treat it as effective authority.
// Without Fiscal it leaves out the activities that have no screen (B-BR-FIS-190).
func (e accountContextEndpoint) roleGuide() map[permissions.Role]map[string][]permissions.Permission {
	catalog := permissions.SystemCatalog()
	out := map[permissions.Role]map[string][]permissions.Permission{}
	for _, key := range []permissions.Role{permissions.Owner, permissions.Admin, permissions.FleetManager, permissions.Supervisor, permissions.Finance, permissions.Approver, permissions.Driver, permissions.OperationsStaff, permissions.Auditor, permissions.DataManager} {
		rules, err := catalog.Rules(key)
		if err != nil {
			continue
		}
		groups := map[string][]permissions.Permission{"assigned": {}, "own": {}}
		for _, r := range rules {
			switch r.Coverage() {
			case permissions.AssignedScope:
				groups["assigned"] = append(groups["assigned"], r.Permission())
			case permissions.OwnRecords:
				groups["own"] = append(groups["own"], r.Permission())
			}
		}
		groups["assigned"], groups["own"] = e.named(groups["assigned"]), e.named(groups["own"])
		out[key] = groups
	}
	return out
}
