//go:build integration

package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/settlement"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// fiscalSale is one synthetic subscription. Its identifiers share a suffix.
type fiscalSale struct {
	x               splitFixture
	secret, id, ref string
	link            string
	start, end      int64
}

func (s fiscalSale) send(t *testing.T, id, kind, object string, at int64) {
	t.Helper()
	if got := fiscalSignedDelivery(s.x, s.secret, at, s.id+id, kind, strings.ReplaceAll(object, "_one", "_"+s.id), 1); got != 200 {
		t.Fatalf("signed %s got %d", kind, got)
	}
}

func (s fiscalSale) subscription(t *testing.T, id, status string, cancelling bool, at int64) {
	t.Helper()
	kind := "customer.subscription.updated"
	if status == "canceled" {
		kind = "customer.subscription.deleted"
	}
	s.send(t, id, kind, fmt.Sprintf(`{"object":"subscription","id":"sub_one","customer":"cus_one","livemode":false,"currency":"brl","collection_method":"charge_automatically","status":%q,"cancel_at_period_end":%t,"latest_invoice":"in_one","metadata":%s,"items":{"has_more":false,"data":[{"subscription":"sub_one","current_period_start":%d,"current_period_end":%d,"quantity":1,"price":{"id":"price_STARTER","unit_amount":29990,"currency":"brl","recurring":{"interval":"month","interval_count":1,"usage_type":"licensed"}}}]}}`,
		status, cancelling, fiscalStripeMetadata, s.start, s.end), at)
}

func (s fiscalSale) completed(t *testing.T) {
	t.Helper()
	s.send(t, "session", "checkout.session.completed", fiscalCompletedSession(s.link, s.ref), s.start)
}

func (s fiscalSale) paid(t *testing.T) {
	t.Helper()
	s.completed(t)
	s.subscription(t, "sub", "active", false, s.start)
	s.send(t, "invoice", "invoice.paid", fmt.Sprintf(`{"object":"invoice","id":"in_one","customer":"cus_one","livemode":false,"currency":"brl","amount_due":29990,"amount_paid":29990,"amount_remaining":0,"amount_paid_off_stripe":0,"status":"paid","status_transitions":{"paid_at":%d},"collection_method":"charge_automatically","billing_reason":"subscription_create","parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_one","metadata":%s}},"lines":{"has_more":false,"data":[{"currency":"brl","quantity":1,"amount":29990,"pricing":{"type":"price_details","price_details":{"price":"price_STARTER"}},"parent":{"type":"subscription_item_details","subscription_item_details":{"subscription":"sub_one","proration":false}},"period":{"start":%d,"end":%d}}]}}`,
		s.start, fiscalStripeMetadata, s.start, s.end), s.start)
	s.send(t, "pay", "invoice_payment.paid", `{"object":"invoice_payment","id":"inpay_one","livemode":false,"invoice":"in_one","payment":{"type":"payment_intent","payment_intent":"pi_one"},"currency":"brl","amount_paid":29990,"amount_requested":29990,"is_default":true,"status":"paid"}`, s.start)
}

func (x splitFixture) ageCheckout(t *testing.T, cmd map[string]any, issued int64) {
	t.Helper()
	tag, err := x.f.Admin.Exec(t.Context(), "UPDATE fiscal_checkouts SET created_at=to_timestamp($1::bigint) WHERE org_id=$2 AND operation_id=$3", issued, x.scope.OrgID().String(), cmd["operation_id"])
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("age reservation", err)
	}
}

func (x splitFixture) fiscalState(t *testing.T, state string, write, sales bool) {
	t.Helper()
	b := x.valid(t, "EnterpriseFiscalOverview", x.call(t, x.owner, "/fiscal/overview/read", map[string]any{}, 200, "", ""))["billing"].(map[string]any)
	if b["state"] != state || b["can_write"] != write || b["sales"] != sales {
		t.Fatalf("got %v write=%v sales=%v, want %s", b["state"], b["can_write"], b["sales"], state)
	}
}

