package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/apicontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

func TestFullProductionRouterEnterpriseContractAndDefaultOff(t *testing.T) {
	for _, enabled := range []string{"false", "true"} {
		t.Run(enabled, func(t *testing.T) {
			if enabled == "true" {
				t.Setenv("ANPFUEL_CURSOR_SECRET", strings.Repeat("x", 32))
			}
			for key, value := range map[string]string{"ANPFUEL_ENV": "development", "ANPFUEL_DATABASE_URL": "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable", "ANPFUEL_CANONICAL_HOST": "company.example.invalid", "ANPFUEL_ENTERPRISE_ENABLED": enabled, "ANPFUEL_FORUM_ENABLED": "false", "ANPFUEL_MAIL_MODE": "off", "ANPFUEL_METRICS_ADDR": "", "ANPFUEL_MAP_DIST_DIR": "", "ANPFUEL_MAP_DIST_PUBLIC_KEYS": "", "ANPFUEL_ADMIN_KEY_SHA256": "", "ANPFUEL_ADMIN_KEY_SHA256_NEXT": "", "ANPFUEL_R2_ENDPOINT": "", "ANPFUEL_R2_BUCKET": "", "ANPFUEL_R2_ACCESS_KEY_ID": "", "ANPFUEL_R2_SECRET_ACCESS_KEY": ""} {
				t.Setenv(key, value)
			}
			stopped := errors.New("synthetic composition checkpoint")
			observed := false
			err := runWithRouterCheck(func(router chi.Router) error {
				observed = true
				document, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "..", "contracts", "openapi", "v1.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				count := 0
				if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
					count++
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				if count < 100 {
					t.Fatal("not the complete production router", count)
				}
				if enabled == "true" {
					mounted := map[string]bool{}
					if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
						mounted[method+" "+path] = true
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					for _, path := range []string{
						"/v1/orgs/{org_id}/fleet/assets/create",
						"/v1/orgs/{org_id}/fleet/assets/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/read",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/change",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/discard",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/activate",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/acquisition/record",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/deactivate",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/reactivate",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/dispose",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/disposal/revert",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/archive",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/lifecycle/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/unit-allocations/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/cost-centre-allocations/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/assignments/create",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/assignments/{assignment_id}/end",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/assignments/list",
						"/v1/orgs/{org_id}/fleet/assignments/mine/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/reservations/request",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/reservations/{reservation_id}/confirm",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/reservations/{reservation_id}/cancel",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/reservations/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/blocks/create",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/blocks/{block_id}/remove",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/blocks/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/availability/read",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/attachments/attach",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/attachments/{attachment_id}/detach",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/attachments/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/transfers/create",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/transfers/{transfer_id}/cancel",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/transfers/list",
						"/v1/orgs/{org_id}/delegations/list",
						"/v1/orgs/{org_id}/delegations/create",
						"/v1/orgs/{org_id}/delegations/{delegation_id}/revoke",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/tenures/change",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/tenures/list",
						"/v1/orgs/{org_id}/fleet/suppliers/create",
						"/v1/orgs/{org_id}/fleet/suppliers/{supplier_id}/update",
						"/v1/orgs/{org_id}/fleet/suppliers/{supplier_id}/archive",
						"/v1/orgs/{org_id}/fleet/suppliers/list",
						"/v1/orgs/{org_id}/fleet/suppliers/names/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/install",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/{meter_id}/latest",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/{meter_id}/readings/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/{meter_id}/readings/suspect/list",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/{meter_id}/readings/{reading_id}/decide",
						"/v1/orgs/{org_id}/fleet/assets/{asset_id}/meters/{meter_id}/change",
						"/v1/orgs/{org_id}/checklists/templates/create",
						"/v1/orgs/{org_id}/checklists/templates/list",
						"/v1/orgs/{org_id}/checklists/templates/{template_id}/read",
						"/v1/orgs/{org_id}/checklists/templates/{template_id}/publish",
						"/v1/orgs/{org_id}/checklists/templates/{template_id}/policy",
						"/v1/orgs/{org_id}/checklists/templates/{template_id}/archive",
						"/v1/orgs/{org_id}/checklists/assets/{asset_id}/applicable",
						"/v1/orgs/{org_id}/checklists/assets/{asset_id}/runs/{run_id}/read",
						"/v1/orgs/{org_id}/checklists/runs/{run_id}/release",
						"/v1/orgs/{org_id}/checklists/runs/list",
						"/v1/orgs/{org_id}/incidents/reports/list",
						"/v1/orgs/{org_id}/incidents/reports/mine",
						"/v1/orgs/{org_id}/incidents/reports/{report_id}/read",
						"/v1/orgs/{org_id}/incidents/reports/{report_id}/decide",
						"/v1/orgs/{org_id}/trips/list",
						"/v1/orgs/{org_id}/trips/{trip_id}/read",
						"/v1/orgs/{org_id}/trips/review/list",
						"/v1/orgs/{org_id}/trips/{trip_id}/review/read",
						"/v1/orgs/{org_id}/trips/{trip_id}/review/decide",
						"/v1/orgs/{org_id}/trips/{trip_id}/amendments/propose",
						"/v1/orgs/{org_id}/sync/reviews/fuelings/list",
						"/v1/orgs/{org_id}/sync/reviews/fuelings/{review_item_id}/read",
						"/v1/orgs/{org_id}/sync/reviews/fuelings/{review_item_id}/resolve",
						"/v1/orgs/{org_id}/sync/reviews/expenses/list",
						"/v1/orgs/{org_id}/sync/reviews/expenses/{review_item_id}/read",
						"/v1/orgs/{org_id}/sync/reviews/expenses/{review_item_id}/resolve",
						"/v1/orgs/{org_id}/sync/reviews/trips/list",
						"/v1/orgs/{org_id}/sync/reviews/trips/{review_item_id}/read",
						"/v1/orgs/{org_id}/sync/reviews/trips/{review_item_id}/resolve",
						"/v1/orgs/{org_id}/trips/open/list",
						"/v1/orgs/{org_id}/trips/{trip_id}/close",
						"/v1/orgs/{org_id}/trips/{trip_id}/handover",
						"/v1/orgs/{org_id}/trips/handovers/list",
						"/v1/orgs/{org_id}/trips/{trip_id}/handover/receivers/list",
						"/v1/orgs/{org_id}/trips/mine/list",
						"/v1/orgs/{org_id}/trips/mine/{trip_id}/review/read",
						"/v1/orgs/{org_id}/trips/mine/{trip_id}/stops/read",
						"/v1/orgs/{org_id}/tracking/policy/read",
						"/v1/orgs/{org_id}/tracking/policy/change",
						"/v1/orgs/{org_id}/tracking/policy/mine",
						"/v1/orgs/{org_id}/trips/{trip_id}/location/live/read",
						"/v1/orgs/{org_id}/tracking/live/list",
						"/v1/orgs/{org_id}/trips/{trip_id}/track/replay",
						"/v1/orgs/{org_id}/tracking/alerts/cases/read",
						"/v1/orgs/{org_id}/tracking/alerts/cases/change",
						"/v1/orgs/{org_id}/integrations/trackers/quality",
						"/v1/orgs/{org_id}/fleet/assets/coverage",
						"/v1/orgs/{org_id}/tracking/geofences/list",
						"/v1/orgs/{org_id}/tracking/geofences/create",
						"/v1/orgs/{org_id}/tracking/geofences/{geofence_id}/change",
						"/v1/orgs/{org_id}/routes/plans/read",
						"/v1/orgs/{org_id}/routes/plans/save",
						"/v1/orgs/{org_id}/routes/suggestions/evaluate",
						"/v1/orgs/{org_id}/missions/create",
						"/v1/orgs/{org_id}/missions/list",
						"/v1/orgs/{org_id}/missions/mine/list",
						"/v1/orgs/{org_id}/missions/{mission_id}/read",
						"/v1/orgs/{org_id}/missions/{mission_id}/assign",
						"/v1/orgs/{org_id}/missions/{mission_id}/cancel",
						"/v1/orgs/{org_id}/missions/{mission_id}/plan",
						"/v1/orgs/{org_id}/missions/{mission_id}/vehicle/change",
						"/v1/orgs/{org_id}/missions/{mission_id}/assignees/list",
						"/v1/orgs/{org_id}/missions/{mission_id}/reservations/request",
						"/v1/orgs/{org_id}/fiscal/clients/list",
						"/v1/orgs/{org_id}/fiscal/clients/grant",
						"/v1/orgs/{org_id}/fiscal/clients/revoke",
						"/v1/orgs/{org_id}/fiscal/cash/read",
						"/v1/orgs/{org_id}/fiscal/cash/movements",
						"/v1/orgs/{org_id}/fiscal/cash/history",
						"/v1/orgs/{org_id}/fiscal/cash/record",
						"/v1/orgs/{org_id}/fiscal/cash/compare",
						"/v1/orgs/{org_id}/fiscal/cash/reconcile",
						"/v1/orgs/{org_id}/fiscal/cash/terms",
						"/v1/orgs/{org_id}/fiscal/cash/schedule",
						"/v1/orgs/{org_id}/fiscal/cash/agenda",
						"/v1/orgs/{org_id}/fiscal/codes/search",
						"/v1/orgs/{org_id}/fiscal/journal/read",
						"/v1/orgs/{org_id}/fiscal/overview/read",
						"/v1/orgs/{org_id}/fiscal/products/read",
						"/v1/orgs/{org_id}/fiscal/products/save",
						"/v1/orgs/{org_id}/fiscal/parties/list",
						"/v1/orgs/{org_id}/fiscal/parties/read",
						"/v1/orgs/{org_id}/fiscal/parties/save",
						"/v1/orgs/{org_id}/fiscal/parties/erase",
						"/v1/orgs/{org_id}/fiscal/parties/draft",
						"/v1/orgs/{org_id}/fiscal/parties/choose",
						"/v1/orgs/{org_id}/fiscal/report/read",
						"/v1/orgs/{org_id}/fiscal/stock/history",
						"/v1/orgs/{org_id}/fiscal/stock/read",
						"/v1/orgs/{org_id}/fiscal/entries/post",
						"/v1/orgs/{org_id}/fiscal/establishments/default",
						"/v1/orgs/{org_id}/fiscal/establishments/read",
						"/v1/orgs/{org_id}/fiscal/drafts/create",
						"/v1/orgs/{org_id}/fiscal/drafts/goods-preview",
						"/v1/orgs/{org_id}/fiscal/drafts/preview",
						"/v1/orgs/{org_id}/fiscal/drafts/review",
						"/v1/orgs/{org_id}/fiscal/archive/list",
						"/v1/orgs/{org_id}/fiscal/archive/open",
						"/v1/orgs/{org_id}/fiscal/archive/hold",
						"/v1/orgs/{org_id}/fiscal/accountant/income",
						"/v1/orgs/{org_id}/fiscal/accountant/ageing",
						"/v1/orgs/{org_id}/fiscal/checkout/start",
						"/v1/orgs/{org_id}/expense-categories/list",
						"/v1/orgs/{org_id}/expense-categories/save",
						"/v1/orgs/{org_id}/expenses/{expense_id}/category/read",
						"/v1/orgs/{org_id}/expenses/{expense_id}/category/set",
						"/v1/orgs/{org_id}/expenses/{expense_id}/split/read",
						"/v1/orgs/{org_id}/expenses/{expense_id}/split/save",
						"/v1/orgs/{org_id}/approvals/policy/read",
						"/v1/orgs/{org_id}/approvals/policy/save",
						"/v1/orgs/{org_id}/advances/list",
						"/v1/orgs/{org_id}/advances/mine/list",
						"/v1/orgs/{org_id}/advances/give",
						"/v1/orgs/{org_id}/advances/{advance_id}/read",
						"/v1/orgs/{org_id}/advances/{advance_id}/settle",
						"/v1/orgs/{org_id}/advances/{advance_id}/return",
						"/v1/orgs/{org_id}/advances/{advance_id}/reverse",
						"/v1/orgs/{org_id}/budgets/overrun/read",
						"/v1/orgs/{org_id}/budgets/overrun/save",
						"/v1/orgs/{org_id}/budgets/lines/{line_id}/exceptions/list",
						"/v1/orgs/{org_id}/payables/list",
						"/v1/orgs/{org_id}/payables/expenses/list",
						"/v1/orgs/{org_id}/payables/create",
						"/v1/orgs/{org_id}/payables/{payable_id}/read",
						"/v1/orgs/{org_id}/payables/{payable_id}/pay",
						"/v1/orgs/{org_id}/payables/{payable_id}/reverse",
						"/v1/orgs/{org_id}/payables/{payable_id}/cancel",
						"/v1/orgs/{org_id}/fueling-imports/preview",
						"/v1/orgs/{org_id}/fueling-imports/confirm",
						"/v1/orgs/{org_id}/fueling-imports/list",
						"/v1/orgs/{org_id}/fueling-imports/{import_id}/read",
						"/v1/orgs/{org_id}/fueling-imports/{import_id}/reverse",
						"/v1/orgs/{org_id}/finance/periods/list",
						"/v1/orgs/{org_id}/finance/periods/{period}/read",
						"/v1/orgs/{org_id}/finance/periods/{period}/close",
						"/v1/orgs/{org_id}/finance/periods/{period}/reopen",
						"/v1/orgs/{org_id}/documents/uploads/create",
						"/v1/orgs/{org_id}/documents/{document_id}/content/upload",
						"/v1/orgs/{org_id}/documents/{document_id}/content/access",
						"/v1/orgs/{org_id}/documents/{document_id}/content/read",
						"/v1/orgs/{org_id}/documents/{document_id}/balance/read",
						"/v1/orgs/{org_id}/documents/{document_id}/amount/record",
						"/v1/orgs/{org_id}/documents/{document_id}/allocations/create",
						"/v1/orgs/{org_id}/documents/{document_id}/links/create",
						"/v1/orgs/{org_id}/documents/{document_id}/links/list",
						"/v1/orgs/{org_id}/documents/links/by-target",
						"/v1/orgs/{org_id}/sync/attachments",
						"/v1/orgs/{org_id}/reports/exports/request",
						"/v1/orgs/{org_id}/reports/exports/list",
						"/v1/orgs/{org_id}/reports/exports/{export_id}/read",
						"/v1/orgs/{org_id}/reports/exports/{export_id}/access",
						"/v1/orgs/{org_id}/reports/exports/{export_id}/content",
					} {
						if !mounted[http.MethodPost+" "+path] {
							t.Fatal("fleet or document contract route missing from complete production router", path)
						}
					}
					if err := apicontract.ValidateOrganizationRoutes(router, document); err != nil {
						t.Fatal("fully composed private route drift", err)
					}
					// Adding one unguarded entry to the full router must fail the same gate.
					router.Post("/v1/orgs/{org_id}/synthetic/unguarded", func(http.ResponseWriter, *http.Request) {})
					if err := apicontract.ValidateOrganizationRoutes(router, document); err == nil {
						t.Fatal("unguarded production route accepted")
					}
				} else {
					// Walk the complete router: no organization entry exists by default,
					// not only the sampled paths below.
					if mounted := organizationRoutes(t, router); len(mounted) != 0 {
						t.Fatal("default production router mounts organization routes", mounted)
					}
					probe := chi.NewRouter()
					probe.Mount("/", router)
					probe.Post("/v1/org-access/synthetic", func(http.ResponseWriter, *http.Request) {})
					if len(organizationRoutes(t, probe)) != 1 {
						t.Fatal("organization route walk missed a mounted entry")
					}
					for _, path := range []string{"/v1/org-access/organizations/create", "/v1/orgs/7b0e2a54-0000-4000-8000-000000000301/units/create", "/v1/orgs/7b0e2a54-0000-4000-8000-000000000301/units/7b0e2a54-0000-4000-8000-000000000801/read", "/v1/orgs/7b0e2a54-0000-4000-8000-000000000301/cost-centres/create", "/v1/orgs/7b0e2a54-0000-4000-8000-000000000301/cost-centres/code/read"} {
						w := httptest.NewRecorder()
						router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "https://company.example.invalid"+path, nil))
						if w.Code != 404 {
							t.Fatal("default production surface exposed", w.Code)
						}
					}
				}
				return stopped
			})
			if !observed || !errors.Is(err, stopped) {
				t.Fatal("did not reach full router checkpoint", err)
			}
		})
	}
}

func organizationRoutes(t *testing.T, router chi.Routes) []string {
	t.Helper()
	var mounted []string
	if err := chi.Walk(router, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if orgapi.IsOrganizationPath(path) {
			mounted = append(mounted, method+" "+path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return mounted
}
