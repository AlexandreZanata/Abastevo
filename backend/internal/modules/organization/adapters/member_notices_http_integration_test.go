//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	member "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notify "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// noticesRead are the kind and the values of each notice that a member reads
// in the company, the newest first.
func (x heldCostState) noticesRead(t *testing.T, who matrixPerson) []string {
	t.Helper()
	page := x.call(t, who, "/v1/orgs/"+x.scope.OrgID().String()+"/memberships/"+who.member+"/notifications/self/list", map[string]any{}, 200, "")
	found := []string{}
	for _, item := range page["notices"].([]any) {
		item := item.(map[string]any)
		params, err := json.Marshal(item["params"])
		if err != nil || item["template"] != item["kind"] || item["link_path"] != nil {
			t.Fatal("notice", item, err)
		}
		found = append(found, item["kind"].(string)+" "+string(params))
	}
	return found
}

// BR-ORG-029 on the composed routes: the owners
// of a company read that it was suspended and why, also while it is, and read
// when the suspension ends. Nobody else is told, and neither is the text that
// the operator wrote.
func TestOwnersAreToldAboutASuspension(t *testing.T) {
	x := heldCostHTTP(t)
	ops := suspensionOnFixture(t, x.legalFixtureState)
	second, manager := matrixNewPerson(t, x.deviceFixtureState, x.router), matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, second, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, x.deviceFixtureState, manager, "ADMIN", "ORG", "ACTIVE")
	operator := chi.NewRouter()
	if err := enterprisesuite.RegisterAdmin(operator, enterprisesuite.Options{Enabled: true, Pool: x.f.Runtime}, &adminhttp.Handler{Service: ops.adminService, Origin: deviceTestOrigin,
		ClientIP: func(*http.Request) (string, error) { return "198.51.100.12", nil }}); err != nil {
		t.Fatal(err)
	}
	change := func(action, key string, status int) string {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"schema_version": 1, "revision": ops.root(t).Revision, "reason_category": "BILLING", "reason": "Private words of the operator"})
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+"/v1/admin/organizations/"+x.scope.OrgID().String()+"/"+action, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-Admin-CSRF", ops.credentials.CSRFToken)
		r.Header.Set("Idempotency-Key", key)
		r.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: ops.credentials.Token})
		w := httptest.NewRecorder()
		operator.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(action, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const suspended, reactivated = `org.lifecycle.suspension_changed {"change":"SUSPENDED","reason":"BILLING"}`, `org.lifecycle.suspension_changed {"change":"REACTIVATED","reason":"BILLING"}`
	told := func(want ...string) {
		t.Helper()
		for _, owner := range []matrixPerson{x.owner, second} {
			if got := x.noticesRead(t, owner); !slices.Equal(got, want) {
				t.Error("owner reads", got, "want", want)
			}
		}
		if got := x.noticesRead(t, manager); len(got) != 0 {
			t.Error("an administrator who is no owner was told", got)
		}
	}
	told()
	if answer := change("suspend", onboardingID(t), 200); !strings.Contains(answer, `"notice_state":"SENT"`) {
		t.Error("the operator is told", answer)
	}
	told(suspended)
	// A refused change tells nobody.
	change("suspend", onboardingID(t), 409)
	told(suspended)
	change("reactivate", onboardingID(t), 200)
	told(reactivated, suspended)
	x.recorded(t, "org.organization.%", ops.session.ID, "org.organization.suspended billing", "org.organization.reactivated billing")
}

// recorded are the action and the reason of each entry of the company trail
// that matches, in order. Each one carries this author and nothing else.
func (x heldCostState) recorded(t *testing.T, action, author string, want ...string) {
	t.Helper()
	rows, err := x.f.Admin.Query(t.Context(), `SELECT trim(action||' '||reason_code) FROM org_audit_events WHERE org_id=$1 AND action LIKE $2 AND actor_id=$3 ORDER BY recorded_at`, x.scope.OrgID().String(), action, author)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || !slices.Equal(got, want) {
		t.Error("the trail has", got, err, "want", want)
	}
}

