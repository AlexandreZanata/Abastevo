package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

const (
	account     = "11111111-1111-4111-8111-111111111111"
	family      = "22222222-2222-4222-8222-222222222222"
	contributor = "33333333-3333-4333-8333-333333333333"
	key         = "44444444-4444-4444-8444-444444444444"
	operation   = "55555555-5555-4555-8555-555555555555"
	proof       = `"family_id":"` + family + `","access_token":"synthetic-access"`
)

// probe records what reached the use cases.
type probe struct {
	calls   []string
	who     app.Principal
	err     error
	entries int
}

func (p *probe) hit(who app.Principal, format string, args ...any) error {
	p.who = who
	p.calls = append(p.calls, fmt.Sprintf(format, args...))
	return p.err
}

func (p *probe) Wallet(_ context.Context, who app.Principal) (app.Wallet, error) {
	return app.Wallet{}, p.hit(who, "wallet")
}

func (p *probe) Ledger(_ context.Context, who app.Principal, before int64, limit int) ([]app.LedgerEntry, error) {
	entries := make([]app.LedgerEntry, 0, limit)
	for i := range min(limit, p.entries) {
		entries = append(entries, app.LedgerEntry{Sequence: int64(100 - i), Kind: app.KindEarn})
	}
	return entries, p.hit(who, "ledger %d %d", before, limit)
}

func (p *probe) Join(_ context.Context, who app.Principal, installation, terms string) (app.Membership, error) {
	return app.Membership{Joined: true}, p.hit(who, "join %s %s", installation, terms)
}

func (p *probe) Leave(_ context.Context, who app.Principal) (app.Membership, error) {
	return app.Membership{}, p.hit(who, "leave")
}

func (p *probe) SetGuardian(_ context.Context, who app.Principal, show bool) (app.Membership, error) {
	return app.Membership{ShowGuardian: show}, p.hit(who, "guardian %v", show)
}

func (p *probe) Redeem(_ context.Context, who app.Principal, operationID, offer string) (app.Redemption, error) {
	return app.Redemption{OperationID: operationID}, p.hit(who, "redeem %s %s", operationID, offer)
}

func newHandler(service *probe) Handler {
	return Handler{
		Service: service,
		Sessions: func(_ context.Context, f, access string) (string, error) {
			if f != family || access != "synthetic-access" {
				return "", domain.ErrUnauthorized
			}
			return account, nil
		},
		SignedOwner: func(r *http.Request, owner string) (string, string, error) {
			// The signature covers the exact body that the client sent.
			raw, err := io.ReadAll(r.Body)
			if err != nil || owner != account || r.Header.Get("Signature") != "valid" || !strings.HasPrefix(string(raw), "{ ") {
				return "", "", domain.ErrUnauthorized
			}
			return contributor, key, nil
		},
		Quota: func(context.Context, string) error { return nil },
	}
}

