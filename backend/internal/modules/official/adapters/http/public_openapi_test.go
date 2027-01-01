package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
)

// publicOpenAPIFile keeps the order of the file. Only the head is written by
// hand; paths and components come from the contract.
type publicOpenAPIFile struct {
	OpenAPI      string                    `json:"openapi"`
	Info         json.RawMessage           `json:"info"`
	ExternalDocs json.RawMessage           `json:"externalDocs"`
	Servers      json.RawMessage           `json:"servers"`
	Paths        map[string]any            `json:"paths"`
	Components   map[string]map[string]any `json:"components"`
}

// published lists what the file may describe. A list of stations or the history
// of one belongs to the commercial API.
var published = []string{"/v1/public/fuel-prices"}

func generic(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// follow calls visit for each component that value refers to.
func follow(value any, visit func(ref string)) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if ref, ok := item.(string); ok && key == "$ref" {
				visit(ref)
			}
			follow(item, visit)
		}
	case []any:
		for _, item := range v {
			follow(item, visit)
		}
	}
}

// TestPublicOpenAPIIsACopyOfTheContract fails on any difference between the
// published operation and the contract. After an intended change, run it with
// ANPFUEL_PUBLIC_OPENAPI_WRITE=1 and review the difference.
func TestPublicOpenAPIIsACopyOfTheContract(t *testing.T) {
	document := publicContract(t)
	var file publicOpenAPIFile
	if err := json.Unmarshal(publicOpenAPI, &file); err != nil {
		t.Fatal(err)
	}
	file.Paths, file.Components = map[string]any{}, map[string]map[string]any{}
	components := generic(t, document.Components).(map[string]any)
	var visit func(ref string)
	visit = func(ref string) {
		kind, name, ok := strings.Cut(strings.TrimPrefix(ref, "#/components/"), "/")
		group, _ := components[kind].(map[string]any)
		if !ok || group[name] == nil {
			t.Fatalf("unknown reference %s", ref)
		}
		if file.Components[kind][name] != nil {
			return
		}
		if file.Components[kind] == nil {
			file.Components[kind] = map[string]any{}
		}
		file.Components[kind][name] = group[name]
		follow(group[name], visit)
	}
	for _, path := range published {
		item := document.Paths.Value(path)
		if item == nil {
			t.Fatalf("%s is not in the contract", path)
		}
		file.Paths[path] = generic(t, item)
		follow(file.Paths[path], visit)
	}
	var want bytes.Buffer
	encoder := json.NewEncoder(&want)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(file); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("ANPFUEL_PUBLIC_OPENAPI_WRITE") == "1" {
		if err := os.WriteFile("public_openapi.json", want.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Skip("wrote the public contract; review the difference")
	}
	if !bytes.Equal(publicOpenAPI, want.Bytes()) {
		t.Fatal("public_openapi.json differs from contracts/openapi/v1.yaml; run this test with ANPFUEL_PUBLIC_OPENAPI_WRITE=1")
	}
}

func TestPublicOpenAPIDescribesOnlyTheAnonymousAnswer(t *testing.T) {
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromData(publicOpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	if err := document.Validate(loader.Context); err != nil {
		t.Fatal(err)
	}
	if document.OpenAPI != "3.1.0" || len(document.Servers) != 1 || document.Servers[0].URL != "https://api.abastevo.com.br" {
		t.Errorf("version %s, servers %+v", document.OpenAPI, document.Servers)
	}
	if document.Paths.Len() != len(published) || len(document.Components.SecuritySchemes) != 0 || document.Info.License != nil {
		t.Errorf("paths %v, credentials %v, license %v", document.Paths.InMatchingOrder(), document.Components.SecuritySchemes, document.Info.License)
	}
	if !strings.Contains(document.Info.Description, "amostra e não cobre todos os postos") {
		t.Errorf("the file does not say that the survey is a sample: %s", document.Info.Description)
	}
	f := newFuelAnswers(sorrisoReader(7), true)
	for _, path := range published {
		item := document.Paths.Value(path)
		if item == nil {
			t.Fatalf("%s is not described", path)
		}
		operations := item.Operations()
		operation := operations[http.MethodGet]
		if len(operations) != 1 || operation == nil {
			t.Fatalf("%s: %v", path, operations)
		}
		if operation.OperationID == "" || operation.Summary == "" || operation.Description == "" || operation.Security == nil || len(*operation.Security) != 0 {
			t.Errorf("%s is not described as an anonymous read", path)
		}
		query := url.Values{}
		for _, parameter := range operation.Parameters {
			if parameter.Value.Required {
				query.Set(parameter.Value.Name, parameter.Value.Example.(string))
			}
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"?"+query.Encode(), nil))
		var body any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s?%s: %d %v", path, query.Encode(), w.Code, err)
		}
		schema := operation.Responses.Value("200").Value.Content.Get("application/json").Schema.Value
		if err := schema.VisitJSON(body); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if err := schema.VisitJSON(schema.Example); err != nil {
			t.Errorf("%s: the example departs from its schema: %v", path, err)
		}
		answer, example := body.(map[string]any), schema.Example.(map[string]any)
		for _, name := range []string{"method", "notice"} {
			if example[name] != answer[name] {
				t.Errorf("%s: the example says %q in %s, the answer %q", path, example[name], name, answer[name])
			}
		}
		for _, name := range []string{"min_brl", "max_brl", "stations"} {
			if text := schema.Properties[name].Value.Description; !strings.Contains(text, "surveyed stations") {
				t.Errorf("%s: %s does not say that the survey is a sample: %q", path, name, text)
			}
		}
	}
}

func TestPublicOpenAPIIsServedWithoutTheDatabase(t *testing.T) {
	get := func(router *chi.Mux, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/public/openapi.json", nil)
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	reader := sorrisoReader(7)
	router := newFuelAnswers(reader, true).router
	first := get(router, "")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || first.Header().Get("Content-Type") != "application/json" || first.Header().Get("Cache-Control") != "public, max-age=3600" ||
		tag == "" || !bytes.Equal(first.Body.Bytes(), publicOpenAPI) {
		t.Fatalf("%d %v", first.Code, first.Header())
	}
	if again := get(router, tag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("known file: %d", again.Code)
	}
	if resolves, reads := reader.counts(); resolves+reads != 0 {
		t.Errorf("the file reached storage: %d %d", resolves, reads)
	}
	if off := get(newFuelAnswers(reader, false).router, ""); off.Code != http.StatusNotFound || off.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("turned off: %d", off.Code)
	}
}
