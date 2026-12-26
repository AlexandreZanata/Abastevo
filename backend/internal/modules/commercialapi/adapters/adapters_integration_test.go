//go:build integration

package adapters

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	raw := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" {
		t.Fatal("disposable loopback PostGIS URL required")
	}
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatalf("connect disposable db: %v", err)
	}
	name := fmt.Sprintf("commercial_api_test_%d", time.Now().UnixNano())
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer admin.Close(c)
		_, _ = admin.Exec(c, "DROP DATABASE "+ident+" WITH (FORCE)")
	})
	u.Path = "/" + name

	// Verify 000326 rolls back cleanly on injected error and replays idempotently.
	files := fstest.MapFS{}
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n > "000326_commercial_api.sql" {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, n)
		if err != nil {
			t.Fatal(err)
		}
		if n == "000326_commercial_api.sql" {
			data = append(data, []byte("\nSELECT 1/0;")...)
		}
		files[n] = &fstest.MapFile{Data: data}
	}
	if _, err := migratetest.Apply(ctx, u.String(), files); err == nil {
		t.Fatal("injected migration failure unexpectedly succeeded")
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var clean bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('commercial_api_workspaces') IS NULL AND postgis_version() IS NOT NULL").Scan(&clean); err != nil || !clean {
		t.Fatalf("migration rollback check failed: %v %v", clean, err)
	}
	if _, err := migratetest.Apply(ctx, u.String(), migrations.Files); err != nil {
		t.Fatalf("apply head migrations: %v", err)
	}
	if extra, err := migratetest.Apply(ctx, u.String(), migrations.Files); err != nil || len(extra) != 0 {
		t.Fatalf("migration replay not empty: %v %v", extra, err)
	}
	return pool
}

