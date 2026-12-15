//go:build integration

package adapters_test

import (
	"bytes"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
)

// Audit filtering never falls back to an unfiltered organization log.
// Missing and foreign targets return the same empty array.
func TestAuditFilterThroughActualCompanyHTTP(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{34}, 32), Pool: fx.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	auditor := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, auditor, "AUDITOR", "ORG", "ACTIVE")
	path := "/v1/orgs/" + fx.scope.OrgID().String() + "/audit/events/list"
	page := func(body map[string]any) []any {
		t.Helper()
		return matrixCall(t, fx, router, auditor, path, body, 200, "", "", nil)["events"].([]any)
	}
	all := page(map[string]any{})
	if len(all) == 0 {
		t.Fatal("missing organization audit sources")
	}
	if len(page(map[string]any{"target_id": onboardingID(t)})) != 0 {
		t.Fatal("unknown target returned unrelated events")
	}
	foreign := legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	var otherTarget string
	if err := fx.f.Admin.QueryRow(t.Context(), "SELECT target_id::text FROM org_audit_events WHERE org_id=$1::uuid ORDER BY recorded_at DESC LIMIT 1", foreign.scope.OrgID().String()).Scan(&otherTarget); err != nil {
		t.Fatal(err)
	}
	if len(page(map[string]any{"target_id": otherTarget})) != 0 {
		t.Fatal("foreign target returned audit data")
	}
	sample := all[0].(map[string]any)
	filtered := page(map[string]any{"target_id": sample["target_id"], "target_type": sample["target_type"], "action": sample["action"], "actor_id": sample["actor_id"], "limit": 1})
	if len(filtered) != 1 || filtered[0].(map[string]any)["id"] != sample["id"] {
		t.Fatal("audit filter omitted the matching row")
	}
	// The server records to microseconds. The filter remains half-open
	// for exact timestamps and submicrosecond callers alike.
	at, err := time.Parse(time.RFC3339Nano, sample["occurred_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if len(page(map[string]any{"category": "AUDIT", "recorded_from": at.Format(time.RFC3339Nano), "recorded_before": at.Add(time.Nanosecond).Format(time.RFC3339Nano)})) == 0 {
		t.Fatal("inclusive audit start lost the event")
	}
	if len(page(map[string]any{"recorded_from": at.Add(time.Nanosecond).Format(time.RFC3339Nano)})) != 0 {
		t.Fatal("audit start rounded down to the previous event")
	}
	for _, entry := range page(map[string]any{"recorded_before": at.Format(time.RFC3339Nano)}) {
		if entry.(map[string]any)["id"] == sample["id"] {
			t.Fatal("exclusive audit boundary included the event")
		}
	}
	for _, payload := range []map[string]any{{"category": "UNKNOWN"}, {"recorded_before": "invalid"}, {"recorded_from": "2026-01-02T00:00:00Z", "recorded_before": "2026-01-01T12:00:00Z"}, {"target_id": "bogus"}, {"actor_id": "bogus"}} {
		matrixCall(t, fx, router, auditor, path, payload, 422, "VALIDATION_FAILED", "", nil)
	}

	for _, payload := range []map[string]any{{"limit": -1}, {"limit": 101}, {"limit": 0}, {"target_id": nil}, {"target_id": ""}, {"category": nil}} {
		matrixCall(t, fx, router, auditor, path, payload, 400, "MALFORMED", "", nil)
	}
}
