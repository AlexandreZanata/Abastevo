//go:build integration

package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	adminpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	guard "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	auth "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const (
	partner  = "20000000-0000-4000-8000-000000000001"
	buyer    = "20000000-0000-4000-8000-000000000002"
	checkout = "20000000-0000-4000-8000-000000000003"
	origin   = "https://admin.example.test"
	code     = "LOCAL-7"
)

func parallel(n int, work func() error) error {
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Go(func() { errs <- work() })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func TestAffiliateAdminAttributionAndCommissions(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	runtime := f.ScriptRuntimePool(t, role, secret, 10)
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.Admin.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-partner','active'),($2,'synthetic-buyer','active')", partner, buyer)
	exec("INSERT INTO pauta_checkouts(id,account_id,live,price,payment_link) VALUES ($1,$2,false,'test','test')", checkout, buyer)
	key := auth.KeyPrefix + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	hash := auth.HashKey(key)
	adminStore := adminpg.NewStore(runtime)
	service := &admin.Service{Store: adminStore, Keys: []auth.ConfiguredKey{{Hash: hash, Fingerprint: auth.Fingerprint(hash)}}}
	guardHandler := &guard.Handler{Service: service, Origin: origin, AllowedCIDRs: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, ClientIP: func(r *http.Request) (string, error) { return r.RemoteAddr, nil }}
	login, err := service.Login(ctx, key, auth.HashKey("synthetic"), "test")
	if err != nil {
		t.Fatal(err)
	}
	router := func(enabled bool) chi.Router {
		r := chi.NewRouter()
		r.Use(guardHandler.AdminMiddleware()...)
		Admin{Guard: guardHandler, Enabled: enabled}.RegisterRoutes(r)
		return r
	}
	enabled, disabled := router(true), router(false)
	request := func(method, path, body string, id int) *http.Request {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "192.0.2.22"
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Admin-CSRF", login.CSRFToken)
		req.Header.Set("Idempotency-Key", fmt.Sprintf("00000000-1111-4333-8111-%012d", id))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "__Host-abv_admin", Value: login.Token})
		return req
	}
	send := func(r chi.Router, req *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s status=%d expected=%d body=%s", req.Method, req.URL.Path, w.Code, want, w.Body.String())
		}
		return w
	}
	post := func(revision, rate, id int, active bool) *http.Request {
		return request("POST", adminPath, fmt.Sprintf(`{"partner_id":"%s","code":"%s","bps":%d,"active":%t,"revision":%d,"reason":"synthetic affiliate review"}`, partner, code, rate, active, revision), id)
	}
	page := func(r chi.Router, query string) app.Page {
		t.Helper()
		w := send(r, request("GET", adminPath+query, "", 0), 200)
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), buyer) || strings.Contains(w.Body.String(), "in_test") {
			t.Fatal("unsafe summary")
		}
		var result app.Page
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if p := page(disabled, ""); p.Enabled || len(p.Items) != 0 {
		t.Fatal("enabled by default")
	}
	send(disabled, post(0, 1000, 1, true), 404)
	r := post(0, 1000, 1, true)
	r.Header.Del("Cookie")
	send(enabled, r, 401)
	r = post(0, 1000, 1, true)
	r.Header.Del("Origin")
	send(enabled, r, 403)
	r = post(0, 1000, 1, true)
	r.Header.Del("X-Admin-CSRF")
	send(enabled, r, 403)
	r = post(0, 1000, 1, true)
	r.RemoteAddr = "203.0.113.10"
	send(enabled, r, 404)
	r = post(0, 1000, 1, true)
	r.Header.Del("Idempotency-Key")
	send(enabled, r, 400)
	send(enabled, post(0, 10001, 1, true), 400)
	send(enabled, request("GET", adminPath+"?live=no", "", 0), 400)
	if err := parallel(5, func() error {
		w := httptest.NewRecorder()
		enabled.ServeHTTP(w, post(0, 1000, 1, true))
		if w.Code != 200 {
			return fmt.Errorf("concurrent creation returned %d: %s", w.Code, w.Body.String())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	send(enabled, post(0, 1001, 1, true), 409)
	send(enabled, post(0, 1000, 2, true), 409)
	var count int
	if err := f.Admin.QueryRow(ctx, `SELECT count(*) FROM admin_audit_events WHERE action='admin.pauta.affiliate' AND target_id=$1`, partner).Scan(&count); err != nil || count != 1 {
		t.Fatalf("audit count=%d %v", count, err)
	}
	s := adapters.Store{Enabled: true, CookieKey: []byte(strings.Repeat("b", 32))}
	cookie, err := s.IssueCookie(code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run := func(fn func(pgx.Tx) error) error { return pgx.BeginFunc(ctx, runtime, fn) }
	must := func(fn func(pgx.Tx) error) {
		t.Helper()
		if err := run(fn); err != nil {
			t.Fatal(err)
		}
	}
	invalid := func(fn func(pgx.Tx) error) {
		t.Helper()
		if err := run(fn); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("want invalid, got %v", err)
		}
	}
	summary := func() app.Summary { t.Helper(); return page(enabled, "?live=false").Items[0] }
	invalid(func(tx pgx.Tx) error { return s.Capture(ctx, tx, partner, checkout, code, "") })
	invalid(func(tx pgx.Tx) error { return s.Capture(ctx, tx, buyer, checkout, "NOPE", cookie) })
	must(func(tx pgx.Tx) error { return s.Capture(ctx, tx, buyer, checkout, "", cookie+"x") })
	must(func(tx pgx.Tx) error { return (adapters.Store{}).Capture(ctx, tx, buyer, checkout, "", cookie) })
	if summary().Checkouts != 0 {
		t.Fatal("untrusted capture")
	}
	capture := func(tx pgx.Tx) error { return s.Capture(ctx, tx, buyer, checkout, "", cookie) }
	if err := parallel(6, func() error { return run(capture) }); err != nil {
		t.Fatal(err)
	}
	if a := summary(); a.Checkouts != 1 || a.ViaCookie != 1 || a.ViaCode != 0 || a.Invoices != 0 || a.Commission != 0 {
		t.Fatalf("early credit %+v", a)
	}
	invalid(func(tx pgx.Tx) error { return s.Capture(ctx, tx, buyer, checkout, code, "") })
	must(func(tx pgx.Tx) error { return s.VerifyPending(ctx, tx, buyer, checkout, code) })
	invalid(func(tx pgx.Tx) error { return s.VerifyPending(ctx, tx, buyer, checkout, "OTHER") })
	send(enabled, post(1, 2000, 3, true), 200)
	send(enabled, post(1, 2100, 4, true), 409)
	const invoice = "in_test"
	settle := func(tx pgx.Tx) error { return s.Settle(ctx, tx, buyer, checkout, invoice, 4990) }
	injected := errors.New("rollback")
	if err := run(func(tx pgx.Tx) error {
		if err := settle(tx); err != nil {
			return err
		}
		return injected
	}); !errors.Is(err, injected) || summary().Invoices != 0 {
		t.Fatal("rollback was not atomic")
	}
	invalid(func(tx pgx.Tx) error { return s.Settle(ctx, tx, partner, checkout, invoice, 4990) })
	if err := parallel(6, func() error { return run(settle) }); err != nil {
		t.Fatal(err)
	}
	if a := summary(); a.Gross != 4990 || a.Invoices != 1 || a.Commission != 499 || a.BPS != 2000 {
		t.Fatalf("wrong credit or rate snapshot %+v", a)
	}
	if page(enabled, "").Items[0].Gross != 0 {
		t.Fatal("test leaked into live totals")
	}
	invalid(func(tx pgx.Tx) error { return s.Settle(ctx, tx, buyer, checkout, invoice, 4980) })
	invalid(func(tx pgx.Tx) error { return s.Reverse(ctx, tx, invoice, 4991) })
	if err := parallel(6, func() error { return run(func(tx pgx.Tx) error { return s.Reverse(ctx, tx, invoice, 1901) }) }); err != nil {
		t.Fatal(err)
	}
	must(func(tx pgx.Tx) error { return s.Reverse(ctx, tx, invoice, 1500) })
	if a := summary(); a.Refunded != 1901 || a.Commission != 308 {
		t.Fatalf("partial reversal %+v", a)
	}
	must(func(tx pgx.Tx) error { return s.Settle(ctx, tx, buyer, checkout, "in_second", 4990) })
	send(enabled, post(2, 2000, 5, false), 200)
	must(func(tx pgx.Tx) error { return s.Settle(ctx, tx, buyer, checkout, "in_paused", 4990) })
	must(func(tx pgx.Tx) error { return (adapters.Store{}).Reverse(ctx, tx, invoice, 4990) })
	must(settle)
	if a := summary(); a.Active || a.Invoices != 2 || a.Refunded != 4990 || a.Commission != 499 {
		t.Fatalf("replay/disabled %+v", a)
	}
	exec("UPDATE accounts SET status='suspended' WHERE id=$1", partner)
	send(enabled, post(3, 2000, 6, true), 409)
	exec("UPDATE admin_sessions SET created_at=clock_timestamp()-interval '16 minutes'")
	exec("UPDATE accounts SET status='active' WHERE id=$1", partner)
	for name, req := range map[string]*http.Request{"stored answer": post(0, 1000, 1, true), "new command": post(3, 2500, 7, true)} {
		if w := send(enabled, req, 403); !strings.Contains(w.Body.String(), `"code":"admin.sign-in-required"`) {
			t.Fatalf("%s of an old sign-in: %s", name, w.Body)
		}
	}
	if a := summary(); a.BPS != 2000 || a.Active {
		t.Fatalf("an old sign-in changed the partner %+v", a)
	}
	exec("UPDATE admin_sessions SET revoked_at=clock_timestamp()")
	send(enabled, post(3, 2500, 7, true), 401)
}
