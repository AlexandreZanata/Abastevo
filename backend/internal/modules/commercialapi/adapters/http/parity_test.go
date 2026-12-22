package http_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	apihttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters/http"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

func TestCommercialOpenAPIParityAndSandbox(t *testing.T) {
	specPath, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", "..", "contracts", "openapi", "commercial-v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load commercial-v1.yaml: %v", err)
	}
	var specRoutes []string
	for path, item := range doc.Paths.Map() {
		if item.Get != nil {
			specRoutes = append(specRoutes, "GET "+path)
		}
		if item.Post != nil {
			specRoutes = append(specRoutes, "POST "+path)
		}
	}
	slices.Sort(specRoutes)

	r := chi.NewRouter()
	h := apihttp.DataHandler{
		Store:          &adapters.Store{},
		Reader:         &adapters.DataReader{},
		Limiter:        adapters.NewTokenBucket(128, nil),
		SandboxLimiter: adapters.NewTokenBucket(128, nil),
		CursorSecret:   []byte("0123456789abcdef0123456789abcdef"),
		SandboxPerMin:  60,
	}
	h.RegisterRoutes(r)

	var actualRoutes []string
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		actualRoutes = append(actualRoutes, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(actualRoutes)

	if !slices.Equal(specRoutes, actualRoutes) {
		t.Fatalf("OpenAPI commercial-v1.yaml drift!\nspec:   %v\nactual: %v", specRoutes, actualRoutes)
	}

	// Verify sandbox works anonymously and enforces attribution & sandbox label.
	req := httptest.NewRequest(http.MethodGet, "/v1/data/sandbox/stations", nil)
	req.RemoteAddr = "198.51.100.10:12345"
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sandbox":true`) {
		t.Fatalf("sandbox stations unexpected response: %d %s", rec.Code, rec.Body.String())
	}

	// Verify protected endpoint rejects missing Authorization header cleanly.
	req2 := httptest.NewRequest(http.MethodGet, "/v1/data/stations", nil)
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized || !strings.Contains(rec2.Body.String(), `"api.unauthorized"`) {
		t.Fatalf("missing bearer must return 401 api.unauthorized, got %d %s", rec2.Code, rec2.Body.String())
	}
}
