//go:build integration

package adapters_test

import (
	"errors"
	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"io/fs"
	"maps"
	"strings"
	"testing"
	"testing/fstest"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/jackc/pgx/v5/pgconn"
)

// Model a pre-gate policy and open session without permitting mode changes
// through the application. Only the disposable admin fixture can do this.
func TestTrackingDeviceHoldAlsoCoversLegacySessions(t *testing.T) {
	for _, mode := range []string{"PILOT", "UNDECLARED"} {
		t.Run(mode, func(t *testing.T) {
			const filename = "000773_tracking_device_hold.sql"
			previous := migrationsBefore(t, filename)
			f := orgtest.NewWithMigrations(t, previous)
			_, _, onboarding, actor, flags := onboardingOnFixture(t, f)
			legal := legalFixtureFor(t, f, onboarding, actor, flags)
			x := trackingFixtureOn(t, tripFixtureOn(t, selfIntakeFixtureOn(t, syncFixtureOn(t, devicesFixtureOn(t, legal)))))
			x.inForce(t)
			source := x.syncFixtureState
			session := onboardingID(t)
			x.startTracking(t, source, session, 1, "PRECISE", 2)
			org := x.scope.OrgID().String()
			ctx := t.Context()
			tx, err := x.f.Admin.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role='replica'"); err != nil {
				t.Fatal(err)
			}
			if mode == "PILOT" {
				if tag, err := tx.Exec(ctx, `UPDATE org_onboarding_commands SET terms_kind='PILOT',terms_version=$1,terms_digest=$2 WHERE org_id=$3 AND kind='CREATED'`, d.PilotTermsVersion, d.PilotTermsDigest, org); err != nil || tag.RowsAffected() != 1 {
					t.Fatal("pilot fixture", err)
				}
			} else if tag, err := tx.Exec(ctx, `DELETE FROM org_onboarding_commands WHERE org_id=$1 AND kind='CREATED'`, org); err != nil || tag.RowsAffected() != 1 {
				t.Fatal("missing declaration fixture", err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			raw, err := fs.ReadFile(migrations.Files, filename)
			if err != nil {
				t.Fatal(err)
			}
			current := maps.Clone(previous)
			current[filename] = &fstest.MapFile{Data: append(append([]byte{}, raw...), []byte("\nSELECT 1/0;\n")...)}
			if _, err := migratetest.Apply(ctx, f.AdminDSN, current); err == nil || !strings.Contains(err.Error(), "SQLSTATE 22012") {
				t.Fatal("failed upgrade", err)
			}
			var policy string
			if err := f.Admin.QueryRow(ctx, `SELECT policy FROM org_tracking_policy_in_force($1,clock_timestamp()) WHERE to_regprocedure('org_tracking_validation_allowed(uuid)') IS NULL`, org).Scan(&policy); err != nil || policy != "EXPECTED" {
				t.Fatal("partial device hold", policy, err)
			}
			current[filename] = &fstest.MapFile{Data: raw}
			if applied, err := migratetest.Apply(ctx, f.AdminDSN, current); err != nil || len(applied) != 1 || applied[0] != "000773" {
				t.Fatal("upgrade", applied, err)
			}
			if err := migrate.Check(ctx, f.Admin, previous); err != nil {
				t.Fatal("previous release", err)
			}
			if applied, err := migratetest.Apply(ctx, f.AdminDSN, current); err != nil || len(applied) != 0 {
				t.Fatal("upgrade replay", applied, err)
			}
			if err := x.f.Admin.QueryRow(ctx, `SELECT policy FROM org_tracking_policy_in_force($1,clock_timestamp())`, org).Scan(&policy); err != nil || policy != "OFF" {
				t.Error("held policy", policy, err)
			}
			batch := x.batchOp(t, source, session, 1, []int{1, 11, 21}, nil)
			ack, err := x.process(t, source, batch)
			if mode == "UNDECLARED" {
				// Missing onboarding already denies the source, before the GPS handler.
				if !errors.Is(err, syncapp.ErrSourceDenied) || len(ack.CanonicalBytes()) != 0 {
					t.Error("unverified source", err)
				}
			} else if err != nil || ack.Result() != protocol.Rejected || ack.Code() != "FORBIDDEN" {
				t.Error("legacy session accepted fixes", err, ack.Code())
			}
			if x.count(t, batch).segments != 0 {
				t.Error("stored segment")
			}
			for _, attempt := range []string{"EXPECTED", "OPTIONAL"} {
				tx, err := x.f.Admin.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(ctx) }()
				if _, err := tx.Exec(ctx, `SELECT set_config('anpfuel.org_id',$1,true)`, org); err != nil {
					t.Fatal(err)
				}
				_, err = tx.Exec(ctx, `INSERT INTO org_tracking_policies(org_id,revision,policy,notice_version,notice_in_force_at) VALUES($1,2,$2,'notice-2026.11',now())`, org, attempt)
				var sqlErr *pgconn.PgError
				if !errors.As(err, &sqlErr) || sqlErr.Code != "42501" {
					t.Error("policy accepted", attempt, err)
				}
				if err := tx.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
			}
			x.policy(t, "OFF", nil)
		})
	}
}
