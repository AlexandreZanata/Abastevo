//go:build integration

package adapters_test

import (
	"errors"
	"testing"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	companypg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
)

func TestCapacityManagerNeedsCurrentProofToGrowTheFleet(t *testing.T) {
	f := newCapacityFleet(t, nil)
	f.grow(t, 1)
	f.authorizeSetup(t)
	x := &f.tripSetup
	check := func() error {
		return database.WithOrgTx(t.Context(), x.f.Runtime, x.scope, func(tx pgx.Tx) error {
			return x.assets.Authority.CheckFleetTx(t.Context(), tx, x.scope, fleetActor(x.legalFixtureState), x.member, x.vehicle.AssetID, fleet.FleetManage)
		})
	}
	if err := check(); err != nil {
		t.Fatal("setup did not have fleet authority", err)
	}
	initial := x.actor
	if _, err := x.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions
      SET authenticated_at=authenticated_at-interval '16 minutes',created_at=created_at-interval '16 minutes',
          last_seen_at=last_seen_at-interval '16 minutes',expires_at=expires_at-interval '16 minutes'
      WHERE id=$1`, initial.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := check(); !errors.Is(err, fleet.ErrUnauthenticated) {
		t.Fatal("stale company proof must be denied", err)
	}
	// Advance only the harness's renewal check. Both services still use
	// their real clocks and must accept the actual rotating credentials.
	f.renewSetup(t, time.Now().Add(16*time.Minute))
	if x.actor.AccountID != initial.AccountID || x.actor.SessionID == initial.SessionID {
		t.Fatal("manager identity or session mismatch")
	}
	if err := check(); err != nil {
		t.Fatal("fresh proof required", err)
	}
	f.grow(t, 2)
}

// The onboarding fixture deliberately discards the creator's login. Give
// the load generator its own synthetic manager so a long preparation can
// refresh the same account normally, without extending any access lifetime.
func (f *capacityFleet) authorizeSetup(t *testing.T) {
	t.Helper()
	fx := f.x.deviceFixtureState
	p := deviceNewPerson(t, fx)
	matrixAssign(t, fx, matrixPerson{member: p.member}, "OWNER", "ORG", "ACTIVE")
	f.manager = &p
	f.tripSetup.actor.AccountID = p.web.AccountID
	f.tripSetup.actor.SessionID = p.web.SessionID
	f.tripSetup.member = p.member
}

func (f *capacityFleet) renewSetup(t *testing.T, before time.Time) {
	t.Helper()
	if f.manager == nil || f.manager.auth.Session.AccessExpires > before.Unix() {
		return
	}
	current := f.manager.auth.Session
	next, err := f.x.accounts.Refresh(t.Context(), current.FamilyID, current.RefreshToken)
	if err != nil {
		t.Fatal("renewing fleet setup account", err)
	}
	login := company.Service{Enabled: true, Store: &companypg.Store{Pool: f.x.f.Runtime}, Hasher: account.SHA256Hasher{}, Prove: companypg.AccountProof(f.x.accounts), NewSecret: account.GenerateToken, Now: time.Now, NewID: jobs.NewUUIDv4}
	session, err := login.Login(t.Context(), next.FamilyID, next.AccessToken, "")
	if err != nil {
		t.Fatal("renewing fleet setup proof", err)
	}
	if session.Row.AccountID != f.tripSetup.actor.AccountID {
		t.Fatal("setup proof changed accounts")
	}
	f.manager.auth.Session = next
	f.tripSetup.actor.SessionID = session.Row.ID
}
