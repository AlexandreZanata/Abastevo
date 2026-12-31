package adapters_test

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/adapters"
	orgbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/domain"
	payment "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/application"
	paydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
)

// B-BR-EMP-618: the Lean model of the settlement (Emp6Settlement.lean) receives an outcome that is already decided. It
// is decided here: only a received charge that nobody adjusted, refunded, disputed or deleted is settled.
func TestCompanyAsaasNeverSettlesAnAdjustedDisputedRefundedOrUnpaidCharge(t *testing.T) {
	const org, subscription = "df12742d-7361-4308-ad01-0167408e778a", "f47e25cb-6e1c-425d-89e3-44c3133fcb62"
	id, err := kernel.ParseOrgID(org)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	event := asaasReceived()
	for _, c := range []struct {
		name    string
		change  func(*payment.CompanyPixProof)
		settled bool
	}{
		{"received", func(*payment.CompanyPixProof) {}, true},
		{"refunded or disputed", func(p *payment.CompanyPixProof) { p.RefundedOrDisputed = true }, false},
		{"adjusted", func(p *payment.CompanyPixProof) { p.Adjusted = true }, false},
		{"deleted", func(p *payment.CompanyPixProof) { p.Deleted = true }, false},
		{"confirmed only", func(p *payment.CompanyPixProof) { p.Status = "CONFIRMED" }, false},
		{"overdue", func(p *payment.CompanyPixProof) { p.Status = "OVERDUE" }, false},
		{"without a payment day", func(p *payment.CompanyPixProof) { p.PaidOn = time.Time{} }, false},
		{"paid after it was seen", func(p *payment.CompanyPixProof) { p.PaidOn = event.ReceivedAt.Add(time.Hour) }, false},
		{"another charge", func(p *payment.CompanyPixProof) { p.ID = "pay_other" }, false},
		{"another environment", func(p *payment.CompanyPixProof) { p.Environment = paydomain.EnvironmentProduction }, false},
		{"another method", func(p *payment.CompanyPixProof) { p.Method = "BOLETO" }, false},
		{"without its authorization", func(p *payment.CompanyPixProof) { p.SubscriptionID = "sub_synthetic" }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			proof := payment.CompanyPixProof{ID: event.ResourceID, CustomerID: "cus_synthetic",
				ExternalReference: "abv_org:" + org + ":" + subscription, Environment: paydomain.EnvironmentTest,
				Method: "PIX", Status: "RECEIVED", PaidOn: event.ReceivedAt.Add(-time.Hour), Amount: paydomain.BRL(1723)}
			c.change(&proof)
			probe := &settlementProbe{}
			processor := adapters.AsaasSettlement{Resources: companyPixStub{proof: proof},
				Bindings: asaasBindingStub{orgbilling.BillingBinding{Scope: scope, SubscriptionID: subscription}},
				Record:   probe, Personal: probe, Inbox: probe, Merchant: event.Merchant,
				Environment: paydomain.EnvironmentTest, AutomaticAllowed: true}
			if err := processor.Process(t.Context(), event); err != nil || probe.personal != 0 {
				t.Fatalf("err=%v personal=%d", err, probe.personal)
			}
			recorded, state := 0, "CONFLICT"
			if c.settled {
				recorded, state = 1, "PROCESSED"
			}
			if probe.recorded != recorded || probe.marked != state {
				t.Fatalf("recorded=%d marked=%q, want %d and %q", probe.recorded, probe.marked, recorded, state)
			}
		})
	}
}
