//go:build integration

package orgtest

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRuntimeObserverTracksTheLoginWithoutSharingMaintenanceGrants(t *testing.T) {
	for _, mode := range []string{"fixture", "script"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", mode)
			f := New(t)
			ctx := t.Context()
			if _, err := f.Admin.Exec(ctx, "GRANT DELETE ON org_units TO "+pgx.Identifier{f.RuntimeRole}.Sanitize()); err != nil {
				t.Fatal(err)
			}
			// Ask the database, not the client configuration. Script mode must
			// exercise an independent login even after a guard test adds grants.
			check := func(pool *pgxpool.Pool, login string, canDelete bool) {
				t.Helper()
				var user string
				var allowed bool
				if err := pool.QueryRow(ctx, `SELECT session_user, has_table_privilege('public.org_units','DELETE')`).Scan(&user, &allowed); err != nil {
					t.Fatal(err)
				}
				if user != login || allowed != canDelete {
					t.Fatalf("unexpected login or DELETE grant: login matches=%t, allowed=%t", user == login, allowed)
				}
			}
			check(f.Maintenance, f.RuntimeRole, true)
			check(f.Runtime, f.RuntimeLogin(), mode == "fixture")
			check(f.RuntimePool(t, 2), f.RuntimeLogin(), mode == "fixture")
			if got := f.RuntimePrivilegeRole(t, "org_device_enrollments", "SELECT"); got != (pgx.Identifier{f.RuntimeLogin()}).Sanitize() {
				t.Fatal("fault injection would target a different login")
			}
		})
	}
}
