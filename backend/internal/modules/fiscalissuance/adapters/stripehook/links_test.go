package stripehook

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func addSlots(h Handler, plan string, ids ...string) {
	offer := h.Offers[plan]
	offer.ExtraLinkIDs = ids
	h.Offers[plan] = offer
}

// B-BR-FIS-026. A validly signed link and browser reference are independent.
func TestCheckoutLinkCorrelation(t *testing.T) {
	const kind = "checkout.session.completed"
	const extra = "plink_slot"
	base := strings.Replace(checkout, "plink_a", extra, 1)
	replace := func(old, new string) string { return strings.Replace(base, old, new, 1) }
	changed := "fiscal_" + strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, object, link, reference string
		valid                         bool
	}{
		{"primary", checkout, "plink_a", token, true},
		{"additional", base, extra, token, true},
		{"expanded", replace(`"plink_slot"`, `{"object":"payment_link","id":"plink_slot","livemode":false}`), extra, token, true},
		{"wrong expanded object", replace(`"plink_slot"`, `{"object":"price","id":"plink_slot","livemode":false}`), extra, token, false},
		{"foreign expanded metadata", replace(`"plink_slot"`, `{"object":"payment_link","id":"plink_slot","livemode":false,"metadata":{"abastevo_billing_scope":"pauta"}}`), extra, token, false},
		{"other plan", replace(extra, "plink_other_plan"), "plink_other_plan", token, false},
		{"unknown link", replace(extra, "plink_unknown"), "plink_unknown", token, false},
		{"unusable link", replace(extra, "private-marker"), "", token, false},
		{"live expanded", replace(`"plink_slot"`, `{"id":"plink_slot","livemode":true}`), "", token, false},
		{"no reference", replace(`"client_reference_id":"`+token+`",`, ""), extra, "", false},
		{"invalid reference", replace(token, "private-marker"), extra, "", false},
		{"substituted reference", replace(token, changed), extra, changed, true},
		{"wrong amount type", replace("29990", `"private-marker"`), extra, token, false},
		{"link alone", `{"livemode":false,"payment_link":"plink_slot","metadata":` + meta + `}`, extra, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got Observation
			var calls int
			h := example(func(_ context.Context, o Observation) error { got = o; calls++; return nil })
			addSlots(h, "STARTER", "plink_spare", extra)
			addSlots(h, "BUSINESS", "plink_other_plan")
			deliver(t, h, request(payload(kind, tc.object), time.Now()), http.StatusOK)
			if calls != 1 || got.Valid != tc.valid || got.PaymentLink != tc.link || got.ClientReference != tc.reference || got.Type != kind || len(got.PayloadHash) != 32 {
				t.Fatal("lost independent checkout evidence")
			}
			if tc.valid && (got.Amount != 29990 || got.Plan != "STARTER") || !tc.valid && (got.Amount != 0 || got.Plan != "" || got.Status != "") {
				t.Fatal("incorrect checkout eligibility")
			}
			for _, item := range []any{got, h, h.Offers["STARTER"]} {
				b, err := json.Marshal(item)
				text := string(b) + fmt.Sprintf("%+v %#v", item, item)
				if err != nil || strings.Contains(text, "plink_") || strings.Contains(text, token) || strings.Contains(text, changed) || strings.Contains(text, "private-marker") {
					t.Fatal("payment identifiers escaped")
				}
			}
		})
	}
}

