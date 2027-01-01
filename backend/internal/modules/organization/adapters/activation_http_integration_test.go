//go:build integration

package adapters_test

import (
	"bytes"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	memberpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	tripapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
)

func TestActivationUsesAuthorizedConfirmedFactsThroughCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	m := missionReservationFixture(t)
	d := m.syncFixtureState
	fx := d.deviceFixtureState
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{59}, 32), Pool: fx.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	org := m.scope.OrgID().String()
	path := "/v1/orgs/" + org + "/intelligence/kpis/overview"
	person := func(role string) matrixPerson {
		t.Helper()
		who := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, who, role, "ORG", "ACTIVE")
		return who
	}
	owner := person("OWNER")
	overview := func(who matrixPerson, query map[string]any) map[string]any {
		t.Helper()
		return matrixCall(t, fx, router, who, path, query, 200, "", "", nil)["overview"].(map[string]any)
	}
	activation := func(who matrixPerson) map[string]any {
		t.Helper()
		out, ok := overview(who, map[string]any{})["activation"].(map[string]any)
		if !ok {
			t.Fatal("missing authorized activation metrics")
		}
		for name, value := range out {
			switch name {
			case "missions_created", "missions_completed", "seconds_to_first_completed_mission", "invitations_issued", "invitations_accepted", "sync_accepted", "sync_rejected", "sync_sent_to_review", "sync_pending_review":
			default:
				t.Fatal("unexpected activation field", name)
			}
			if n, ok := value.(float64); !ok || n < 0 || n != float64(int64(n)) {
				t.Fatal("activation data must be nonnegative integers", name)
			}
		}
		return out
	}
	initial := activation(owner)
	if initial["seconds_to_first_completed_mission"] != nil || initial["missions_completed"] != float64(0) || initial["invitations_accepted"] != float64(0) {
		t.Fatal("missing basis reported as a completed mission or accepted invitation", initial)
	}
	other := activationInvitationsInSecondCompany(t, fx)
	invitationAccept(t, other, redemptionStore(t, other), redemptionActor(t, other), "DRIVER")
	_, _ = redeemCode(t, other, "DRIVER")
	// An independently activated second organization has accepted and
	// pending invitations. Its totals must remain invisible to the first.
	otherFX := deviceFixtureState{legalFixtureState: other.legalFixtureState, accounts: fx.accounts}
	otherOwner := matrixNewPerson(t, otherFX, router)
	matrixAssign(t, otherFX, otherOwner, "OWNER", "ORG", "ACTIVE")
	otherPath := "/v1/orgs/" + other.scope.OrgID().String() + "/intelligence/kpis/overview"
	invited := matrixCall(t, otherFX, router, otherOwner, otherPath, map[string]any{}, 200, "", "", nil)["overview"].(map[string]any)["activation"].(map[string]any)
	if invited["invitations_issued"] != float64(2) || invited["invitations_accepted"] != float64(1) || invited["missions_completed"] != float64(0) {
		t.Fatal("wrong invitation source counts", invited)
	}

	start := exactNow(t, m.legalFixtureState).Truncate(time.Second).Add(10 * time.Minute)
	mission := m.missionAt(t, d, m.vehicle.AssetID, start, start.Add(2*time.Hour))
	invalid := m.respondOp(t, d, mission, 2, "MAYBE", nil, nil)
	if ack, err := m.deliver(t, d, invalid); err != nil || ack.Result() != protocol.Rejected || ack.Code() != "MALFORMED" {
		t.Fatal("expected a persisted rejection")
	}
	op := m.missionStartOp(t, d, mission, m.declaredNow(t))
	for range 2 {
		ack, err := m.process(t, d, op)
		m.accepted(t, op, ack, err, 1, 1)
	}
	second := m.missionStartOp(t, d, mission, m.declaredNow(t))
	held, err := m.process(t, d, second)
	m.held(t, second, held, err, tripapp.AssetBusy)
	if during := activation(owner); during["seconds_to_first_completed_mission"] != nil || during["missions_completed"] != float64(0) {
		t.Fatal("start falsely counted as completion")
	}
	finish := m.finishOp(t, d, tripOf(op), m.declaredNow(t).Add(time.Second), nil)
	done, err := m.process(t, d, finish)
	m.accepted(t, finish, done, err, 2, 1)
	var created, completed time.Time
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT o.created_at,t.recorded_at FROM organizations o JOIN org_trip_mission_transitions t USING(org_id) WHERE o.org_id=$1 AND t.kind='COMPLETE'`, org).Scan(&created, &completed); err != nil {
		t.Fatal(err)
	}
	elapsed := int64(completed.Sub(created) / time.Second)
	current := activation(owner)
	for key, want := range map[string]int64{"missions_created": 1, "missions_completed": 1, "seconds_to_first_completed_mission": elapsed, "invitations_issued": 0, "invitations_accepted": 0, "sync_accepted": 3, "sync_rejected": 1, "sync_sent_to_review": 1, "sync_pending_review": 1} {
		if current[key] != float64(want) {
			t.Fatal("wrong authorized activation count", key, current[key], want)
		}
	}
	if scoped := overview(owner, map[string]any{"dimension": "ASSET", "dimension_id": m.vehicle.AssetID}); scoped["activation"] != nil {
		t.Fatal("company activation leaked to an asset query")
	}
	if _, err := fx.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, owner.session); err != nil {
		t.Fatal(err)
	}
	if stale := activation(owner); stale["invitations_accepted"] != nil || stale["invitations_issued"] != nil || stale["missions_completed"] != float64(1) {
		t.Fatal("stale proof returned invitations or lost mission history")
	}
	manager := activation(person("FLEET_MANAGER"))
	if manager["invitations_accepted"] != nil || manager["missions_completed"] != float64(1) || manager["sync_pending_review"] != float64(1) {
		t.Fatal("manager activation rights")
	}
	accountant := person("FINANCE")
	finance := activation(accountant)
	if finance["invitations_accepted"] != nil || finance["missions_created"] != nil || finance["sync_accepted"] != float64(0) || finance["sync_rejected"] != float64(0) || finance["sync_pending_review"] != nil {
		t.Fatal("finance received unrelated operational metrics")
	}
	matrixCall(t, fx, router, person("AUDITOR"), path, map[string]any{}, 403, "FORBIDDEN", "kpi.dashboard.read", nil)
	for _, item := range overview(accountant, map[string]any{})["values"].([]any) {
		row := item.(map[string]any)
		// Finance decides the held fuelings and expenses: none waits here.
		if row["indicator_id"] == "IND-015" && (row["display_value"] != "0" || row["groups"] != nil) {
			t.Fatal("exposed a review queue unavailable to the caller", row)
		}
	}
}

// Reuse the signed-in creator for a second organization in the same database.
func activationInvitationsInSecondCompany(t *testing.T, original deviceFixtureState) invitationFixtureState {
	t.Helper()
	fx := legalFixtureFor(t, original.f, original.onboarding, original.actor, original.flags)
	if _, _, err := fx.onboarding.Repository.ActivateOrganization(t.Context(), fx.scope, fx.actor, fx.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	catalog, err := audit.NewCatalog(memberpg.InvitationAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	authority := &orgpg.InvitationAuthority{Memberships: fx.store.Memberships, Roles: fx.store.Roles, Capabilities: fx.flags, Settings: &orgpg.SettingsStore{Pool: fx.f.Runtime}}
	return invitationFixtureState{fx, &memberpg.InvitationStore{Pool: fx.f.Runtime, Authority: authority, Memberships: fx.store.Memberships, Audit: auditpg.NewStore(fx.f.Runtime, catalog)}}
}