func post(h Handler, route, body, signature string) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	h.RegisterRoutes(router)
	r := httptest.NewRequest(http.MethodPost, "/v1/coins/"+route, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Signature", signature)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

// valid is one accepted body for each route and the call that it makes.
var valid = map[string]struct {
	signed     bool
	body, call string
}{
	"wallet":   {false, `{ ` + proof + `}`, "wallet"},
	"ledger":   {false, `{ ` + proof + `,"limit":5,"before":9}`, "ledger 9 6"},
	"join":     {true, `{ ` + proof + `,"installation_id":"` + operation + `","terms_version":"coins-terms-v1"}`, "join " + operation + " coins-terms-v1"},
	"leave":    {true, `{ ` + proof + `}`, "leave"},
	"settings": {true, `{ ` + proof + `,"show_guardian":false}`, "guardian false"},
	"redeem":   {true, `{ ` + proof + `,"operation_id":"` + operation + `","offer":"premium-7d"}`, "redeem " + operation + " premium-7d"},
}

func TestRoutesNeedTheirProofAndAreNeverCached(t *testing.T) {
	for route, c := range valid {
		t.Run(route, func(t *testing.T) {
			service := &probe{}
			w := post(newHandler(service), route, c.body, "valid")
			if w.Code != http.StatusOK || !reflect.DeepEqual(service.calls, []string{c.call}) {
				t.Fatalf("%d %v: %s", w.Code, service.calls, w.Body)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" {
				t.Fatalf("headers: %v", w.Header())
			}
			want := app.Principal{AccountID: account, FamilyID: family}
			if c.signed {
				want.ContributorID, want.KeyID = contributor, key
			}
			if service.who != want {
				t.Fatalf("principal: %+v", service.who)
			}

			service = &probe{}
			for name, attempt := range map[string]struct {
				body, signature string
				status          int
			}{
				"stolen session":  {strings.Replace(c.body, "synthetic-access", "other", 1), "valid", 401},
				"foreign account": {strings.Replace(c.body, "{ ", `{ "account_id":"`+account+`",`, 1), "valid", 400},
				"duplicate field": {strings.Replace(c.body, "{ ", `{ "access_token":"x",`, 1), "valid", 400},
				"no family":       {strings.Replace(c.body, family, "x", 1), "valid", 400},
				"not an object":   {`[]`, "valid", 400},
				"large body":      {strings.Replace(c.body, "{ ", "{ "+strings.Repeat(" ", maxBody), 1), "valid", 400},
			} {
				if w := post(newHandler(service), route, attempt.body, attempt.signature); w.Code != attempt.status || len(service.calls) != 0 || w.Header().Get("Cache-Control") != "no-store" {
					t.Errorf("%s: %d %v", name, w.Code, service.calls)
				}
			}
			if w := post(newHandler(service), route, c.body, "forged"); c.signed && (w.Code != 401 || len(service.calls) != 0 || !strings.Contains(w.Body.String(), `"coins.auth-required"`)) {
				t.Errorf("forged signature: %d %v", w.Code, service.calls)
			}
		})
	}
}

func TestInvalidCommandsNeverReachTheProofs(t *testing.T) {
	service := &probe{}
	h := newHandler(service)
	h.Sessions = func(context.Context, string, string) (string, error) {
		t.Error("a bad shape reached the session")
		return "", domain.ErrUnauthorized
	}
	for route, bodies := range map[string][]string{
		"ledger":   {`"limit":0`, `"limit":101`, `"before":0`, `"before":-1`},
		"join":     {`"installation_id":"phone","terms_version":"v1"`, `"installation_id":"00000000-0000-0000-0000-000000000000","terms_version":"v1"`, `"installation_id":"` + operation + `"`},
		"settings": {`"show_guardian":null`, `"show_guardian":"yes"`},
		"redeem":   {`"operation_id":"1","offer":"premium-7d"`, `"operation_id":"` + operation + `","offer":"gold"`, `"offer":"premium-7d"`},
	} {
		for _, body := range bodies {
			if w := post(h, route, `{ `+proof+`,`+body+`}`, "valid"); w.Code != 400 || !strings.Contains(w.Body.String(), `"coins.invalid"`) {
				t.Errorf("%s %s: %d %s", route, body, w.Code, w.Body)
			}
		}
	}
}

// The codes are the contract with the app.
func TestStableErrorCodes(t *testing.T) {
	refused := func(reason domain.ExchangeReason) error { return &app.ExchangeRefusal{Reason: reason} }
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrInvalid, 400, "invalid"},
		{domain.ErrUnauthorized, 401, "auth-required"},
		{domain.ErrOff, 503, "off"},
		{fmt.Errorf("%w (sqlstate 40001)", domain.ErrUnavailable), 503, "unavailable"},
		{errors.New("password=secret"), 503, "unavailable"},
		{domain.ErrDeviceInUse, 409, "device-in-use"},
		{domain.ErrTermsOutdated, 409, "terms-outdated"},
		{domain.ErrNotJoined, 409, "not-joined"},
		{domain.ErrConflict, 409, "conflict"},
		{refused(domain.ExchangeSuspended), 409, "suspended"},
		{refused(domain.ExchangeFirst), 409, "first-exchange"},
		{refused(domain.ExchangeBalance), 409, "insufficient"},
		{refused(domain.ExchangePremiumActive), 409, "premium-active"},
		{refused(domain.ExchangeBankFull), 409, "premium-bank-full"},
		{refused("new-reason"), 503, "unavailable"},
	} {
		w := post(newHandler(&probe{err: c.err}), "redeem", valid["redeem"].body, "valid")
		if w.Code != c.status || !strings.Contains(w.Body.String(), `"code":"coins.`+c.code+`"`) || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "sqlstate") {
			t.Errorf("%v: %d %s", c.err, w.Code, w.Body)
		}
	}
}

func TestQuotaRefusesOnlyTheProvenAccount(t *testing.T) {
	service, spent := &probe{}, 0
	h := newHandler(service)
	h.Quota = func(_ context.Context, id string) error {
		spent++
		if id != account {
			t.Errorf("quota of %s", id)
		}
		return &QuotaError{RetryAfter: 90*time.Second + time.Millisecond}
	}
	if w := post(h, "leave", valid["leave"].body, "forged"); w.Code != 401 || spent != 0 {
		t.Fatalf("a forged request used the quota: %d %d", w.Code, spent)
	}
	if w := post(h, "leave", valid["leave"].body, "valid"); w.Code != 429 || w.Header().Get("Retry-After") != "91" || !strings.Contains(w.Body.String(), `"coins.quota"`) || len(service.calls) != 0 {
		t.Fatalf("quota: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := post(h, "wallet", valid["wallet"].body, ""); w.Code != 200 || spent != 1 {
		t.Fatalf("a read used the quota: %d %d", w.Code, spent)
	}
}

func TestMissingDependenciesFailClosed(t *testing.T) {
	for name, change := range map[string]func(*Handler){
		"service": func(h *Handler) { h.Service = nil }, "sessions": func(h *Handler) { h.Sessions = nil },
		"signature": func(h *Handler) { h.SignedOwner = nil }, "quota": func(h *Handler) { h.Quota = nil },
	} {
		service := &probe{}
		h := newHandler(service)
		change(&h)
		if w := post(h, "join", valid["join"].body, "valid"); w.Code != 503 || len(service.calls) != 0 {
			t.Errorf("%s: %d %v", name, w.Code, service.calls)
		}
	}
	h := newHandler(&probe{})
	h.Sessions = func(context.Context, string, string) (string, error) { return "", domain.ErrUnavailable }
	if w := post(h, "wallet", valid["wallet"].body, ""); w.Code != 503 {
		t.Errorf("an outage must not sign the driver out: %d", w.Code)
	}
}

func TestLedgerPagesBySequence(t *testing.T) {
	service := &probe{entries: 3}
	w := post(newHandler(service), "ledger", `{ `+proof+`,"limit":2}`, "")
	if body := w.Body.String(); w.Code != 200 || !strings.HasSuffix(body, `"next_before":99}`) || strings.Count(body, `"sequence"`) != 2 {
		t.Fatalf("page: %s", w.Body)
	}
	service.entries = 0
	if w := post(newHandler(service), "ledger", `{ `+proof+`}`, ""); w.Body.String() != `{"items":[],"next_before":null}` || service.calls[1] != "ledger 0 21" {
		t.Fatalf("empty page: %s %v", w.Body, service.calls)
	}
}
