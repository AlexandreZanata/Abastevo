package migrate

import (
	"strings"
	"testing"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
)

func TestEmbeddedRuntimeGrantsMatchMigrationHead(t *testing.T) {
	chain, err := loadMigrations(dbmigrations.Files)
	if err != nil || len(chain) == 0 {
		t.Fatal("missing migration chain", err)
	}
	header := grantsSchema.FindStringSubmatch(roles.RuntimeGrants)
	if len(header) != 2 || header[1] != chain[len(chain)-1].version {
		t.Fatal("release grants do not match the embedded migration head")
	}
}

func TestFiscalProductGrantIsAppendOnly(t *testing.T) {
	const table = " ON TABLE public.org_fiscal_products "
	if strings.Count(roles.RuntimeGrants, table) != 1 ||
		!strings.Contains(roles.RuntimeGrants, "GRANT SELECT, INSERT"+table+"TO :\"runtime_role\";") {
		t.Fatal("expected only SELECT and INSERT on declared product profiles")
	}
}

// Only a GRANT to the runtime login may ever run in the migration job; a
// refused script never opens a connection.
func TestGrantRuntimeAcceptsOnlyItsOwnGrants(t *testing.T) {
	const header = "-- Schema version: 000338.\n"
	for label, script := range map[string]string{
		"no version": "GRANT SELECT ON TABLE public.accounts TO :\"runtime_role\";\n",
		"empty":      header,
		"revoke":     header + "REVOKE SELECT ON TABLE public.accounts FROM :\"runtime_role\";\n",
		"two":        header + "GRANT SELECT ON TABLE public.accounts TO PUBLIC; GRANT SELECT ON TABLE public.accounts TO :\"runtime_role\";\n",
		"public":     header + "GRANT SELECT ON TABLE public.accounts TO PUBLIC;\n",
		"other":      header + "DROP TABLE accounts;\n",
	} {
		for _, lists := range [][2]string{{script, roles.ServedGrants}, {roles.RuntimeGrants, script}} {
			if change, err := GrantRuntime(t.Context(), "postgres://unreachable.invalid/none", lists[0], lists[1], RuntimeRole); change.Applied || err == nil || strings.Contains(err.Error(), "connect") {
				t.Fatal(label, change, err)
			}
		}
		if applied, added, err := ApplyRelease(t.Context(), "postgres://unreachable.invalid/none", nil, script, RuntimeRole); applied != nil || added != 0 || err == nil || strings.Contains(err.Error(), "connect") {
			t.Fatal(label, applied, added, err)
		}
	}
	_, err := GrantRuntime(t.Context(), "postgres://127.0.0.1:1/none?connect_timeout=1", roles.RuntimeGrants, roles.ServedGrants, RuntimeRole)
	if err == nil || !strings.Contains(err.Error(), "connect") {
		t.Fatal("the generated grants were refused before the connection", err)
	}
}