// BR-IDN-011 on the composed routes: the fifth
// wrong secret ends the invitation and tells only the member who issued it.
func TestIssuerIsToldWhenFiveSecretsEndAnInvitation(t *testing.T) {
	x := heldCostHTTP(t)
	base := "/v1/orgs/" + x.scope.OrgID().String()
	second, guesser := matrixNewPerson(t, x.deviceFixtureState, x.router), matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, second, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, x.deviceFixtureState, guesser, "DRIVER", "SELF", "ACTIVE")
	employee := x.call(t, x.owner, base+"/employees/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "display_name": "Synthetic invited person"}, 201, "")["employee_id"]
	issued := x.call(t, x.owner, base+"/invitations/issue", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "employee_id": employee, "grants": []any{map[string]any{"role": "DRIVER", "scope": "SELF"}}}, 200, "")
	code := strings.Split(issued["delivery"].(map[string]any)["code"].(string), ".")
	code[2] = strings.Repeat("A", 43)
	for n := 1; n <= 6; n++ {
		if status := matrixCallStatus(t, x.deviceFixtureState, x.router, guesser, "/v1/org-access/invitations/preview", map[string]any{"code": strings.Join(code, ".")}); status != 404 {
			t.Fatal("wrong secret", n, status)
		}
		want := []string{}
		if n >= 5 {
			want = []string{"idn.invitation.locked {}"}
		}
		if got := x.noticesRead(t, x.owner); !slices.Equal(got, want) {
			t.Fatal("after", n, "wrong secrets the issuer reads", got)
		}
	}
	for who, p := range map[string]matrixPerson{"another owner": second, "the person who typed the secrets": guesser} {
		if got := x.noticesRead(t, p); len(got) != 0 {
			t.Error(who, "was told", got)
		}
	}
	x.recorded(t, "idn.invitation.locked", x.owner.account, "idn.invitation.locked")
}

// BR-IDN-011: an inbox that fails gives nobody a sixth attempt.
func TestInvitationStaysLockedWhenItsNoticeFails(t *testing.T) {
	fx := invitationFixture(t)
	s, actor := redemptionStore(t, fx), redemptionActor(t, fx)
	s.Notices = brokenInbox{}
	invitation, code := redeemCode(t, fx, "DRIVER")
	parts := strings.Split(code, ".")
	parts[2] = strings.Repeat("A", 43)
	for range 5 {
		if _, err := s.Redeem(t.Context(), actor, member.RedemptionCommand{Action: "PREVIEW", Code: strings.Join(parts, ".")}); !errors.Is(err, member.ErrTokenInvalid) {
			t.Fatal(err)
		}
	}
	invitationCount(t, fx, `SELECT count(*) FROM org_invitations WHERE id=$1 AND state='REVOKED' AND cause='TOO_MANY_ATTEMPTS' AND failed_attempts=5`, 1, invitation.ID)
	if _, err := s.Redeem(t.Context(), actor, member.RedemptionCommand{Action: "PREVIEW", Code: code}); !errors.Is(err, member.ErrTokenInvalid) {
		t.Fatal("the right secret opened a locked invitation", err)
	}
}

// BR-ORG-029: a company is never suspended without its owners being told.
func TestSuspensionWaitsForItsNotice(t *testing.T) {
	fx := suspensionFixture(t)
	silent := *fx.store
	silent.Notices = brokenInbox{}
	fx.service.Repository = &silent
	if _, err := fx.change(t, app.SuspendOrganization, 2, ""); err == nil || fx.root(t).State != d.Active {
		t.Fatal("suspended without a notice", err)
	}
	fx.service.Repository = fx.store
	if _, err := fx.change(t, app.SuspendOrganization, 2, ""); err != nil {
		t.Fatal(err)
	}
}

type brokenInbox struct{}

func (brokenInbox) RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notify.Request) ([]notify.Registered, error) {
	return nil, errors.New("synthetic inbox outage")
}
func (brokenInbox) Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error { return nil }
