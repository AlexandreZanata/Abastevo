//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const checkoutPath = "/fiscal/checkout/start"

func fiscalCheckoutConfig(extra bool) config.FiscalConfig {
	cfg := config.FiscalConfig{
		Mode: "test", Sales: true, LinkPolicy: config.FiscalSingleUse,
		Secret: "whsec_" + strings.Repeat("t", 32), Portal: "https://billing.stripe.com/p/login/test_portal",
		Offers: map[string]config.CommercialStripeOffer{}, ExtraLinks: map[string][]config.CommercialStripeOffer{},
	}
	for _, plan := range []string{"STARTER", "BUSINESS", "SCALE"} {
		cfg.Offers[plan] = config.CommercialStripeOffer{PriceID: "price_" + plan, PaymentLinkID: "plink_" + plan, PaymentLinkURL: "https://buy.stripe.com/test_" + plan}
	}
	if extra {
		cfg.ExtraLinks["STARTER"] = []config.CommercialStripeOffer{{
			PriceID: "price_STARTER", PaymentLinkID: "plink_STARTER_EXTRA", PaymentLinkURL: "https://buy.stripe.com/test_STARTER_EXTRA",
		}}
	}
	return cfg
}

// Keep real transactions and HTTP mapping. An unrelated SQL failure could
// also produce HTTP 503, so check the billing error before it is mapped.
type checkoutObserver struct {
	app.Billing
	unavailable atomic.Int32
}

func (o *checkoutObserver) CheckoutTx(ctx context.Context, tx pgx.Tx, p app.Principal, id, plan string, replay bool) (string, error) {
	link, err := o.Billing.CheckoutTx(ctx, tx, p, id, plan, replay)
	if link == "" && errors.Is(err, app.ErrUnavailable) {
		o.unavailable.Add(1)
	}
	return link, err
}

func checkoutRouter(t *testing.T, x splitFixture, pool *pgxpool.Pool, cfg config.FiscalConfig) (chi.Router, *checkoutObserver) {
	t.Helper()
	service, hook, err := billing.Register(pool, cfg)
	if err != nil {
		t.Fatal("register synthetic Fiscal catalog")
	}
	observer := &checkoutObserver{Billing: service}
	router := chi.NewRouter()
	router.Method(http.MethodPost, "/v1/fiscal/webhook", hook)
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Fiscal: true, FiscalBilling: observer, Origin: deviceTestOrigin, CursorSecret: bytes.Repeat([]byte{49}, 32), Pool: pool, Accounts: x.accounts}); err != nil {
		t.Fatal(err)
	}
	return router, observer
}

func secondCheckoutCompany(t *testing.T, x splitFixture) splitFixture {
	t.Helper()
	x.legalFixtureState = legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := x.onboarding.Repository.ActivateOrganization(t.Context(), x.scope, x.actor, x.legalFixtureState.member, onboardingID(t), 1); err != nil {
		t.Fatal(err)
	}
	x.base = "/v1/orgs/" + x.scope.OrgID().String()
	x.owner = x.as(t, "OWNER", "ORG")
	return x
}

func pendingCheckout(t *testing.T, x splitFixture, cmd map[string]any, path string) string {
	t.Helper()
	result := x.call(t, x.owner, checkoutPath, cmd, 200, "", "")
	link, ok := result["url"].(string)
	u, err := url.Parse(link)
	if !ok || len(result) != 1 || err != nil || u.Scheme != "https" || u.Host != "buy.stripe.com" || u.Path != path {
		t.Fatal("wrong hosted checkout assignment")
	}
	ref := u.Query().Get("client_reference_id")
	if !strings.HasPrefix(ref, "fiscal_") || len(ref) != 71 || link != "https://buy.stripe.com"+path+"?client_reference_id="+ref {
		t.Fatal("unexpected hosted checkout parameters")
	}
	return link
}

