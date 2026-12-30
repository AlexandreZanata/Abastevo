package http

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

type fiscalPages struct {
	app.Operations
	calls int
}

func (f *fiscalPages) CashRead(_ context.Context, _ app.Principal, in app.CashQuery, pos app.CashPosition) (app.CashOverview, error) {
	f.calls++
	if pos.Revision != 0 && pos.Revision != 42 {
		return app.CashOverview{}, app.ErrInvalid
	}
	return app.CashOverview{Month: in.Month, CashPage: app.CashPage{More: pos.Revision == 0, Next: app.CashPosition{Revision: 42}}}, nil
}

func TestFiscalMachineCursorBindings(t *testing.T) {
	const first = "71d5d342-d450-464f-890a-52cefeac8223"
	const second = "71d5d342-d450-464f-890a-52cefeac8224"
	scope := func(raw string) kernel.OrgScope {
		id, err := kernel.ParseOrgID(raw)
		if err != nil {
			t.Fatal(err)
		}
		s, err := kernel.NewOrgScope(id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	pages := new(fiscalPages)
	secret := bytes.Repeat([]byte{42}, 32)
	req := app.SignedRequest{Action: "cash/read", Origin: "https://example.test", Scope: scope(first), Body: []byte(`{"month":"2027-01"}`)}
	req.Proof.Client = second
	read := func(r app.SignedRequest) (any, error) {
		return invoke(t.Context(), pages, app.Principal{Scope: r.Scope}, r, secret)
	}
	out, err := read(req)
	if err != nil {
		t.Fatal(err)
	}
	page := out.(app.CashOverview)
	if !page.More || page.Cursor == "" {
		t.Fatal("missing machine cursor")
	}
	req.Body = []byte(fmt.Sprintf(`{"month":"2027-01","cursor":%q}`, page.Cursor))
	if out, err = read(req); err != nil || out.(app.CashOverview).More || out.(app.CashOverview).Cursor != "" {
		t.Fatal("cursor lost")
	}
	for _, edit := range []func(*app.SignedRequest){
		func(r *app.SignedRequest) { r.Scope = scope(second) },
		func(r *app.SignedRequest) { r.Proof.Client = first },
		func(r *app.SignedRequest) { r.Origin = "https://other.example.test" },
		func(r *app.SignedRequest) { r.Body = bytes.Replace(r.Body, []byte("2027-01"), []byte("2027-02"), 1) },
		// B-BR-FIS-202. A page of one establishment never continues another.
		func(r *app.SignedRequest) {
			r.Body = bytes.Replace(r.Body, []byte("{"), []byte(`{"establishment_id":"`+first+`",`), 1)
		},
		func(r *app.SignedRequest) {
			r.Action = "overview/read"
			r.Body = []byte(fmt.Sprintf(`{"cursor":%q}`, page.Cursor))
		},
		func(r *app.SignedRequest) {
			r.Body = []byte(fmt.Sprintf(`{"month":"2027-01","cursor":%q}`, strings.Repeat("x", 2049)))
		},
	} {
		modified := req
		edit(&modified)
		if _, err := read(modified); !errors.Is(err, orgapi.Malformed) {
			t.Fatal("unbound cursor accepted")
		}
	}
	if pages.calls != 2 {
		t.Fatal("invalid cursor reached a read")
	}
}

// B-BR-FIS-115 and 238. Only the quota refusal carries the meter and the end of the key.
func TestFiscalMachineRefusals(t *testing.T) {
	quota := app.QuotaRefusal{Usage: app.Usage{Limit: 25000, Used: 25000, TermEnd: 1_800_003_600}, Now: 1_800_000_000, KeyEnd: 1_800_100_000}
	for _, test := range []struct {
		err    error
		status int
		code   string
	}{
		{app.ErrRate, 429, "RATE_LIMITED"}, {quota, 429, "QUOTA_EXCEEDED"},
		{capability.ErrUnavailable, 503, "UNAVAILABLE"}, {capability.ErrEntitlementRequired, 403, "FORBIDDEN"},
		{app.ErrMissing, 404, "NOT_FOUND"}, {app.ErrPeriodLocked, 409, "PERIOD_LOCKED"},
		{errors.New("synthetic private detail"), 503, "UNAVAILABLE"}, {app.ErrQuota, 503, "UNAVAILABLE"},
	} {
		w := httptest.NewRecorder()
		machineError(w, test.err)
		if w.Code != test.status || strings.TrimSpace(w.Body.String()) != `{"code":"`+test.code+`"}` || (w.Header().Get("Retry-After") == "60") != (test.err == app.ErrRate) {
			t.Fatalf("unbounded refusal for %s", test.code)
		}
		meter := []string{w.Header().Get("X-Fiscal-Limit"), w.Header().Get("X-Fiscal-Used"), w.Header().Get("X-Fiscal-Term-End"), w.Header().Get("X-Fiscal-Key-End")}
		want := []string{"", "", "", ""}
		if test.err == error(quota) {
			want = []string{"25000", "25000", "1800003600", "1800100000"}
			if w.Header().Get("Retry-After") != "3600" {
				t.Error("missing quota wait", w.Header().Get("Retry-After"))
			}
		}
		if !slices.Equal(meter, want) {
			t.Errorf("meter for %s: %v", test.code, meter)
		}
	}
}
