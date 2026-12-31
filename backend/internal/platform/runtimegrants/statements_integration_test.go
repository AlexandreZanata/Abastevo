//go:build integration

package runtimegrants_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/runtimegrants"
)

var completeStatement = regexp.MustCompile(`(?is)^(?:\s|--[^\n]*\n)*(SELECT|INSERT|UPDATE|DELETE|WITH)\b`)

var refusedObject = regexp.MustCompile(`permission denied for (?:table|sequence|function) ([a-z0-9_]+)`)

// What ops asks for and the serving login must not have: each of these
// commands runs with the login that the named file describes. A new line is a
// reviewed limit, not the answer to a command that must run in the API container.
var operatorLogins = map[string]string{
	"org_billing_charge_approvals":       "infra/db/billing-binding-role.sql",
	"org_billing_charge_bindings":        "infra/db/billing-binding-role.sql",
	"org_billing_suspension_approvals":   "infra/db/billing-suspension-role.sql",
	"enterprise_data_source_reviews":     "infra/db/data-rights-role.sql",
	"enterprise_regional_series":         "docs/enterprise/modules/data.md",
	"enterprise_regional_series_samples": "docs/enterprise/modules/data.md",
}

// The inventory reads the SQL with regular expressions. Here PostgreSQL itself
// reads every complete statement of the API and the worker as the login that
// received the inventory: planning one checks the same privileges as running it.
// The statements of ops follow, which the runbooks run in the API container with
// that same login: the inventory does not read them, so a table that only ops
// uses is refused here and not in production.
func TestEveryStatementRunsUnderTheGrants(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	conn, err := f.ScriptRuntimePool(t, role, secret, 1).Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	backend := filepath.Join(repositoryRoot(t), "backend")
	inventory, _ := headScript(t, f.Admin)
	seen := map[string]bool{}
	refused := map[string]bool{}
	planned, pieces := 0, 0
	for _, mains := range [][]string{{"cmd/api", "cmd/worker"}, {"cmd/ops"}} {
		packages, err := runtimegrants.Closure(runtimegrants.ProductionContext(), backend, modulePath(t, backend), mains...)
		if err != nil {
			t.Fatal(err)
		}
		for _, pkg := range packages {
			if strings.HasSuffix(pkg.ImportPath, "/internal/platform/migrate") {
				continue // Runs as the owner; the readiness check has its own test.
			}
			texts, err := runtimegrants.Texts(pkg)
			if err != nil {
				t.Fatal(err)
			}
			for _, text := range texts {
				if seen[text] || !completeStatement.MatchString(text) || slices.ContainsFunc(inventory.OperatorOnly, func(o runtimegrants.OperatorOnly) bool {
					name, _, _ := strings.Cut(o.Signature, "(")
					return strings.Contains(text, name+"(")
				}) {
					continue
				}
				seen[text] = true
				// Another error means a text that is no statement by itself: a piece
				// of one built at run time, or one over a temporary table.
				_, err := conn.Exec(t.Context(), "EXPLAIN (GENERIC_PLAN) "+text, pgx.QueryExecModeSimpleProtocol)
				switch {
				case err == nil:
					planned++
				case sqlState(err) == "42501":
					object := refusedObject.FindStringSubmatch(err.Error())
					if mains[0] == "cmd/ops" && object != nil && operatorLogins[object[1]] != "" {
						refused[object[1]] = true
						continue
					}
					t.Errorf("%s: %v\n%s", pkg.ImportPath, err, text)
				default:
					pieces++
				}
			}
		}
		t.Logf("with %v: %d statements planned, %d texts that are only a piece", mains, planned, pieces)
	}
	if pieces*20 > planned {
		t.Fatal("too many texts were not read as statements")
	}
	for object, login := range operatorLogins {
		if !refused[object] {
			t.Errorf("stale line: no statement of ops was refused on %s (%s)", object, login)
		}
	}
}
