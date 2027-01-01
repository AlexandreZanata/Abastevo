//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const resumeOverview = "/fiscal/overview/read"

// Never include the response in failure output, even if redaction regresses.
func resumeView(t *testing.T, x splitFixture, actor matrixPerson, cmd map[string]any, link, state string, available bool) map[string]any {
	t.Helper()
	view := x.call(t, actor, resumeOverview, map[string]any{}, 200, "", "")
	status, ok := view["billing"].(map[string]any)
	id, present := status["resume_operation_id"]
	if !ok || status["state"] != state || status["sales"] != false || status["can_write"] != false {
		t.Fatal("unexpected access while reconciling checkout")
	}
	if present != available || available && (id != cmd["operation_id"] || status["plan"] != cmd["plan"]) {
		t.Fatal("checkout resume does not reflect the original owner's current authority")
	}
	_, nonceHex, found := strings.Cut(link, "?client_reference_id=fiscal_")
	nonce, err := hex.DecodeString(nonceHex)
	if !found || err != nil || len(nonce) != 32 {
		t.Fatal("invalid synthetic checkout reference")
	}
	body := string(mustJSON(t, view))
	for _, private := range []string{"buy.stripe.com", "plink_", "client_reference_id", "nonce", "reference_digest",
		nonceHex, base64.StdEncoding.EncodeToString(nonce), base64.RawURLEncoding.EncodeToString(nonce)} {
		if strings.Contains(body, private) {
			t.Fatal("overview disclosed a checkout secret")
		}
	}
	if !available && strings.Contains(body, cmd["operation_id"].(string)) {
		t.Fatal("overview disclosed a non-resumable operation")
	}
	if x.document.Components.Schemas["EnterpriseFiscalOverview"].Value.VisitJSON(view) != nil {
		t.Fatal("checkout overview violated its schema")
	}
	// Reconstruct the command from just the visible hint after losing the reply.
	return map[string]any{"operation_id": id, "schema_version": 1, "plan": status["plan"]}
}

func checkoutInstant(t *testing.T, x splitFixture, cmd map[string]any) time.Time {
	t.Helper()
	checkCheckoutRecords(t, x, cmd, 1)
	var created time.Time
	err := x.f.Admin.QueryRow(t.Context(), `SELECT created_at FROM fiscal_checkouts WHERE org_id=$1 AND operation_id=$2
		AND (SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.checkout.started')=1`,
		x.scope.OrgID().String(), cmd["operation_id"]).Scan(&created)
	if err != nil || created.IsZero() {
		t.Fatal("expected one audited reservation")
	}
	return created
}

// B-BR-FIS-040. A lost checkout response is recoverable only by the
// original owner, including after another successful company login.
func TestFiscalStripeCheckoutResume(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := fiscalCheckoutConfig(true)
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	peer := x.owner
	x.owner = incidentLogin(t, x.person, x.router)
	matrixAssign(t, x.deviceFixtureState, x.owner, "OWNER", "ORG", "ACTIVE")
	cmd := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
	link := pendingCheckout(t, x, cmd, "/test_STARTER")
	created := checkoutInstant(t, x, cmd)

	for _, p := range []matrixPerson{peer, x.finance} {
		resumeView(t, x, p, cmd, link, "UNPAID", false)
	}
	x.call(t, peer, checkoutPath, cmd, 409, "OPERATION_ID_REUSED", "")
	x.call(t, x.finance, checkoutPath, cmd, 403, "FORBIDDEN", "subs.plan.manage")
	other := secondCheckoutCompany(t, x)
	x.call(t, other.owner, resumeOverview, map[string]any{}, 404, "NOT_FOUND", "")
	x.call(t, other.owner, checkoutPath, cmd, 404, "NOT_FOUND", "")
	checkCheckoutRecords(t, other, cmd, 0)

	// Start both requests together with separate, valid sessions. Neither
	// tab may get a new slot, grant access or extend the original window.
	again := incidentLogin(t, x.person, x.router)
	if again.cookie.Value == x.owner.cookie.Value || again.csrf == x.owner.csrf {
		t.Fatal("second sign-in did not rotate session proof")
	}
	var replies [2]*httptest.ResponseRecorder
	start := make(chan struct{})
	var workers sync.WaitGroup
	for i, actor := range []matrixPerson{x.owner, again} {
		retry := resumeView(t, x, actor, cmd, link, "UNPAID", true)
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+x.base+checkoutPath, bytes.NewReader(mustJSON(t, retry)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", deviceTestOrigin)
		r.Header.Set("X-CSRF", actor.csrf)
		r.AddCookie(actor.cookie)
		replies[i] = httptest.NewRecorder()
		workers.Go(func() { <-start; x.router.ServeHTTP(replies[i], r) })
	}
	close(start)
	workers.Wait()
	for _, w := range replies {
		var response map[string]any
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") != "" ||
			json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response) != 1 || response["url"] != link {
			t.Fatal("concurrent resume did not return only the original hosted link")
		}
	}
	retry := resumeView(t, x, again, cmd, link, "UNPAID", true)
	if !created.Equal(checkoutInstant(t, x, cmd)) {
		t.Fatal("concurrent resume extended the original reservation")
	}
	// A second company can still reserve the remaining slot independently.
	otherCmd := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "STARTER"}
	otherLink := pendingCheckout(t, other, otherCmd, "/test_STARTER_EXTRA")
	resumeView(t, other, other.owner, otherCmd, otherLink, "UNPAID", true)

	// Confirmation arrives after the owner saw the button. This partial
	// evidence blocks stale retries without granting paid access.
	_, ref, _ := strings.Cut(link, "?client_reference_id=")
	completed := fiscalCompletedSession(cfg.Offers["STARTER"].PaymentLinkID, ref)
	if fiscalSignedDelivery(x, cfg.Secret, time.Now().Unix(), "resume", "checkout.session.completed", completed, 1) != 200 {
		t.Fatal("synthetic signed completion refused")
	}
	resumeView(t, x, x.owner, cmd, link, "REVIEW", false)
	x.call(t, again, checkoutPath, retry, 409, "CONFLICT", "")
	resumeView(t, other, other.owner, otherCmd, otherLink, "UNPAID", true)
	if !created.Equal(checkoutInstant(t, x, cmd)) {
		t.Fatal("stale click changed the completed reservation")
	}

	// Revoking ownership still leaves ledger visibility through FINANCE.
	// The old owner's session and the operation ID alone confer no access.
	matrixAssign(t, other.deviceFixtureState, other.owner, "FINANCE", "ORG", "ACTIVE")
	resumeView(t, other, other.owner, otherCmd, otherLink, "UNPAID", false)
	other.call(t, other.owner, checkoutPath, otherCmd, 403, "FORBIDDEN", "subs.plan.manage")
	checkCheckoutRecords(t, other, otherCmd, 1)
}