func seedAccount(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO accounts (id, alias, status) VALUES ($1, $2, 'active')
	`, id, "dev-"+id[:8]); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	return id
}

func TestCommercialAPIWorkspaceKeysUsageAndRights(t *testing.T) {
	pool := openTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)

	secret := []byte("0123456789abcdef0123456789abcdef")
	verifier, err := domain.NewKeyVerifier(secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	cache := NewAuthCache(128, 20*time.Second, func() time.Time { return now })
	store := &Store{Pool: pool, Verifier: verifier, AuthCache: cache, Now: func() time.Time { return now }}
	reader := &DataReader{Pool: pool, Cache: NewResponseCache(64, 4<<20, time.Minute, func() time.Time { return now }), Now: func() time.Time { return now }}

	acc1 := seedAccount(t, pool)
	acc2 := seedAccount(t, pool)

	// Invalid terms digest refused.
	if _, err := store.CreateWorkspace(ctx, acc1, "Empresa Teste", "", "fleet", domain.TermsVersion, "bad"); !errors.Is(err, domain.ErrInvalidTerms) {
		t.Fatalf("expected invalid terms error, got %v", err)
	}
	ws1, err := store.CreateWorkspace(ctx, acc1, "Frota Alpha", "12.345.678/0001-95", "fleet", domain.TermsVersion, domain.TermsDigest())
	if err != nil {
		t.Fatal(err)
	}
	// Duplicate free workspace per account refused (BR-API-008).
	if _, err := store.CreateWorkspace(ctx, acc1, "Outra", "", "erp", domain.TermsVersion, domain.TermsDigest()); !errors.Is(err, ErrWorkspaceExists) {
		t.Fatalf("expected ErrWorkspaceExists, got %v", err)
	}
	ws2, err := store.CreateWorkspace(ctx, acc2, "ERP Beta", "", "erp", domain.TermsVersion, domain.TermsDigest())
	if err != nil {
		t.Fatal(err)
	}

	// Developer tier rejects IP allowlist (Business/Scale feature).
	if _, _, err := store.IssueKey(ctx, ws1.ID, "Dev Key", []string{domain.ScopeStations}, []string{"10.0.0.0/8"}, now.Add(24*time.Hour)); !errors.Is(err, ErrAllowlistNotInPlan) {
		t.Fatalf("expected ErrAllowlistNotInPlan, got %v", err)
	}
	meta1, raw1, err := store.IssueKey(ctx, ws1.ID, "Primary", []string{domain.ScopeStations, domain.ScopePrices}, nil, now.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	bearer1, err := domain.ParseBearer(raw1)
	if err != nil {
		t.Fatal(err)
	}
	// Authenticate valid scope, refuse missing scope.
	entry, err := store.AuthenticateKey(ctx, bearer1, netip.MustParseAddr("198.51.100.1"), domain.ScopeStations)
	if err != nil || entry.Key.WorkspaceID != ws1.ID {
		t.Fatalf("auth failed: %v", err)
	}
	if _, err := store.AuthenticateKey(ctx, bearer1, netip.MustParseAddr("198.51.100.1"), domain.ScopeHistory); !errors.Is(err, domain.ErrScopeDenied) {
		t.Fatalf("expected scope denied, got %v", err)
	}
	// A suspended owner loses API access with the account, and gets it back.
	for _, tc := range []struct {
		status string
		denied bool
	}{{"suspended", true}, {"active", false}} {
		if _, err := pool.Exec(ctx, `UPDATE accounts SET status = $2 WHERE id = $1`, acc1, tc.status); err != nil {
			t.Fatal(err)
		}
		cache.InvalidateWorkspace(ws1.ID)
		if _, err := store.AuthenticateKey(ctx, bearer1, netip.MustParseAddr("198.51.100.1"), domain.ScopeStations); (err != nil) != tc.denied {
			t.Fatalf("%s owner: err=%v", tc.status, err)
		}
	}
	// Cross-workspace revocation must fail.
	if err := store.RevokeKey(ctx, ws2.ID, meta1.ID); !errors.Is(err, domain.ErrKeyDenied) {
		t.Fatalf("cross-workspace revoke must be denied, got %v", err)
	}

	// Rotate key with overlap, keeping same family_id.
	meta2, raw2, err := store.RotateKey(ctx, ws1.ID, meta1.ID, "Rotated", []string{domain.ScopeStations}, nil, now.Add(2*time.Hour), now.Add(72*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if meta2.FamilyID != meta1.FamilyID {
		t.Fatal("rotation must preserve family_id")
	}
	bearer2, _ := domain.ParseBearer(raw2)
	if _, err := store.AuthenticateKey(ctx, bearer1, netip.MustParseAddr("198.51.100.1"), domain.ScopeStations); err != nil {
		t.Fatalf("old key should still work inside overlap: %v", err)
	}
	if _, err := store.AuthenticateKey(ctx, bearer2, netip.MustParseAddr("198.51.100.1"), domain.ScopeStations); err != nil {
		t.Fatalf("new key failed: %v", err)
	}
	// Revoke invalidates local auth cache immediately.
	if err := store.RevokeKey(ctx, ws1.ID, meta2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AuthenticateKey(ctx, bearer2, netip.MustParseAddr("198.51.100.1"), domain.ScopeStations); !errors.Is(err, domain.ErrKeyDenied) {
		t.Fatalf("revoked key must fail immediately, got %v", err)
	}

	// Concurrent sharded usage increments must be exact without lost updates.
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			store.RecordCall(ctx, entry, "stations", "2xx", 1)
		}()
	}
	wg.Wait()
	store.RecordCall(ctx, entry, "stations", "304", 0)
	usage, err := store.Usage(ctx, ws1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.CallsUsed != 40 {
		t.Fatalf("expected exactly 40 billable calls (304 excluded), got %d", usage.CallsUsed)
	}

	// A calculation costs five calls and a roads key is accepted (000340).
	store.RecordCall(ctx, entry, "trips", "2xx", domain.CostCalculation)
	if usage, err = store.Usage(ctx, ws1.ID); err != nil || usage.CallsUsed != 45 {
		t.Fatalf("expected 45 calls after one calculation, got %d (%v)", usage.CallsUsed, err)
	}
	if _, _, err := store.IssueKey(ctx, ws1.ID, "Roads", []string{domain.ScopeRoads}, nil, now.Add(72*time.Hour)); err != nil {
		t.Fatalf("roads scope must be storable: %v", err)
	}

	// Pilot grant unlocks Business CIDR allowlist.
	if err := OpsGrantPilot(ctx, pool, ws2.ID, domain.PlanBusiness, now.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	_, rawBiz, err := store.IssueKey(ctx, ws2.ID, "BizAllow", []string{domain.ScopeStations}, []string{"203.0.113.0/24"}, now.Add(72*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	bizBearer, _ := domain.ParseBearer(rawBiz)
	if _, err := store.AuthenticateKey(ctx, bizBearer, netip.MustParseAddr("198.51.100.5"), domain.ScopeStations); !errors.Is(err, domain.ErrIPDenied) {
		t.Fatalf("expected ErrIPDenied outside allowlist, got %v", err)
	}
	if _, err := store.AuthenticateKey(ctx, bizBearer, netip.MustParseAddr("203.0.113.42"), domain.ScopeStations); err != nil {
		t.Fatalf("expected allowlisted IP to pass: %v", err)
	}

	// Seed 4 stations (<5 floor -> INSUFFICIENT_SAMPLE) and 1 official revision.
	runID, _ := newUUIDv4()
	revID, _ := newUUIDv4()
	if _, err := pool.Exec(ctx, `
		INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status)
		VALUES ($1, 'https://www.gov.br/anp/test', 'sha256:abc', 'v1', 'completed')
	`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, status, published_at)
		VALUES ($1, $2, '2026-12-06', '2026-12-12', 'published', $3)
	`, revID, runID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO official_current_revisions (survey_start, survey_end, revision_id)
		VALUES ('2026-12-06', '2026-12-12', $1)
	`, revID); err != nil {
		t.Fatal(err)
	}
	var stationIDs []string
	for i := 0; i < 4; i++ {
		sid, _ := newUUIDv4()
		stationIDs = append(stationIDs, sid)
		if _, err := pool.Exec(ctx, `
			INSERT INTO directory_stations (id, display_name, municipality_code, state, status, current_point, current_quality)
			VALUES ($1, $2, '3550308', 'SP', 'active', ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography, 'reviewed')
		`, sid, fmt.Sprintf("Posto %d", i), -46.65-float64(i)*0.001, -23.56); err != nil {
			t.Fatal(err)
		}
		pid, _ := newUUIDv4()
		if _, err := pool.Exec(ctx, `
			INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
			VALUES ($1, $2, $3, 'GASOLINE_REGULAR', 'L', $4, '5,899', '2026-12-09', $5)
		`, pid, revID, sid, 5800+i*100, i+1); err != nil {
			t.Fatal(err)
		}
	}
	bmSmall, err := reader.Benchmark(ctx, "state", "SP", "GASOLINE_REGULAR", "")
	if err != nil || len(bmSmall.Items) != 1 || bmSmall.Items[0].Readiness != "INSUFFICIENT_SAMPLE" || bmSmall.Items[0].MeanMilliBRL != nil {
		t.Fatalf("expected INSUFFICIENT_SAMPLE for 4 stations, got %+v err=%v", bmSmall, err)
	}
	// Add 5th station plus an older observation on station 5 -> AVAILABLE with
	// 5 distinct stations, 6 total observations and exact integer mean 6000.
	sid5, _ := newUUIDv4()
	_, _ = pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, municipality_code, state, status) VALUES ($1, 'Posto 5', '3550308', 'SP', 'active')`, sid5)
	pid5, _ := newUUIDv4()
	pid5Old, _ := newUUIDv4()
	_, _ = pool.Exec(ctx, `INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row) VALUES ($1, $2, $3, 'GASOLINE_REGULAR', 'L', 6200, '6,200', '2026-12-09', 5)`, pid5, revID, sid5)
	_, _ = pool.Exec(ctx, `INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row) VALUES ($1, $2, $3, 'GASOLINE_REGULAR', 'L', 5100, '5,100', '2026-12-07', 6)`, pid5Old, revID, sid5)
	bmOK, err := reader.Benchmark(ctx, "state", "SP", "GASOLINE_REGULAR", "")
	if err != nil || len(bmOK.Items) != 1 || bmOK.Items[0].Readiness != "AVAILABLE" ||
		bmOK.Items[0].StationCount != 5 || bmOK.Items[0].ObservationCount != 6 ||
		*bmOK.Items[0].MeanMilliBRL != 6000 {
		t.Fatalf("expected AVAILABLE stations=5 obs=6 mean=6000, got %+v err=%v", bmOK, err)
	}

	// A past week keeps rows only of today's directory. Its benchmark comes from
	// the averages of the whole sheet, for the city and for the state.
	for _, statement := range []string{
		`UPDATE official_import_runs SET error_summary = '{"unlisted": {"GASOLINE_REGULAR": 3}}' WHERE id = $1`,
		`INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
		 SELECT id, 'sha256:abc', 0, 5 FROM official_revisions WHERE import_run_id = $1`,
		`INSERT INTO official_city_weeks (revision_id, municipality_code, fuel_product, unit, station_count, observation_count, sum_milli_brl, min_milli_brl, max_milli_brl)
		 SELECT r.id, w.* FROM official_revisions r, (VALUES
		     ('3550308', 'GASOLINE_REGULAR', 'L', 8, 9, 47200, 5500, 6300),
		     ('3509502', 'GASOLINE_REGULAR', 'L', 2, 2, 12800, 6300, 6500),
		     ('3304557', 'GASOLINE_REGULAR', 'L', 9, 9, 90000, 9000, 11000)) w
		 WHERE r.import_run_id = $1`,
	} {
		if _, err := pool.Exec(ctx, statement, runID); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		level, code, revision                string
		stations, observations, mean, lo, hi int64
	}{
		{"municipality", "3550308", revID, 8, 9, 5900, 5500, 6300},
		{"state", "SP", "", 10, 11, 6000, 5500, 6500},
	} {
		got, err := reader.Benchmark(ctx, tc.level, tc.code, "GASOLINE_REGULAR", tc.revision)
		if err != nil || len(got.Items) != 1 {
			t.Fatalf("%s: %+v, %v", tc.code, got, err)
		}
		if it := got.Items[0]; it.StationCount != tc.stations || it.ObservationCount != tc.observations ||
			*it.MeanMilliBRL != tc.mean || *it.MinMilliBRL != tc.lo || *it.MaxMilliBRL != tc.hi {
			t.Errorf("%s = %+v", tc.code, it)
		}
	}
	if small, err := reader.Benchmark(ctx, "municipality", "3509502", "", revID); err != nil || len(small.Items) != 1 || small.Items[0].Readiness != "INSUFFICIENT_SAMPLE" {
		t.Errorf("a city of two sellers = %+v, %v", small, err)
	}

	// Twelve survey weeks later the price of the station is history (B-BR-HIST-10).
	for _, tc := range []struct {
		start string
		shown int
	}{{"2027-02-21", 1}, {"2027-02-28", 0}} {
		laterRun, _ := newUUIDv4()
		laterRev, _ := newUUIDv4()
		if _, err := pool.Exec(ctx, `INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status)
			VALUES ($1, 'https://www.gov.br/anp/later', $2, 'v1', 'completed')`, laterRun, tc.start); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, status, published_at)
			VALUES ($1, $2, $3::text::date, $3::text::date + 6, 'published', $4)`, laterRev, laterRun, tc.start, now); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO official_current_revisions (survey_start, survey_end, revision_id)
			VALUES ($1::text::date, $1::text::date + 6, $2)`, tc.start, laterRev); err != nil {
			t.Fatal(err)
		}
		if prices, err := reader.StationPrices(ctx, stationIDs[0], ""); err != nil || len(prices) != tc.shown {
			t.Errorf("newest week %s: %d prices, %v, want %d", tc.start, len(prices), err, tc.shown)
		}
	}

	// WITHDRAWN review blocks serving immediately (BR-API-013).
	if _, err := pool.Exec(ctx, `
		INSERT INTO enterprise_data_source_reviews (source_code, source_digest, revision, status, decision_ref)
		VALUES ('S-ESP-02', 'sha256:0000000000000000000000000000000000000000000000000000000000000000', 1, 'WITHDRAWN', 'TEST-OBJ-1')
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Benchmark(ctx, "state", "SP", "GASOLINE_REGULAR", ""); !errors.Is(err, ErrRightsWithdrawn) {
		t.Fatalf("expected ErrRightsWithdrawn after withdrawal, got %v", err)
	}

	// Stripe webhook end-to-end: checkout -> subscription -> invoice -> active -> refund -> reversed.
	whSecret := "whsec_test_secret_1234567890"
	billing, err := NewBillingService(pool, BillingConfig{
		Live: false, Sales: true, WebhookSecret: whSecret,
		PortalURL: "https://billing.stripe.com/p/login/test_portal",
		Offers: map[string]BillingOffer{
			domain.PlanStarter:  {PlanCode: domain.PlanStarter, PriceCentavos: 9990, PriceID: "price_starter", PaymentLinkID: "plink_starter", PaymentLinkURL: "https://buy.stripe.com/test_starter"},
			domain.PlanBusiness: {PlanCode: domain.PlanBusiness, PriceCentavos: 29990, PriceID: "price_business", PaymentLinkID: "plink_business", PaymentLinkURL: "https://buy.stripe.com/test_business"},
			domain.PlanScale:    {PlanCode: domain.PlanScale, PriceCentavos: 99990, PriceID: "price_scale", PaymentLinkID: "plink_scale", PaymentLinkURL: "https://buy.stripe.com/test_scale"},
		},
	}, cache)
	if err != nil {
		t.Fatal(err)
	}
	billing.now = func() time.Time { return now }
	link, err := billing.Checkout(ctx, ws1.ID, acc1, domain.PlanStarter)
	if err != nil {
		t.Fatal(err)
	}
	parsedLink, _ := url.Parse(link)
	ref := parsedLink.Query().Get("client_reference_id")
	send := func(id, typ, obj string) int {
		t.Helper()
		payload := []byte(fmt.Sprintf(`{"id":%q,"object":"event","api_version":%q,"type":%q,"livemode":false,"created":%d,"data":{"object":%s}}`, id, stripe.APIVersion, typ, now.Unix(), obj))
		sig := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: whSecret, Timestamp: now}).Header
		req := httptest.NewRequest(http.MethodPost, "/v1/developer/billing/webhook", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Stripe-Signature", sig)
		rec := httptest.NewRecorder()
		billing.Webhook(rec, req)
		return rec.Code
	}
	scopeMeta := `"metadata":{"app":"abastevo","abastevo_billing_scope":"commercial_api"}`
	if code := send("evt_cs", "checkout.session.completed", fmt.Sprintf(`{"object":"checkout.session","id":"cs_1","customer":"cus_1","subscription":"sub_1","invoice":"in_1","client_reference_id":%q,"mode":"subscription","status":"complete","payment_status":"paid","currency":"brl","amount_total":9990,"payment_link":"plink_starter",%s}`, ref, scopeMeta)); code != 200 {
		t.Fatalf("checkout webhook status=%d", code)
	}
	if code := send("evt_sub", "customer.subscription.created", fmt.Sprintf(`{"object":"subscription","id":"sub_1","customer":"cus_1","status":"active","cancel_at_period_end":false,"items":{"data":[{"price":{"id":"price_starter"}}]},%s}`, scopeMeta)); code != 200 {
		t.Fatalf("sub webhook status=%d", code)
	}
	invObj := fmt.Sprintf(`{"object":"invoice","id":"in_1","customer":"cus_1","currency":"brl","amount_paid":9990,"amount_remaining":0,"billing_reason":"subscription_create","parent":{"subscription_details":{"subscription":"sub_1",%s}},"lines":{"data":[{"period":{"start":%d,"end":%d},"pricing":{"price_details":{"price":"price_starter"}}}]}}`, scopeMeta, now.Add(-time.Hour).Unix(), now.Add(29*24*time.Hour).Unix())
	if code := send("evt_inv", "invoice.paid", invObj); code != 200 {
		t.Fatalf("invoice webhook status=%d", code)
	}
	// Duplicate replay converges safely.
	if code := send("evt_inv", "invoice.paid", invObj); code != 200 {
		t.Fatalf("invoice replay status=%d", code)
	}
	st, err := billing.StatusByWorkspace(ctx, ws1.ID)
	if err != nil || !st.Active || st.PlanCode != domain.PlanStarter {
		t.Fatalf("expected active starter after settlement, got %+v err=%v", st, err)
	}
	// Unrelated Revendas webhook does not leak into commercial_api.
	if code := send("evt_rev", "customer.subscription.created", `{"object":"subscription","id":"sub_rev","customer":"cus_rev","status":"active","items":{"data":[{"price":{"id":"price_starter"}}]},"metadata":{"app":"abastevo","abastevo_billing_scope":"revendas"}}`); code != 200 {
		t.Fatalf("revendas event should be ignored with 200, got %d", code)
	}
	// Account deletion guard blocks while auto-renewal stays active!
	if _, err := pool.Exec(ctx, `UPDATE accounts SET status = 'deleted' WHERE id = $1`, acc1); err == nil {
		t.Fatal("account deletion must be blocked while commercial API auto-renewal is active")
	}
	// Bind real payment_intent and process full refund -> reversed immediately.
	if code := send("evt_ip", "invoice_payment.paid", `{"object":"invoice_payment","invoice":"in_1","payment":{"payment_intent":"pi_1"}}`); code != 200 {
		t.Fatalf("invoice_payment webhook status=%d", code)
	}
	if code := send("evt_ref", "charge.refunded", `{"object":"charge","payment_intent":"pi_1","currency":"brl","amount":9990,"amount_refunded":9990}`); code != 200 {
		t.Fatalf("refund webhook status=%d", code)
	}
	stAfter, err := billing.StatusByWorkspace(ctx, ws1.ID)
	if err != nil || stAfter.Active || stAfter.State != "reversed" {
		t.Fatalf("expected reversed after full refund, got %+v err=%v", stAfter, err)
	}
	// OpsHealth & Alert evaluation smoke check.
	health, err := OpsHealth(ctx, pool)
	if err != nil || health.WorkspacesActive != 2 || health.MonthlyCalls != 45 {
		t.Fatalf("unexpected ops health: %+v err=%v", health, err)
	}
	alerts, err := store.EvaluateAlerts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = alerts
	// Re-run alert evaluation -> idempotent (zero duplicates).
	alerts2, err := store.EvaluateAlerts(ctx)
	if err != nil || len(alerts2) != 0 {
		t.Fatalf("expected idempotent empty alert rerun, got %+v err=%v", alerts2, err)
	}
	_ = stationIDs
}

// UC-API-05: a rotation keeps the replaced key for one overlap. The next
// rotation of the family waits for it, or for the owner to revoke that key.
func TestRotationKeepsOneOverlapPerFamily(t *testing.T) {
	store, clock := keyStore(t)
	ctx := t.Context()
	ws := keyWorkspace(t, store, domain.PlanDeveloper)
	issued := *clock
	var bearers []domain.Bearer
	live := func() int {
		t.Helper()
		n := 0
		for _, bearer := range bearers {
			if _, err := store.AuthenticateKey(ctx, bearer, netip.MustParseAddr("198.51.100.1")); err == nil {
				n++
			}
		}
		return n
	}
	keep := func(raw string) {
		t.Helper()
		bearer, err := domain.ParseBearer(raw)
		if err != nil {
			t.Fatal(err)
		}
		bearers = append(bearers, bearer)
	}
	rotate := func(id string) (domain.KeyMetadata, error) {
		meta, raw, err := store.RotateKey(ctx, ws, id, "Troca", []string{domain.ScopeStations}, nil, clock.Add(168*time.Hour), time.Time{})
		if err == nil {
			keep(raw)
		}
		return meta, err
	}
	first, raw, err := store.IssueKey(ctx, ws, "Primeira", []string{domain.ScopeStations}, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	keep(raw)
	second, err := rotate(first.ID)
	if err != nil || live() != 2 {
		t.Fatalf("first rotation: live=%d err=%v", live(), err)
	}
	if _, err := rotate(second.ID); !errors.Is(err, domain.ErrKeyConflict) || live() != 2 {
		t.Fatalf("rotation inside the overlap: live=%d err=%v", live(), err)
	}
	// The owner ends the overlap early.
	if err := store.RevokeKey(ctx, ws, first.ID); err != nil {
		t.Fatal(err)
	}
	third, err := rotate(second.ID)
	if err != nil || live() != 2 {
		t.Fatalf("rotation after a revocation: live=%d err=%v", live(), err)
	}
	// The overlap ends by itself, and one of many simultaneous rotations wins.
	*clock = issued.Add(168*time.Hour - time.Second)
	if _, err := rotate(third.ID); !errors.Is(err, domain.ErrKeyConflict) {
		t.Fatalf("last second of the overlap: %v", err)
	}
	*clock = issued.Add(168 * time.Hour)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() {
			_, _, errs[i] = store.RotateKey(ctx, ws, third.ID, "Troca", []string{domain.ScopeStations}, nil, clock.Add(time.Hour), time.Time{})
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, domain.ErrKeyConflict) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d simultaneous rotations won", won)
	}
}

// The key ceiling of the plan counts every family that still has a live key,
// also when its replacement is already revoked.
func TestKeyCeilingCountsLiveFamilies(t *testing.T) {
	store, clock := keyStore(t)
	ctx := t.Context()
	ws := keyWorkspace(t, store, domain.PlanDeveloper)
	issue := func() (domain.KeyMetadata, error) {
		meta, _, err := store.IssueKey(ctx, ws, "Chave", []string{domain.ScopeStations}, nil, time.Time{})
		return meta, err
	}
	var old []string
	for range 2 {
		key, err := issue()
		if err != nil {
			t.Fatal(err)
		}
		next, _, err := store.RotateKey(ctx, ws, key.ID, "Troca", []string{domain.ScopeStations}, nil, clock.Add(24*time.Hour), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.RevokeKey(ctx, ws, next.ID); err != nil {
			t.Fatal(err)
		}
		old = append(old, key.ID)
	}
	if _, err := issue(); !errors.Is(err, ErrKeyLimitReached) {
		t.Fatalf("a third live family: %v", err)
	}
	if err := store.RevokeKey(ctx, ws, old[0]); err != nil {
		t.Fatal(err)
	}
	key, err := issue()
	if err != nil {
		t.Fatalf("a freed place: %v", err)
	}
	// An overlap inside a family takes no second place.
	if _, _, err := store.RotateKey(ctx, ws, key.ID, "Troca", []string{domain.ScopeStations}, nil, clock.Add(24*time.Hour), time.Time{}); err != nil {
		t.Fatalf("rotation at the ceiling: %v", err)
	}
	*clock = clock.Add(24 * time.Hour)
	if _, err := issue(); err != nil {
		t.Fatalf("after the overlap: %v", err)
	}
	if _, err := issue(); !errors.Is(err, ErrKeyLimitReached) {
		t.Fatalf("above the ceiling: %v", err)
	}
}

// Only an active workspace changes the addresses of its keys. A suspended
// owner can still revoke one.
func TestSuspendedWorkspaceKeepsItsAllowlist(t *testing.T) {
	store, _ := keyStore(t)
	ctx := t.Context()
	ws := keyWorkspace(t, store, domain.PlanBusiness)
	key, _, err := store.IssueKey(ctx, ws, "Restrita", []string{domain.ScopeStations}, []string{"203.0.113.0/24"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.IssueKey(ctx, ws, "Outra", []string{domain.ScopeStations}, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(when, id string, revision int64, want ...string) {
		t.Helper()
		var list []string
		var got int64
		if err := store.Pool.QueryRow(ctx, `SELECT ip_allowlist, revision FROM commercial_api_keys WHERE id = $1`, id).Scan(&list, &got); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(list, want) || got != revision {
			t.Fatalf("%s: list=%v revision=%d; want %v %d", when, list, got, want, revision)
		}
	}
	if err := OpsSetWorkspaceState(ctx, store.Pool, ws, "SUSPENDED"); err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]string{{"198.51.100.0/24"}, nil} {
		if err := store.UpdateKeyAllowlist(ctx, ws, key.ID, list); !errors.Is(err, ErrWorkspaceClosed) {
			t.Fatalf("suspended edit to %v: %v", list, err)
		}
	}
	expect("suspended", key.ID, 1, "203.0.113.0/24")
	if err := store.RevokeKey(ctx, ws, other.ID); err != nil {
		t.Fatalf("suspended revocation: %v", err)
	}

	// A suspension that arrives in the middle of an edit stops it too.
	if err := OpsSetWorkspaceState(ctx, store.Pool, ws, "ACTIVE"); err != nil {
		t.Fatal(err)
	}
	clock := store.Now
	store.Now = func() time.Time { // the edit reads the time after the state
		store.Now = clock
		if err := OpsSetWorkspaceState(ctx, store.Pool, ws, "SUSPENDED"); err != nil {
			t.Error(err)
		}
		return clock()
	}
	if err := store.UpdateKeyAllowlist(ctx, ws, key.ID, []string{"198.51.100.0/24"}); !errors.Is(err, domain.ErrKeyConflict) {
		t.Fatalf("edit beside a suspension: %v", err)
	}
	expect("beside a suspension", key.ID, 1, "203.0.113.0/24")

	if err := OpsSetWorkspaceState(ctx, store.Pool, ws, "ACTIVE"); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateKeyAllowlist(ctx, ws, key.ID, []string{"198.51.100.0/24"}); err != nil {
		t.Fatalf("restored edit: %v", err)
	}
	expect("restored", key.ID, 2, "198.51.100.0/24")
	missing, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateKeyAllowlist(ctx, missing, key.ID, nil); !errors.Is(err, ErrWorkspaceNotFound) {
		t.Fatalf("missing workspace: %v", err)
	}
}

// UC-API-07: the 80% and 100% notices follow the plan and the period that the
// quota uses, and each one is given once.
func TestQuotaAlertsFollowThePlanAndPeriodInForce(t *testing.T) {
	store, clock := keyStore(t)
	ctx := t.Context()
	now := *clock
	store.Billing = testBilling(t, store.Pool, store.AuthCache, now)
	names := map[string]string{}
	use := func(ws string, calls int64) {
		t.Helper()
		keys, err := store.ListKeys(ctx, ws)
		if err != nil || len(keys) != 1 {
			t.Fatalf("keys=%v err=%v", keys, err)
		}
		entry, err := store.loadAuthEntry(ctx, keys[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		store.RecordCall(ctx, entry, "stations", "2xx", calls)
	}
	expect := func(when string, want ...string) {
		t.Helper()
		events, err := store.EvaluateAlerts(ctx)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		var got []string
		for _, e := range events {
			got = append(got, names[e.WorkspaceID]+" "+e.Kind)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %v; want %v", when, got, want)
		}
	}
	open := func(name, plan string) string {
		t.Helper()
		ws := keyWorkspace(t, store, plan)
		names[ws] = name
		if _, _, err := store.IssueKey(ctx, ws, "Uso", []string{domain.ScopeStations}, nil, time.Time{}); err != nil {
			t.Fatal(err)
		}
		return ws
	}

	// Opened in an earlier month, and used there too.
	*clock = now.AddDate(0, 0, -32)
	free := open("free", domain.PlanDeveloper)
	pilot := open("pilot", domain.PlanDeveloper)
	use(free, 700)
	*clock = now
	if err := OpsGrantPilot(ctx, store.Pool, pilot, domain.PlanBusiness, now.AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	expect("the use of a past month")
	use(free, 799)
	use(pilot, 119_999)
	expect("below 80%")
	use(free, 1)
	use(pilot, 1)
	expect("at 80%", "free quota_80", "pilot quota_80")
	expect("a second run")
	use(free, 200)
	expect("at 100%", "free quota_100")

	// A paid period counts from its own start, not from the calendar month.
	p := newPurchase(t, store, store.Billing, now, "alerts")
	names[p.workspace] = "paid"
	if _, _, err := store.IssueKey(ctx, p.workspace, "Uso", []string{domain.ScopeStations}, nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	use(p.workspace, 900)
	for _, fact := range []func() int{p.session, p.contract, func() int { return p.invoice(9990, billingScope) }, p.payment} {
		if code := fact(); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
	}
	use(p.workspace, 1000)
	expect("a paid plan with the use of a free one")
	use(p.workspace, 19_000)
	expect("a paid plan at 80%", "paid quota_80")
	expect("the last run")
}

// keyStore is a store with a verifier and a clock that the test moves.
func keyStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	clock := time.Now().UTC().Truncate(time.Second)
	now := func() time.Time { return clock }
	verifier, err := domain.NewKeyVerifier([]byte("0123456789abcdef0123456789abcdef"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Store{Pool: openTestDB(t), Verifier: verifier, AuthCache: NewAuthCache(128, 20*time.Second, now), Now: now}, &clock
}

// keyWorkspace opens a workspace on the free plan, or on a pilot of a paid one.
func keyWorkspace(t *testing.T, store *Store, plan string) string {
	t.Helper()
	ws, err := store.CreateWorkspace(t.Context(), seedAccount(t, store.Pool), "Empresa", "", "erp", domain.TermsVersion, domain.TermsDigest())
	if err != nil {
		t.Fatal(err)
	}
	if plan != domain.PlanDeveloper {
		if err := OpsGrantPilot(t.Context(), store.Pool, ws.ID, plan, store.now().AddDate(0, 1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	return ws.ID
}

// The API answers one week: the newest one of the station among the current
// sheets. A corrected sheet that leaves the station out gives the week before.
func TestStationPricesAreOfOneCurrentWeek(t *testing.T) {
	pool := openTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC()
	reader := &DataReader{Pool: pool, Cache: NewResponseCache(64, 4<<20, time.Minute, func() time.Time { return now }), Now: func() time.Time { return now }}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	newID := func() string {
		id, err := newUUIDv4()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	station := newID()
	exec(`INSERT INTO directory_stations (id, display_name, municipality_code, state, status) VALUES ($1, 'Posto', '3550308', 'SP', 'active')`, station)
	sheet := func(start string, prices map[string]int) {
		t.Helper()
		run, revision := newID(), newID()
		exec(`INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status) VALUES ($1, 'https://example.test/week.xlsx', $2, 'v1', 'completed')`, run, run)
		exec(`INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, status, published_at) VALUES ($1, $2, $3::text::date, $3::text::date + 6, 'published', now())`, revision, run, start)
		exec(`INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES ($1::text::date, $1::text::date + 6, $2)
			ON CONFLICT (survey_start, survey_end) DO UPDATE SET revision_id = EXCLUDED.revision_id`, start, revision)
		row := 0
		for fuel, amount := range prices {
			row++
			exec(`INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
				VALUES ($1, $2, $3, $4, 'L', $5, 'x', $6::text::date + 2, $7)`, newID(), revision, station, fuel, amount, start, row)
		}
	}
	check := func(fuel string, want ...int64) {
		t.Helper()
		prices, err := reader.StationPrices(ctx, station, fuel)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]int64, 0, len(prices))
		for _, price := range prices {
			got = append(got, price.Official.AmountMilliBRL)
		}
		if !slices.Equal(got, want) {
			t.Errorf("prices of %q = %v, want %v", fuel, got, want)
		}
	}
	sheet("2026-12-06", map[string]int{"DIESEL_S10": 6100, "GASOLINE_REGULAR": 5900})
	sheet("2026-12-13", map[string]int{"GASOLINE_REGULAR": 5950})
	check("", 5950)
	check("DIESEL_S10") // Not surveyed in the newest week of the station.
	sheet("2026-12-13", nil)
	check("", 6100, 5900)
}
