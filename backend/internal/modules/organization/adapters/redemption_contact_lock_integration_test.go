//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A contact replacement already owns the organization. Confirmation holds
// the recipient's account before requesting that root. The terminal projection
// must finish without trying to lock the same account in the opposite order.
func TestRedemptionContactChangeWhileConfirmationWaitsForRoot(t *testing.T) {
	fx := invitationFixture(t)
	store := redemptionStore(t, fx)
	inv := invitationAccept(t, fx, store, redemptionActor(t, fx), "AUDITOR")
	org := fx.scope.OrgID().String()
	manager, operation := invitationActor(fx), onboardingID(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan ownershipRaceResult, 1)
	err := database.WithOrgTx(ctx, fx.f.Runtime, fx.scope, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT org_id FROM organizations WHERE org_id=$1 FOR UPDATE`, org); err != nil {
			return err
		}
		go func() {
			_, _, err := store.ManageAdmission(ctx, fx.scope, manager, fx.member, inv.ID, "CONFIRM", 1, operation)
			done <- ownershipRaceResult{err: err}
		}()
		ownershipObservedWait(t, transferFixtureState{legalFixtureState: fx.legalFixtureState}, "LockSetupRoot", done)
		_, err := tx.Exec(ctx, `INSERT INTO org_employee_profiles(org_id, employee_id, display_name, work_email)
			VALUES ($1, $2, 'Synthetic replacement', 'replacement@example.invalid')`, org, inv.EmployeeID)
		return err
	})
	if err != nil {
		t.Fatal("contact replacement", err)
	}
	if result := ownershipRaceFinish(t, done); !errors.Is(result.err, app.ErrInvitationConflict) {
		t.Fatal("confirmation must observe the contact change", result.err)
	}
	invitationCount(t, fx, `SELECT count(*) FROM org_invitation_acceptances a
		JOIN org_memberships m ON (m.org_id,m.id)=(a.org_id,a.membership_id)
		WHERE a.invitation_id=$1 AND a.state='ENDED' AND a.cause='CONTACT_CHANGED'
		AND m.state='ENDED' AND m.end_reason='ADMISSION_ENDED'`, 1, inv.ID)
	invitationCount(t, fx, `SELECT count(*) FROM org_role_assignments WHERE org_id=$1 AND membership_id=$2`, 0, org, inv.MembershipID)
}

func TestRedemptionContactLockUpgradeRollbackAndAccountOrigin(t *testing.T) {
	const name = "000306_admission_reduction_account_lock.sql"
	ctx := t.Context()
	previous := fstest.MapFS{}
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range append(files, "schema_min_supported") {
		if file >= name && file != "schema_min_supported" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		previous[file] = &fstest.MapFile{Data: raw}
	}
	f := orgtest.NewWithMigrations(t, previous)
	fx := invitationFixtureOn(t, f)
	store := redemptionStore(t, fx)
	inv := invitationAccept(t, fx, store, redemptionActor(t, fx), "AUDITOR")
	guard := func() string {
		t.Helper()
		var body string
		if err := f.Admin.QueryRow(ctx, `SELECT pg_get_functiondef('public.org_membership_account_model_guard()'::regprocedure)`).Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	before := guard()
	raw, err := fs.ReadFile(migrations.Files, name)
	if err != nil {
		t.Fatal(err)
	}
	upgrade := fstest.MapFS{name: &fstest.MapFile{Data: append(raw, []byte("\nSELECT 1/0;\n")...)}}
	var fault *pgconn.PgError
	if _, err := migratetest.Apply(ctx, f.AdminDSN, upgrade); !errors.As(err, &fault) || fault.Code != "22012" {
		t.Fatal("expected injected migration failure", err)
	}
	if guard() != before {
		t.Fatal("failed migration changed the model guard")
	}
	invitationCount(t, fx, `SELECT count(*) FROM schema_migrations WHERE version='000306'`, 0)
	upgrade[name].Data = raw
	if applied, err := migratetest.Apply(ctx, f.AdminDSN, upgrade); err != nil || len(applied) != 1 || applied[0] != "000306" {
		t.Fatal("recover guard", applied, err)
	}
	if applied, err := migratetest.Apply(ctx, f.AdminDSN, upgrade); err != nil || len(applied) != 0 {
		t.Fatal("repeat migration", applied, err)
	}
	if err := migrate.Check(ctx, f.Admin, previous); err != nil {
		t.Fatal("previous reader", err)
	}
	org := fx.scope.OrgID().String()
	err = unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_memberships SET access_model='MANAGED',
		revision=revision+1 WHERE org_id=$1 AND id=$2`, org, fx.member)
	var mismatch *pgconn.PgError
	if !errors.As(err, &mismatch) || mismatch.Code != "23514" || mismatch.Message != "account origin does not match membership" {
		t.Fatal("a personal account cannot become managed", err)
	}
	invitationCount(t, fx, `SELECT count(*) FROM org_invitation_acceptances WHERE invitation_id=$1 AND state='WAITING'`, 1, inv.ID)
	if _, _, err := store.ManageAdmission(ctx, fx.scope, invitationActor(fx), fx.member, inv.ID, "CONFIRM", 1, onboardingID(t)); err != nil {
		t.Fatal("confirm pre-upgrade invitation", err)
	}
}
