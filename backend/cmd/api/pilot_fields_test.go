package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

// jsonFields collects every field name a request type accepts, at any depth.
func jsonFields(t reflect.Type, into map[string]bool, seen map[reflect.Type]bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	for field := range t.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" || (!field.IsExported() && !field.Anonymous) {
			continue
		}
		if name != "" {
			into[name] = true
		}
		jsonFields(field.Type, into, seen)
	}
}

// A company pilot promises no contact data, personal documents, photos or
// location. Every field a write accepts is therefore classified: private ones
// in orgapi, the others in testdata/pilot_open_fields.txt. A new field fails
// here until someone decides on which side it belongs.
func TestEveryCompanyWriteFieldIsClassifiedForPilots(t *testing.T) {
	setInventoryEnvironment(t)
	raw, err := os.ReadFile(filepath.Join("testdata", "pilot_open_fields.txt"))
	if err != nil {
		t.Fatal(err)
	}
	open := strings.Fields(string(raw))
	stopped := errors.New("pilot field checkpoint")
	err = runWithRouterCheck(func(router chi.Router) error {
		fields := map[string]bool{}
		writes := 0
		if err := chi.Walk(router, func(_, path string, handler http.Handler, _ ...func(http.Handler) http.Handler) error {
			guarded, ok := handler.(orgapi.PilotDescriptor)
			if !ok {
				return nil
			}
			if !guarded.RestrictsPilots() {
				t.Errorf("%s ignores the pilot restriction", path)
			}
			if handler.(orgapi.Descriptor).OrganizationRule().Write {
				writes++
				jsonFields(guarded.RequestType(), fields, map[reflect.Type]bool{})
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if writes < 60 {
			t.Fatalf("only %d company writes were inspected", writes)
		}
		var missing []string
		for name := range fields {
			if orgapi.PilotPrivate(name) == slices.Contains(open, name) {
				missing = append(missing, name)
			}
		}
		slices.Sort(missing)
		if len(missing) > 0 {
			t.Errorf("classify these fields exactly once:\n%s", strings.Join(missing, "\n"))
		}
		for _, name := range open {
			if !fields[name] {
				t.Errorf("%s is listed as open but no write accepts it", name)
			}
		}
		return stopped
	})
	if !errors.Is(err, stopped) {
		t.Fatal("router checkpoint not reached", err)
	}
}
