package billing

import (
	"encoding/json"
	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

func TestPaidTermIsPrivateToMetering(t *testing.T) {
	status := app.Status{State: "ACTIVE", Plan: "STARTER", CanWrite: true, TermStart: 1800000010, TermEnd: 1802592010}
	raw, err := json.Marshal(app.Overview{Billing: status})
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		Billing map[string]any `json:"billing"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	b := view.Billing
	if len(b) != 5 || b["state"] != "ACTIVE" || b["plan"] != "STARTER" || b["can_write"] != true || b["sales"] != false || b["portal_url"] != "" {
		t.Fatal("private metering term altered the public billing contract")
	}
	var injected app.Status
	if err := json.Unmarshal([]byte(`{"TermStart":1,"TermEnd":2,"term_start":3,"term_end":4}`), &injected); err != nil {
		t.Fatal(err)
	}
	if injected.TermStart != 0 || injected.TermEnd != 0 {
		t.Fatal("client-supplied values bound the metering term")
	}
}

// The final retained slot may be settled or replayed. Starting the 33rd
// checkout would make its own subscription impossible to reconcile.
func TestSalesRequireAnAvailableReconciliationSlot(t *testing.T) {
	for _, tc := range []struct {
		sales bool
		used  int
		want  bool
	}{{true, 0, true}, {true, 31, true}, {true, 32, false}, {true, 33, false}, {false, 0, false}} {
		s := Service{sales: tc.sales}
		if got := s.acceptsNewCheckout(tc.used); got != tc.want {
			t.Errorf("sales=%v used=%d got=%v", tc.sales, tc.used, got)
		}
	}
}

func TestHostedReplayRequiresOriginalLinkAndNonce(t *testing.T) {
	url := "https://buy.stripe.com/test_fixture"
	slot := hostedLink{id: "plink_fixture", url: url}
	original := db.CheckoutAttemptsRow{Plan: "STARTER", Nonce: []byte(strings.Repeat("a", 32)), LinkDigest: digest(slot.id), LinkUrlDigest: digest(url)}
	original.ReferenceDigest = digest(reference(original.Nonce))
	if !slot.matches(original) {
		t.Fatal("original reservation unavailable")
	}
	for _, change := range []func(*db.CheckoutAttemptsRow){
		func(r *db.CheckoutAttemptsRow) { r.LinkDigest = "" },
		func(r *db.CheckoutAttemptsRow) { r.LinkUrlDigest = "" },
		func(r *db.CheckoutAttemptsRow) { r.LinkUrlDigest = digest(url + "rotated") },
		func(r *db.CheckoutAttemptsRow) { r.LinkDigest = digest("plink_other") },
		func(r *db.CheckoutAttemptsRow) { r.ReferenceDigest = digest("other") },
		func(r *db.CheckoutAttemptsRow) { r.Nonce = nil },
	} {
		row := original
		change(&row)
		if slot.matches(row) {
			t.Fatal("unsafe replay")
		}
	}
}

func TestSignedLinkCannotAuthorizeAnotherReference(t *testing.T) {
	r := db.CheckoutAttemptsRow{LinkDigest: digest("plink_a"), ReferenceDigest: digest("reference")}
	valid := db.StripeHistoryRow{EventType: "checkout.session.completed", LinkDigest: r.LinkDigest, ReferenceDigest: r.ReferenceDigest}
	if !boundHistory(r, []db.StripeHistoryRow{valid, {EventType: "invoice.paid"}}) {
		t.Fatal("matching link")
	}
	for _, wrong := range []string{"", digest("other")} {
		changed := valid
		changed.ReferenceDigest = wrong
		if boundHistory(r, []db.StripeHistoryRow{valid, changed}) {
			t.Fatal("substituted reference")
		}
		changed = valid
		changed.LinkDigest = wrong
		if boundHistory(r, []db.StripeHistoryRow{changed}) {
			t.Fatal("substituted link")
		}
	}
	r.LinkDigest = ""
	valid.LinkDigest = ""
	if !boundHistory(r, []db.StripeHistoryRow{valid}) {
		t.Fatal("legacy evidence")
	}
}
