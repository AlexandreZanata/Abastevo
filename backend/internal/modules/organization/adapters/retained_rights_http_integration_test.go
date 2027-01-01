//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	exportpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/go-chi/chi/v5"
)

// B-BR-EMP-13, 51, 70, BR-ORG-030, 032: a suspended company, an archived one
// and one whose capability is off keep the export of their history, legal
// holds and data-subject requests. New work stays refused, and every other gate
// of these requests still answers.
func TestCompanyWithoutNewWorkKeepsExportHoldAndDataRequest(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := devicesFixture(t)
	org := fx.scope.OrgID().String()
	accounts := *fx.accounts
	accounts.Store = accountpg.NewPGStore(fx.f.Runtime)
	options := enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{17}, 32),
		Pool: fx.f.Runtime, Accounts: &accounts, ExportStorage: exportStorageConfig(t), ExportFormats: []exportapp.Format{syntheticExportRows{}}}
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, options); err != nil {
		t.Fatal(err)
	}
	handlers, err := enterprisesuite.ExportHandlers(options)
	if err != nil {
		t.Fatal(err)
	}
	worker := jobs.Dispatcher{Queue: jobs.NewQueue(fx.f.Runtime), Kind: exportpg.BuildKind, Handlers: map[string]jobs.Handler{}, WorkerID: "retained-rights", LeaseTTL: time.Minute, RetryDelay: time.Millisecond}
	for _, handler := range handlers {
		worker.Handlers[handler.Kind()] = handler
	}
	owner, driver := matrixNewPerson(t, fx, router), matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, owner, "OWNER", "ORG", "ACTIVE")
	matrixAssign(t, fx, driver, "DRIVER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + org
	exports, save := base+"/reports/exports", base+"/consolidation/grants/save"
	governance := func(action string, extra map[string]any) map[string]any {
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": action, "category": "TRIPS", "reason": "Synthetic retained right"}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	state := func(value, reason string) {
		t.Helper()
		if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE organizations SET state=$2,suspension_reason=$3,revision=revision+1 WHERE org_id=$1`, org, value, reason); err != nil {
			t.Fatal(err)
		}
	}
	capability := func(enabled bool) {
		t.Helper()
		if err := unitSchemaExec(t, fx.legalFixtureState, `UPDATE org_capabilities SET enabled=$2,revision=revision+1 WHERE org_id=$1 AND capability='organizations'`, org, enabled); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name        string
		enter       func()
		leave       func()
		refusesWork string
	}{
		{"suspended", func() { state("SUSPENDED", "SECURITY") }, func() { state("ACTIVE", "") }, "ORG_SUSPENDED"},
		{"archived", func() { state("ARCHIVED", "") }, func() { state("ACTIVE", "") }, "ORG_ARCHIVED"},
		{"capability off", func() { capability(false) }, func() { capability(true) }, "ENTITLEMENT_REQUIRED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// One file is asked for before the change and one after it.
			before := matrixCall(t, fx, router, owner, exports+"/request", exportRequestBody(t, 1), 202, "", "", nil)["export"].(map[string]any)["export_id"].(string)
			tc.enter()
			defer tc.leave()
			after := matrixCall(t, fx, router, owner, exports+"/request", exportRequestBody(t, 2), 202, "", "", nil)["export"].(map[string]any)["export_id"].(string)
			for _, export := range []string{before, after} {
				if found, err := worker.RunOnce(t.Context()); err != nil || !found {
					t.Fatal("build not dispatched", found, err)
				}
				if got, failure := exportState(t, fx, export); got != "READY" {
					t.Fatal("export not produced", got, failure)
				}
			}
			grant := matrixCall(t, fx, router, owner, exports+"/"+after+"/access", map[string]any{}, 200, "", "", nil)
			content := matrixCall(t, fx, router, owner, exports+"/"+after+"/content", map[string]any{"capability": grant["capability"]}, 200, "", "", nil)
			if raw, err := base64.StdEncoding.DecodeString(fmt.Sprint(content["content_base64"])); err != nil || string(raw) != "row_id,value_centavos\n1,100\n2,200\n" {
				t.Fatal("content", err)
			}
			for _, active := range []bool{true, false} {
				matrixCall(t, fx, router, owner, save, governance("LEGAL_HOLD", map[string]any{"hold_active": active}), 200, "", "", nil)
			}
			request := governance("DSR_ROUTE", nil)
			company := matrixCall(t, fx, router, owner, save, request, 200, "", "", nil)
			platform := matrixCall(t, fx, router, owner, save, governance("DSR_ROUTE", map[string]any{"responsible_context": "PLATFORM"}), 200, "", "", nil)
			for want, answer := range map[string]map[string]any{"ORGANIZATION": company, "PLATFORM": platform} {
				if got := answer["result"].(map[string]any)["responsible_context"]; got != want {
					t.Fatal("who answers the data-subject request", got, want)
				}
			}
			if replay := matrixCall(t, fx, router, owner, save, request, 200, "", "", nil); replay["replayed"] != true {
				t.Fatal("the data-subject request was stored twice", replay)
			}
			// New work is still refused, on the same route too.
			for _, body := range []map[string]any{
				governance("RETENTION_POLICY", map[string]any{"retention_days": 400}),
				governance("DELETION_REPLAY", nil),
				governance("ERASURE_TOMBSTONE", nil),
				governance("DECLINE", map[string]any{"grant_id": onboardingID(t), "revision": 1}),
			} {
				matrixCall(t, fx, router, owner, save, body, 403, tc.refusesWork, "", nil)
			}
			// The other gates did not move.
			matrixCall(t, fx, router, driver, exports+"/request", exportRequestBody(t, 1), 403, "FORBIDDEN", "rpt.export.run", nil)
			matrixCall(t, fx, router, driver, save, governance("LEGAL_HOLD", map[string]any{"hold_active": true}), 403, "FORBIDDEN", "org.group.manage", nil)
			foreign := "/v1/orgs/" + fx.f.Organizations[1].ID
			matrixCall(t, fx, router, owner, foreign+"/reports/exports/request", exportRequestBody(t, 1), 404, "NOT_FOUND", "", nil)
			matrixCall(t, fx, router, owner, foreign+"/consolidation/grants/save", governance("LEGAL_HOLD", map[string]any{"hold_active": true}), 404, "NOT_FOUND", "", nil)
			var recorded int
			if err := fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_retention_and_holds WHERE org_id=$1 AND record_kind NOT IN ('LEGAL_HOLD','DSR_REQUEST')`, org).Scan(&recorded); err != nil || recorded != 0 {
				t.Fatal("a refused action left a record", recorded, err)
			}
		})
	}
	stale := matrixNewPerson(t, fx, router)
	matrixAssign(t, fx, stale, "OWNER", "ORG", "ACTIVE")
	if _, err := fx.f.Admin.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, stale.session); err != nil {
		t.Fatal(err)
	}
	state("SUSPENDED", "SECURITY")
	matrixCall(t, fx, router, stale, exports+"/request", exportRequestBody(t, 1), 401, "FRESH_AUTH_REQUIRED", "", nil)
	matrixCall(t, fx, router, stale, save, governance("LEGAL_HOLD", map[string]any{"hold_active": true}), 401, "FRESH_AUTH_REQUIRED", "", nil)
}