func TestFiscalStripeCheckoutResumeGuards(t *testing.T) {
	x := expenseSplitFixture(t)
	pool := x.f.RuntimePool(t, 8)
	cfg := fiscalCheckoutConfig(false)
	x.router, _ = checkoutRouter(t, x, pool, cfg)
	cmd := map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "plan": "BUSINESS"}
	link := pendingCheckout(t, x, cmd, "/test_BUSINESS")
	created := checkoutInstant(t, x, cmd)
	retry := resumeView(t, x, x.owner, cmd, link, "UNPAID", true)
	for path, body := range map[string]map[string]any{resumeOverview: {}, checkoutPath: retry} {
		for _, header := range []string{"Cookie", "Origin", "X-CSRF"} {
			matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+path, body, 401, "UNAUTHENTICATED", "", func(r *http.Request) { r.Header.Del(header) })
		}
	}
	for _, change := range []string{"stop", "url", "provider-id"} {
		t.Run(change, func(t *testing.T) {
			next := fiscalCheckoutConfig(false)
			offer := next.Offers["BUSINESS"]
			switch change {
			case "stop":
				next.Sales = false
			case "url":
				offer.PaymentLinkURL += "_CHANGED"
			case "provider-id":
				offer.PaymentLinkID += "_CHANGED"
			}
			next.Offers["BUSINESS"] = offer
			rotated := x
			rotated.router, _ = checkoutRouter(t, rotated, pool, next)
			resumeView(t, rotated, x.owner, cmd, link, "UNPAID", false)
			rotated.call(t, x.owner, checkoutPath, retry, 503, "UNAVAILABLE", "")
		})
	}
	// Only the disposable database owner can corrupt or age the fixture.
	flip := func() {
		t.Helper()
		tag, err := x.f.Admin.Exec(t.Context(), `UPDATE fiscal_checkouts SET nonce=set_byte(nonce,0,get_byte(nonce,0)#1)
			WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), cmd["operation_id"])
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatal("could not invert the fixture nonce bit")
		}
	}
	flip()
	resumeView(t, x, x.owner, cmd, link, "UNPAID", false)
	x.call(t, x.owner, checkoutPath, retry, 503, "UNAVAILABLE", "")
	flip()
	retry = resumeView(t, x, x.owner, cmd, link, "UNPAID", true)
	if pendingCheckout(t, x, retry, "/test_BUSINESS") != link || !created.Equal(checkoutInstant(t, x, cmd)) {
		t.Fatal("restoring the catalog or nonce changed the original checkout")
	}
	tag, err := x.f.Admin.Exec(t.Context(), `UPDATE fiscal_checkouts SET created_at=clock_timestamp()-interval '30 minutes'
		WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), cmd["operation_id"])
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("could not age reservation")
	}
	resumeView(t, x, x.owner, cmd, link, "REVIEW", false)
	x.call(t, x.owner, checkoutPath, retry, 409, "CONFLICT", "")
	tag, err = x.f.Runtime.Exec(t.Context(), `UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',
		created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE id=$1`, x.owner.session)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("could not age owner proof")
	}
	x.call(t, x.owner, checkoutPath, retry, 401, "FRESH_AUTH_REQUIRED", "")
	checkCheckoutRecords(t, x, cmd, 1)
}
