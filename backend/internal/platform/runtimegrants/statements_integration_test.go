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

// What a package asks for and the serving login must not have: these statements
// run with the login that the named file describes. A new line is a reviewed
// limit, not the answer to a command that must run in the API container.
var operatorLogins = map[string]string{
	"cmd/ops fiscal_health":                                                            "infra/db/monitoring-role.sql",
	"db/queries/fiscal org_fiscal_archive":                                             "docs/enterprise/fiscal/archive.md",
	"db/queries/fiscal org_fiscal_documents":                                           "infra/db/fiscal-operator-synthetic.sql",
	"db/queries/orgbillingops org_billing_charge_bindings":                             "infra/db/billing-binding-role.sql",
	"db/queries/orgbillingops org_billing_suspension_approvals":                        "infra/db/billing-suspension-role.sql",
	"db/queries/orgdataops enterprise_data_source_reviews":                             "infra/db/data-rights-role.sql",
	"internal/modules/orgdata/adapters/preparation enterprise_regional_series":         "docs/enterprise/modules/data.md",
	"internal/modules/orgdata/adapters/preparation enterprise_regional_series_samples": "docs/enterprise/modules/data.md",
}

// The inventory reads the SQL with regular expressions. Here PostgreSQL itself
// reads every complete statement of the API and the worker as the login that
// received the inventory: planning one checks the same privileges as running it.
// The statements of ops follow, which the runbooks run in the API container with
// that same login: the inventory does not read them, so a table that only ops
// uses is refused here and not in production. A table that a reviewed limit
// closes to the serving login (EDR-363) belongs to another login as a whole.
func TestEveryStatementRunsUnderTheGrants(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	conn, err := f.ScriptRuntimePool(t, role, secret, 1).Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	backend := filepath.Join(repositoryRoot(t), "backend")
	module := modulePath(t, backend)
	inventory, _ := headScript(t, f.Admin)
	closed := map[string]bool{}
	for _, limit := range inventory.Limits {
		closed[limit.Table] = len(limit.Allowed) == 0
	}
	seen := map[string]bool{}
	refused := map[string]bool{}
	planned, pieces := 0, 0
	for _, mains := range [][]string{{"cmd/api", "cmd/worker"}, {"cmd/ops"}} {
		packages, err := runtimegrants.Closure(runtimegrants.ProductionContext(), backend, module, mains...)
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
					object := ""
					if m := refusedObject.FindStringSubmatch(err.Error()); m != nil {
						object = m[1]
					}
					line := strings.TrimPrefix(pkg.ImportPath, module+"/") + " " + object
					refused[line] = true
					if !closed[object] && operatorLogins[line] == "" {
						t.Errorf("%s: %v\n%s", pkg.ImportPath, err, text)
					}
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
	for line, login := range operatorLogins {
		if !refused[line] {
			t.Errorf("stale line: nothing was refused for %s (%s)", line, login)
		}
	}
}
