package http

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// A partner can copy a complete first request from each operation. The example
// may contain only declared path and query values. Credentials, conditional
// headers and cursors belong to the caller, never to a downloadable example.
func commercialExampleURL(t *testing.T, pattern string, op *openapi3.Operation) string {
	t.Helper()
	example, ok := op.Extensions["x-abastevo-example"].(map[string]any)
	if !ok {
		t.Fatal("missing x-abastevo-example object")
	}
	path := pattern
	query := url.Values{}
	used := 0
	for _, ref := range op.Parameters {
		p := ref.Value
		value, present := example[p.Name]
		if !present {
			if p.Required {
				t.Fatalf("missing required %s parameter %s", p.In, p.Name)
			}
			continue
		}
		if p.Name == "cursor" || p.In != "path" && p.In != "query" {
			t.Fatalf("unexpected %s parameter %s", p.In, p.Name)
		}
		if value == nil || value == "" {
			t.Fatalf("empty value for %s", p.Name)
		}
		if err := p.Schema.Value.VisitJSON(value, openapi3.EnableFormatValidation()); err != nil {
			t.Fatalf("%s: %v", p.Name, err)
		}
		if p.Example != value {
			t.Fatalf("parameter.example for %s must match the operation", p.Name)
		}
		text := fmt.Sprint(value)
		if p.In == "path" {
			path = strings.ReplaceAll(path, "{"+p.Name+"}", url.PathEscape(text))
		} else {
			query.Set(p.Name, text)
		}
		used++
	}
	if used != len(example) || strings.ContainsAny(path, "{}") {
		t.Fatal("undeclared parameter or unresolved path")
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return path
}

func TestCommercialRequestExamples(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../../../contracts/openapi/commercial-v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	DataHandler{}.RegisterRoutes(r)
	roads := roadRouter(t)
	for pattern, item := range doc.Paths.Map() {
		t.Run(item.Get.OperationID, func(t *testing.T) {
			target := commercialExampleURL(t, pattern, item.Get)
			route := chi.NewRouteContext()
			path, _, _ := strings.Cut(target, "?")
			if !r.Match(route, http.MethodGet, path) || route.RoutePattern() != pattern {
				t.Fatalf("sample path does not resolve to %s", pattern)
			}
			want := http.StatusUnauthorized
			if strings.HasPrefix(pattern, "/v1/data/sandbox/") {
				want = http.StatusOK
			}
			if got := ask(r, target).Code; got != want {
				t.Fatalf("anonymous example: got %d, want %d", got, want)
			}
			// Exercise the real route calculators and snapshot without a key.
			if slices.Contains(item.Get.Tags, "Road costs") {
				if got := ask(roads, strings.TrimPrefix(target, "/v1/data")).Code; got != http.StatusOK {
					t.Fatalf("road example returned %d", got)
				}
			}
		})
	}
}