func checkCheckoutRecords(t *testing.T, x splitFixture, cmd map[string]any, want int) {
	t.Helper()
	var attempts, pinned, audits int
	err := x.f.Admin.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM fiscal_checkouts WHERE org_id=$1),
		(SELECT count(*) FROM fiscal_checkouts c WHERE org_id=$1 AND operation_id=$2 AND actor_membership_id=$3
		 AND link_digest ~ '^[0-9a-f]{64}$' AND link_url_digest ~ '^[0-9a-f]{64}$'
		 AND link_digest <> link_url_digest AND to_jsonb(c)::text !~ 'plink_|buy[.]stripe[.]com'),
		(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND operation_id=$2 AND action='fiscal.checkout.started')`,
		x.scope.OrgID().String(), cmd["operation_id"], x.owner.member).Scan(&attempts, &pinned, &audits)
	if err != nil || attempts != want || pinned != want || audits != want {
		t.Fatalf("checkout consistency: attempts=%d pinned=%d audits=%d want=%d", attempts, pinned, audits, want)
	}
}

// B-BR-FIS-026: two distinct root locks compete for one provider link.
func TestFiscalStripeSingleUseLinks(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	router, observer := checkoutRouter(t, x, pool, fiscalCheckoutConfig(false))
	x.router = router
	companies := []splitFixture{x, secondCheckoutCompany(t, x)}
	var commands [2]map[string]any
	var replies [2]*httptest.ResponseRecorder
	start := make(chan struct{})
	var group sync.WaitGroup
	for i, company := range companies {
		commands[i] = map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
		body, err := json.Marshal(commands[i])
		if err != nil {
			t.Fatal("encode checkout")
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+company.base+checkoutPath, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", company.owner.csrf)
		r.AddCookie(company.owner.cookie)
		replies[i] = httptest.NewRecorder()
		group.Go(func() { <-start; router.ServeHTTP(replies[i], r) })
	}
	close(start)
	group.Wait()
	winner := 0
	if replies[0].Code != http.StatusOK {
		winner = 1
	}
	loser := 1 - winner
	ok, denied := replies[winner], replies[loser]
	var granted struct{ URL string }
	var refusal struct{ Error struct{ Code string } }
	if ok.Code != 200 || denied.Code != 503 || observer.unavailable.Load() != 1 ||
		ok.Header().Get("Cache-Control") != "no-store" || denied.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(ok.Body.Bytes(), &granted) != nil || json.Unmarshal(denied.Body.Bytes(), &refusal) != nil ||
		refusal.Error.Code != "UNAVAILABLE" || strings.Contains(denied.Body.String(), "client_reference_id") {
		t.Fatalf("expected exactly one checkout and one exhausted reservation, got %d/%d", ok.Code, denied.Code)
	}
	first, second := companies[winner], companies[loser]
	if pendingCheckout(t, first, commands[winner], "/test_STARTER") != granted.URL {
		t.Fatal("replay changed the assigned link or reference")
	}
	second.call(t, second.owner, checkoutPath, commands[loser], 503, "UNAVAILABLE", "")
	if observer.unavailable.Load() != 2 {
		t.Fatal("persistent exhaustion did not fail closed")
	}
	checkCheckoutRecords(t, first, commands[winner], 1)
	checkCheckoutRecords(t, second, commands[loser], 0)

	// A changed URL must not replace a pending reservation, even if another
	// slot is available. Reloading the original config restores exact replay.
	rotated := fiscalCheckoutConfig(true)
	offer := rotated.Offers["STARTER"]
	offer.PaymentLinkURL += "_ROTATED"
	rotated.Offers["STARTER"] = offer
	first.router, observer = checkoutRouter(t, x, pool, rotated)
	first.call(t, first.owner, checkoutPath, commands[winner], 503, "UNAVAILABLE", "")
	if observer.unavailable.Load() != 1 {
		t.Fatal("URL rotation did not fail closed")
	}
	checkCheckoutRecords(t, first, commands[winner], 1)
	first.router, _ = checkoutRouter(t, x, pool, fiscalCheckoutConfig(true))
	second.router = first.router
	if pendingCheckout(t, first, commands[winner], "/test_STARTER") != granted.URL {
		t.Fatal("catalog expansion changed a pending reservation")
	}
	extra := pendingCheckout(t, second, commands[loser], "/test_STARTER_EXTRA")
	_, firstRef, _ := strings.Cut(granted.URL, "?client_reference_id=")
	if pendingCheckout(t, second, commands[loser], "/test_STARTER_EXTRA") != extra || strings.Contains(extra, firstRef) {
		t.Fatal("additional reservation was not stable and independent")
	}
	checkCheckoutRecords(t, first, commands[winner], 1)
	checkCheckoutRecords(t, second, commands[loser], 1)
}

func TestFiscalStripeConsumedLinks(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := fiscalCheckoutConfig(true)
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	const completed = "checkout.session.completed"

	// A genuine signed completion can arrive before any local reservation.
	// It must remain unassigned and remove the primary link from circulation.
	first := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
	early := fiscalCompletedSession(cfg.Offers["STARTER"].PaymentLinkID, "fiscal_"+strings.Repeat("c", 64))
	if fiscalSignedDelivery(x, cfg.Secret, time.Now().Unix(), "early", completed, early, 1) != 200 {
		t.Fatal("pre-reservation checkout rejected")
	}
	checkCheckoutRecords(t, x, first, 0)
	reserved := pendingCheckout(t, x, first, "/test_STARTER_EXTRA")
	checkCheckoutRecords(t, x, first, 1)
	var orphaned int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM fiscal_stripe_events e
		WHERE e.event_type='checkout.session.completed' AND e.valid AND e.link_digest<>''
		AND NOT EXISTS (SELECT FROM fiscal_checkouts c WHERE c.link_digest=e.link_digest)`).Scan(&orphaned); err != nil || orphaned != 1 {
		t.Fatal("previously completed link lost or assigned to a new reservation")
	}
	_, ref, _ := strings.Cut(reserved, "?client_reference_id=")
	slot := cfg.ExtraLinks["STARTER"][0]
	paid := strings.NewReplacer("cs_test_one", "cs_test_paid", "sub_one", "sub_paid", "in_one", "in_paid", "cus_one", "cus_paid").
		Replace(fiscalCompletedSession(slot.PaymentLinkID, ref))
	if fiscalSignedDelivery(x, cfg.Secret, time.Now().Unix(), "paid", completed, paid, 1) != 200 {
		t.Fatal("reserved checkout rejected")
	}

	// The second organization cannot see the first one's reservation under
	// RLS. A different provider ID must still collide on the consumed URL.
	second := secondCheckoutCompany(t, x)
	cmd := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
	changed := fiscalCheckoutConfig(false)
	slot.PaymentLinkID = "plink_STARTER_RENAMED"
	changed.Offers["STARTER"] = slot
	router, observer := checkoutRouter(t, second, pool, changed)
	second.router = router
	second.call(t, second.owner, checkoutPath, cmd, 503, "UNAVAILABLE", "")
	if observer.unavailable.Load() != 1 {
		t.Fatal("consumed URL under a new link ID did not fail closed")
	}
	checkCheckoutRecords(t, second, cmd, 0)
	// Changing only the URL to a fresh one releases this exact failed command.
	slot.PaymentLinkURL = "https://buy.stripe.com/test_STARTER_AVAILABLE"
	changed.Offers["STARTER"] = slot
	second.router, _ = checkoutRouter(t, second, pool, changed)
	pendingCheckout(t, second, cmd, "/test_STARTER_AVAILABLE")
	checkCheckoutRecords(t, x, first, 1)
	checkCheckoutRecords(t, second, cmd, 1)
}