func TestCheckoutPoolBoundsAndIsolation(t *testing.T) {
	const kind = "checkout.session.completed"
	var ids []string
	for i := range 16 {
		ids = append(ids, fmt.Sprintf("plink_slot%d", i))
	}
	reject := func(context.Context, Observation) error {
		t.Fatal("invalid or unrelated event reached sink")
		return nil
	}
	for _, pool := range [][]string{{""}, {"price_wrong"}, {"plink_"}, {"plink_not valid"}, {"plink_a"}, {"plink_b"}, {"plink_slot", "plink_slot"}, {"plink_other_plan"}, ids} {
		h := example(reject)
		addSlots(h, "STARTER", pool...)
		addSlots(h, "SCALE", "plink_other_plan")
		deliver(t, h, request(payload(kind, checkout), time.Now()), http.StatusServiceUnavailable)
	}
	h := example(reject)
	addSlots(h, "SCALE", ids[:15]...)
	obj := strings.NewReplacer("plink_a", ids[14], "29990", "159990").Replace(checkout)
	deliver(t, h, request(payload(kind, strings.Replace(obj, meta, "{}", 1)), time.Now()), http.StatusOK)
	deliver(t, h, request(payload(kind, strings.Replace(obj, meta, `{"app":"abastevo","abastevo_billing_scope":"pauta"}`, 1)), time.Now()), http.StatusOK)
	r := request(payload(kind, obj), time.Now())
	r.Body = request(payload(kind, strings.Replace(obj, ids[14], ids[13], 1)), time.Now()).Body
	deliver(t, h, r, http.StatusBadRequest)
	var delivered bool
	h.Sink = func(_ context.Context, o Observation) error {
		delivered = o.Valid && o.Plan == "SCALE" && o.PaymentLink == ids[14] && o.Amount == 159990
		return nil
	}
	deliver(t, h, request(payload(kind, obj), time.Now()), http.StatusOK)
	if !delivered {
		t.Fatal("last available slot was lost")
	}
}

func TestCheckoutConcurrentLinks(t *testing.T) {
	const n = 8
	observed := make(chan Observation, n)
	h := example(func(_ context.Context, f Observation) error {
		observed <- f
		return nil
	})
	expected := make(map[string]string)
	var slots []string
	for i := range n {
		id := fmt.Sprintf("plink_test%d", i)
		slots = append(slots, id)
		expected[id] = fmt.Sprintf("fiscal_%064x", i)
	}
	addSlots(h, "STARTER", slots...)
	var group sync.WaitGroup
	for id, ref := range expected {
		group.Go(func() {
			obj := strings.NewReplacer("plink_a", id, token, ref).Replace(checkout)
			deliver(t, h, request(payload("checkout.session.completed", obj), time.Now()), http.StatusOK)
		})
	}
	group.Wait()
	close(observed)
	for f := range observed {
		if !f.Valid || f.ClientReference == "" || expected[f.PaymentLink] != f.ClientReference {
			t.Fatal("concurrent deliveries mixed checkout identities")
		}
		delete(expected, f.PaymentLink)
	}
	if len(expected) != 0 {
		t.Fatal("missing pooled delivery")
	}
}

func TestSingleUseCheckoutMetadata(t *testing.T) {
	for _, tc := range []struct {
		link, policy, slot string
		valid              bool
	}{
		{"plink_a", "single_use_v1", "starter_01", true},
		{"plink_second", "single_use_v1", "starter_02", true},
		{"plink_a", "", "", false},
		{"plink_a", "single_use_v1", "starter_02", false},
		{"plink_second", "single_use_v1", "business_02", false},
		{"plink_second", "legacy", "starter_02", false},
	} {
		var got Observation
		h := example(func(_ context.Context, o Observation) error { got = o; return nil })
		h.RequireSingleUse = true
		addSlots(h, "STARTER", "plink_second")
		raw := strings.Replace(checkout, "plink_a", tc.link, 1)
		if tc.policy != "" {
			raw = strings.Replace(raw, meta, strings.TrimSuffix(meta, "}")+fmt.Sprintf(`,"abastevo_fiscal_link_policy":%q,"abastevo_fiscal_slot":%q}`, tc.policy, tc.slot), 1)
		}
		deliver(t, h, request(payload("checkout.session.completed", raw), time.Now()), http.StatusOK)
		if got.PaymentLink != tc.link || got.Valid != tc.valid {
			t.Error("unbound single-use policy or slot")
		}
	}
}