func starterCommand(t *testing.T) map[string]any {
	return map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
}

func (x splitFixture) reserve(t *testing.T, cmd map[string]any, path string) string {
	t.Helper()
	_, ref, _ := strings.Cut(pendingCheckout(t, x, cmd, path), "?client_reference_id=")
	return ref
}

func (x splitFixture) archive(t *testing.T, want int) {
	t.Helper()
	now := x.call(t, x.owner, "/lifecycle/open-items", map[string]any{}, 200, "", "")
	body := mustJSON(t, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "ARCHIVE", "revision": now["revision"]})
	r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+"/lifecycle/change", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", deviceTestOrigin)
	r.Header.Set("X-CSRF", x.owner.csrf)
	r.AddCookie(x.owner.cookie)
	w := httptest.NewRecorder()
	x.router.ServeHTTP(w, r)
	var got struct {
		Revision float64
		Error    struct {
			Code    string
			Details []map[string]any
		}
	}
	if w.Code != want || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("archive got %d, want %d", w.Code, want)
	}
	if want == 409 && (got.Error.Code != "ORG_HAS_OPEN_OPERATIONS" || len(got.Error.Details) != 1 || got.Error.Details[0]["field"] != "fiscal_subscription" || got.Error.Details[0]["code"] != "IN_USE") {
		t.Fatal("archive refusal does not name the Fiscal subscription", got.Error)
	}
	if want == 200 {
		// A refused transition must stay refused and leave the company as it was.
		x.call(t, x.owner, "/lifecycle/change", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "ARCHIVE", "revision": got.Revision}, 409, "CONFLICT", "")
		if again := x.call(t, x.owner, "/lifecycle/open-items", map[string]any{}, 200, "", ""); again["state"] != "ARCHIVED" || again["revision"] != got.Revision {
			t.Fatal("a refused second archive changed the company", again)
		}
		x.call(t, x.owner, "/lifecycle/change", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "action": "RESTORE", "revision": got.Revision}, 200, "", "")
	}
}

// B-BR-FIS-110 / 114. A signed expiry frees the company, and a late payment
// for the abandoned link is never lost or silently accepted.
func TestFiscalSignedExpiryFreesTheCompany(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := fiscalCheckoutConfig(true)
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	x.archive(t, 200)
	first := starterCommand(t)
	ref := x.reserve(t, first, "/test_STARTER")
	x.archive(t, 409)
	now := time.Now().Unix()
	issued := now - settlement.AbandonAfterSeconds + 60
	x.ageCheckout(t, first, issued)
	expired := func(id, reference string) {
		t.Helper()
		body := strings.NewReplacer(`"complete"`, `"expired"`, `"payment_status":"paid"`, `"payment_status":"unpaid"`, "cs_test_one", "cs_test_"+id,
			`"subscription":"sub_one","invoice":"in_one","customer":"cus_one",`, `"subscription":null,"invoice":null,"customer":null,`).
			Replace(fiscalCompletedSession("plink_STARTER", reference))
		if fiscalSignedDelivery(x, cfg.Secret, issued+80000, id, "checkout.session.expired", body, 1) != 200 {
			t.Fatal("signed expiry refused")
		}
	}
	expired("foreign", "fiscal_"+strings.Repeat("e", 64))
	expired("own", ref)
	x.fiscalState(t, "REVIEW", false, false)
	x.archive(t, 409)
	next := starterCommand(t)
	x.call(t, x.owner, checkoutPath, next, 409, "CONFLICT", "")
	issued = now - settlement.AbandonAfterSeconds - 1
	x.ageCheckout(t, first, issued)
	x.fiscalState(t, "UNPAID", false, true)
	x.archive(t, 200)
	x.call(t, x.owner, checkoutPath, first, 409, "CONFLICT", "")
	x.reserve(t, next, "/test_STARTER_EXTRA")
	x.fiscalState(t, "UNPAID", false, false)
}

