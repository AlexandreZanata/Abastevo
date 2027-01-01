package enterprisesuite_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCompositionIsDefaultOffAndRequiresCompleteSource(t *testing.T) {
	router := chi.NewRouter()
	if err := enterprisesuite.Register(router, enterprisesuite.Options{}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/org-access/organizations/create", nil))
	if w.Code != 404 {
		t.Fatal("default surface exposed")
	}
	if err := enterprisesuite.Register(chi.NewRouter(), enterprisesuite.Options{Enabled: true, Origin: "https://company.example.invalid", CursorSecret: make([]byte, 32)}); err == nil {
		t.Fatal("missing runtime pool accepted")
	}
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := enterprisesuite.Register(chi.NewRouter(), enterprisesuite.Options{Enabled: true, Origin: "https://company.example.invalid", Pool: pool}); err == nil {
		t.Fatal("missing privacy key accepted")
	}
	if err := enterprisesuite.Register(chi.NewRouter(), enterprisesuite.Options{Enabled: true, Origin: "http://company.example.invalid", CursorSecret: make([]byte, 32), Pool: pool}); err == nil {
		t.Fatal("insecure origin accepted")
	}
}

// EMP-RPT-001: export queue handlers exist only for an enabled, complete
// composition, and a missing format registry or storage refuses nothing silently.
func TestExportHandlersRequireTheEnabledComposition(t *testing.T) {
	if handlers, err := enterprisesuite.ExportHandlers(enterprisesuite.Options{}); err != nil || len(handlers) != 0 {
		t.Fatal("disabled composition produced export handlers", err)
	}
	if _, err := enterprisesuite.ExportHandlers(enterprisesuite.Options{Enabled: true, Origin: "https://company.example.invalid", CursorSecret: make([]byte, 32)}); err == nil {
		t.Fatal("export handlers without a runtime pool")
	}
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	handlers, err := enterprisesuite.ExportHandlers(enterprisesuite.Options{Enabled: true, Origin: "https://company.example.invalid", CursorSecret: make([]byte, 32), Pool: pool})
	if err != nil || len(handlers) != 2 || handlers[0].Kind() != "org-export-build" || handlers[1].Kind() != "org-export-cleanup" {
		t.Fatal("export handlers", err)
	}
}

// B-BR-FIS-190: closed, no Fiscal route exists, with or without a billing
// service; open, the same requests reach their own refusals.
func TestFiscalRoutesFollowTheirOwnSwitch(t *testing.T) {
	const origin = "https://company.example.invalid"
	pool, err := pgxpool.New(t.Context(), "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	paths := func(open bool) (panel, signed []string) {
		router := chi.NewRouter()
		if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Fiscal: open, FiscalBilling: noBilling{},
			Origin: origin, CursorSecret: make([]byte, 32), Pool: pool}); err != nil {
			t.Fatal(err)
		}
		if err := chi.Walk(router, func(_, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if strings.HasPrefix(path, "/v1/fiscal/") {
				signed = append(signed, path)
			} else if strings.Contains(path, "/fiscal/") {
				panel = append(panel, path)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/v1/orgs/10000000-0000-4000-8000-000000000001/fiscal/overview/read",
			"/v1/fiscal/organizations/10000000-0000-4000-8000-000000000001/overview/read"} {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader("{}")))
			if (w.Code == http.StatusNotFound) == open {
				t.Errorf("open %t: %s answered %d", open, path, w.Code)
			}
		}
		return panel, signed
	}
	if panel, signed := paths(false); len(panel)+len(signed) != 0 {
		t.Fatal("closed Fiscal still mounts", panel, signed)
	}
	if panel, signed := paths(true); len(panel) == 0 || len(signed) == 0 {
		t.Fatal("open Fiscal is missing routes", len(panel), len(signed))
	}
}

type noBilling struct{ fiscal.Billing }
