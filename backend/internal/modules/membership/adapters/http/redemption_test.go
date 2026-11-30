package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	pg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
	"strings"
	"testing"
)

// BR-IDN-011: the unknown-locator limiter never runs without a client address
// resolver, so a composition cannot fall back to one shared proxy bucket.
func TestRedemptionRoutesRequireTheClientAddressResolver(t *testing.T) {
	admit := func(context.Context, app.EmployeeActor, string) error { return nil }
	if e := RegisterRedemption(chi.NewRouter(), true, &pg.RedemptionStore{}, company.Handler{}, orgapi.Gateway{}, access.Authorization{}, nil, admit, nil); !errors.Is(e, app.ErrRegisterUnavailable) {
		t.Fatal("redemption routes without a client resolver", e)
	}
}

func TestRedemptionDTORejectsAuthorityAndAmbiguousConsent(t *testing.T) {
	for _, raw := range []string{`{}`, `{"code":"synthetic","code":"other"}`, `{"Code":"synthetic"}`, `{"code":null}`, `{"code":"synthetic","account_id":"foreign"}`, `{"code":"synthetic","family_id":"foreign"}`} {
		var v previewRequest
		if httpapi.DecodeJSON([]byte(raw), &v) == nil {
			t.Fatal("ambiguous preview accepted")
		}
	}
	raw := []byte(`{"schema_version":1,"operation_id":"7b0e2a54-0000-4000-8000-000000001010","code":"synthetic-private-code","consent":true,"consent_digest":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}`)
	var v acceptRequest
	if e := httpapi.DecodeJSON(raw, &v); e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(v)
	for _, value := range []string{string(encoded), fmt.Sprintf("%+v %#v", v, v)} {
		if strings.Contains(value, "synthetic-private-code") || strings.Contains(value, "dddddddd") {
			t.Fatal("credential formatting disclosure")
		}
	}
}