// B-BR-FIS-111. The resolution is audited, single, idempotent, scoped and
// weaker than any signed completion.
func TestFiscalOperatorResolution(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := fiscalCheckoutConfig(true)
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	catalog, err := audit.NewCatalog(billing.ResolutionAuditDefinitions())
	if err != nil {
		t.Fatal(err)
	}
	tool := billing.Resolver{Pool: pool, Audit: auditpg.NewStore(pool, catalog)}
	first := starterCommand(t)
	ref := x.reserve(t, first, "/test_STARTER")
	in := billing.Resolution{Scope: x.scope, Checkout: first["operation_id"].(string), OperationID: onboardingID(t), Operator: onboardingID(t), Reason: "link.unused"}
	refuse := func(in billing.Resolution, want error) {
		t.Helper()
		if _, err := tool.Resolve(t.Context(), in); !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	rows := func(want int) {
		t.Helper()
		var resolutions, audits int
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM fiscal_checkout_resolutions),
			(SELECT count(*) FROM org_audit_events WHERE action='fiscal.checkout.resolved' AND reason_code='link.unused' AND actor_id=$1)`, in.Operator).Scan(&resolutions, &audits); err != nil || resolutions != want || audits != want {
			t.Fatal("resolution records", resolutions, audits, err)
		}
	}
	refuse(in, billing.ErrCheckoutWaiting)
	now := time.Now().Unix()
	issued := now - settlement.AbandonAfterSeconds - 5
	x.ageCheckout(t, first, issued+60)
	refuse(in, billing.ErrCheckoutWaiting)
	x.ageCheckout(t, first, issued)
	x.fiscalState(t, "REVIEW", false, false)
	other := secondCheckoutCompany(t, x)
	foreign := in
	foreign.Scope = other.scope
	refuse(foreign, billing.ErrCheckoutUnknown)
	bad := in
	bad.Reason = "PAID"
	if _, err := tool.Resolve(t.Context(), bad); err == nil {
		t.Fatal("open reason accepted")
	}
	rows(0)
	if err := database.WithOrgTx(t.Context(), x.f.Admin, x.scope, func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("the database owner must not be able to run the operator command")
	}
	listed, err := tool.List(t.Context(), x.scope)
	if err != nil || len(listed) != 1 || listed[0].Checkout != in.Checkout || !listed[0].Resolvable || listed[0].State != "REVIEW" {
		t.Fatal("reservation list", listed, err)
	}

	// Competing operators: one resolution, one audit event.
	var group sync.WaitGroup
	var won atomic.Int32
	winner := make(chan billing.Resolution, 6)
	for range 6 {
		try := in
		try.OperationID = onboardingID(t)
		group.Go(func() {
			if _, err := tool.Resolve(context.WithoutCancel(t.Context()), try); err == nil {
				won.Add(1)
				winner <- try
			} else if !errors.Is(err, billing.ErrCheckoutEvidence) {
				t.Error("unexpected competing refusal", err)
			}
		})
	}
	group.Wait()
	if won.Load() != 1 {
		t.Fatal("resolutions committed", won.Load())
	}
	in = <-winner
	rows(1)
	if replayed, err := tool.Resolve(t.Context(), in); err != nil || !replayed {
		t.Fatal("exact retry", replayed, err)
	}
	changed := in
	changed.Reason = "session.expired"
	refuse(changed, audit.ErrReused)
	rows(1)
	x.fiscalState(t, "UNPAID", false, true)

	// The delayed completion was paid inside the original window. It wins.
	sale := fiscalSale{x: x, secret: cfg.Secret, id: "late", ref: ref, link: "plink_STARTER", start: issued + 60, end: issued + 60 + 30*86400}
	sale.completed(t)
	x.fiscalState(t, "REVIEW", false, false)
	sale.paid(t)
	x.fiscalState(t, "ACTIVE", true, false)
	x.archive(t, 409)
	sale.subscription(t, "cancelling", "active", true, issued+120)
	x.fiscalState(t, "ACTIVE", true, false)
	x.archive(t, 200)
	again := in
	again.OperationID = onboardingID(t)
	refuse(again, billing.ErrCheckoutEvidence)
	rows(1)
}

// B-BR-FIS-112 / 113 / 115 on the serving role, with the real clock.
func TestFiscalGraceMeteringAndRefundEnd(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := fiscalCheckoutConfig(true)
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	cmd := starterCommand(t)
	sale := fiscalSale{x: x, secret: cfg.Secret, id: "grace", ref: x.reserve(t, cmd, "/test_STARTER"), link: "plink_STARTER"}
	now := time.Now().Unix()
	sale.end = now - 100
	sale.start = sale.end - 30*86400
	x.ageCheckout(t, cmd, sale.start)
	sale.paid(t)
	x.fiscalState(t, "GRACE", true, false)
	x.archive(t, 409)
	c := x.integration(t, "ledger.read", "ledger.write")
	entry := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 400}
	reply := c.do(c.sign(t, "entries/post", entry, 0))
	if reply.Code != 200 || reply.Header().Get("X-Fiscal-Used") != "1" || reply.Header().Get("X-Fiscal-Term-End") != fmt.Sprint(sale.end) {
		t.Fatal("grace call was not charged to the ended term", reply.Code, reply.Header())
	}
	x.checkFiscalActivity(t, fiscalActivityCounts{used: 1})
	var start, observed int64
	if err := x.f.Admin.QueryRow(t.Context(), "SELECT term_start,observed_from FROM org_fiscal_usage WHERE org_id=$1", c.org).Scan(&start, &observed); err != nil || start != sale.start || observed != sale.end-1 {
		t.Fatal("grace opened another meter", start, observed, err)
	}
	if _, err := x.f.Admin.Exec(t.Context(), "UPDATE org_fiscal_usage SET used=25000 WHERE org_id=$1", c.org); err != nil {
		t.Fatal(err)
	}
	refused := c.do(c.sign(t, "overview/read", struct{}{}, 0))
	h := refused.Header()
	if refused.Code != 429 || h.Get("Retry-After") != "60" || h.Get("X-Fiscal-Used") != "25000" || h.Get("X-Fiscal-Limit") != "25000" || h.Get("X-Fiscal-Term-End") != fmt.Sprint(sale.end) {
		t.Fatal("quota refusal during grace", refused.Code, h)
	}

	// The same evidence with an older end has no grace left.
	old := secondCheckoutCompany(t, x)
	cmd = starterCommand(t)
	past := fiscalSale{x: old, secret: cfg.Secret, id: "past", ref: old.reserve(t, cmd, "/test_STARTER_EXTRA"), link: "plink_STARTER_EXTRA"}
	past.end = now - settlement.RenewalGraceSeconds
	past.start = past.end - 30*86400
	old.ageCheckout(t, cmd, past.start)
	past.paid(t)
	old.fiscalState(t, "REVIEW", false, false)
	old.archive(t, 409)

	// A full refund alone keeps the review. The signed end closes it.
	refund := `{"object":"charge","id":"ch_one","livemode":false,"payment_intent":"pi_one","currency":"brl","amount":29990,"amount_refunded":29990}`
	sale.send(t, "refund", "charge.refunded", refund, now-50)
	x.fiscalState(t, "REVIEW", false, false)
	c.check(t, c.sign(t, "overview/read", struct{}{}, 0), 403, "FORBIDDEN", 0)
	sale.subscription(t, "ended", "canceled", false, now-40)
	x.fiscalState(t, "ENDED", false, true)
	x.archive(t, 200)
	// A partial refund on an ended subscription needs a person.
	past.send(t, "refund", "charge.refunded", strings.Replace(refund, `"amount_refunded":29990`, `"amount_refunded":29989`, 1), now-50)
	past.subscription(t, "ended", "canceled", false, now-40)
	old.fiscalState(t, "REVIEW", false, false)
	old.archive(t, 200)
}
