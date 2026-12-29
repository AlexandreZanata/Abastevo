package billing

import (
	"bytes"
	"encoding/json"
	"testing"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// B-BR-FIS-040. Changing a catalog slot must never redirect an old checkout.
func TestCheckoutResumeEligibility(t *testing.T) {
	const member = "20000000-0000-4000-8000-000000000001"
	const id = "20000000-0000-4000-8000-000000000002"
	const other = "20000000-0000-4000-8000-000000000003"
	const plan = "STARTER"
	slot := hostedLink{"plink_test_slot", "https://buy.stripe.com/test_slot"}
	nonce := bytes.Repeat([]byte{5}, 32)
	r := db.CheckoutAttemptsRow{OperationID: id, Member: member, Plan: plan, Nonce: nonce, LinkDigest: digest(slot.id), LinkUrlDigest: digest(slot.url), ReferenceDigest: digest(reference(nonce))}
	s := Service{sales: true, links: map[string][]hostedLink{plan: {{"other", "other"}, slot}}}
	for _, state := range []string{"UNPAID", "ENDED"} {
		st := app.Status{State: state, Plan: plan}
		link, err := s.replayLink(st, &r, member, id, plan)
		if err != nil || link != slot {
			t.Fatal("lost the original slot")
		}
		for _, edit := range []func(*app.Status, *db.CheckoutAttemptsRow){
			func(v *app.Status, _ *db.CheckoutAttemptsRow) { v.State = "REVIEW" },
			func(v *app.Status, _ *db.CheckoutAttemptsRow) { v.State = "ACTIVE" },
			func(v *app.Status, _ *db.CheckoutAttemptsRow) { v.State = "DISABLED" },
			func(v *app.Status, _ *db.CheckoutAttemptsRow) { v.CanWrite = true },
			func(v *app.Status, _ *db.CheckoutAttemptsRow) { v.Sales = true },
			func(v *app.Status, _ *db.CheckoutAttemptsRow) { v.Plan = "BUSINESS" },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.Member = other },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.Plan = "SCALE" },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.OperationID = other },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.Nonce = nil },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.LinkUrlDigest = digest("rotated") },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.LinkDigest = digest("rotated") },
			func(_ *app.Status, a *db.CheckoutAttemptsRow) { a.ReferenceDigest = digest("rotated") },
		} {
			v, a := st, r
			edit(&v, &a)
			if value, e := s.replayLink(v, &a, member, id, plan); e == nil || value != (hostedLink{}) {
				t.Fatal("untrusted reservation disclosed")
			}
		}
		if _, err := s.replayLink(st, nil, member, id, plan); err == nil {
			t.Fatal("no reservation")
		}
	}
	s.sales = false
	if _, err := s.replayLink(app.Status{State: "UNPAID", Plan: plan}, &r, member, id, plan); err == nil {
		t.Fatal("sales stop ignored")
	}
	raw, err := json.Marshal(app.Status{State: "UNPAID", Plan: plan, ResumeOperationID: id})
	if err != nil || !bytes.Contains(raw, []byte(`"resume_operation_id":"`+id+`"`)) || bytes.Contains(raw, []byte(member)) || bytes.Contains(raw, []byte(slot.url)) {
		t.Fatal("unexpected overview")
	}
}
