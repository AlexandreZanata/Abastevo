package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
)

const (
	adAccount = "11111111-1111-4111-8111-111111111111"
	adFamily  = "22222222-2222-4222-8222-222222222222"
	adSigner  = "33333333-3333-4333-8333-333333333333"
	adKey     = "44444444-4444-4444-8444-444444444444"
	adOp      = "55555555-5555-4555-8555-555555555555"
	adTicket  = "66666666-6666-4666-8666-666666666666"
)

var adClock = time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

type fakeAdStore struct {
	credits  []string
	issued   []string
	offerFor string
	outcome  string
	err      error
}

func (f *fakeAdStore) AdOffer(_ context.Context, p Principal, ticketID string, policy domain.AdRewardPolicy, now time.Time, enabled bool) (domain.AdOffer, error) {
	f.offerFor = p.AccountID + "/" + ticketID
	return policy.Offer(domain.AdLedger{}, now, enabled), f.err
}

func (f *fakeAdStore) IssueAdTicket(_ context.Context, p Principal, operationID, ticketID string, policy domain.AdRewardPolicy, now time.Time) (AdTicketIssue, error) {
	f.issued = append(f.issued, operationID+"/"+ticketID)
	if f.err != nil {
		return AdTicketIssue{}, f.err
	}
	return AdTicketIssue{TicketID: ticketID, ExpiresAt: now.Add(domain.AdTicketLifetime), Offer: policy.Offer(domain.AdLedger{OpenTickets: 1}, now, true)}, nil
}

func (f *fakeAdStore) CreditAdTicket(_ context.Context, ticketID, digest string, _ domain.AdRewardPolicy, _ time.Time) (string, error) {
	f.credits = append(f.credits, ticketID+"/"+digest)
	return f.outcome, f.err
}

type fakeAdVerifier struct {
	callback AdCallback
	err      error
}

func (f fakeAdVerifier) Verify(context.Context, string) (AdCallback, error) { return f.callback, f.err }

func newAdRewards(store *fakeAdStore, verifier AdVerifier) *AdRewards {
	return &AdRewards{
		Store: store, Verifier: verifier, Policy: domain.DefaultAdRewardPolicy(), AdUnit: "ca-app-pub-1234567890123456/1234567890",
		Clock: func() time.Time { return adClock }, NewID: func() string { return adTicket },
	}
}

func TestAdRewardsFailClosedWithoutConfiguration(t *testing.T) {
	store := &fakeAdStore{}
	signed := Principal{AccountID: adAccount, FamilyID: adFamily, ContributorID: adSigner, KeyID: adKey}
	for name, ads := range map[string]*AdRewards{
		"nil":            nil,
		"no unit":        {Store: store, Verifier: fakeAdVerifier{}, Policy: domain.DefaultAdRewardPolicy()},
		"invalid policy": {Store: store, Verifier: fakeAdVerifier{}, Policy: domain.AdRewardPolicy{}, AdUnit: "ca-app-pub-1234567890123456/1234567890"},
		"bad unit":       {Store: store, Verifier: fakeAdVerifier{}, Policy: domain.DefaultAdRewardPolicy(), AdUnit: "1234567890"},
		"no verifier":    {Store: store, Policy: domain.DefaultAdRewardPolicy(), AdUnit: "ca-app-pub-1234567890123456/1234567890"},
	} {
		if ads.Configured() {
			t.Fatalf("%s: configured", name)
		}
		if _, err := ads.IssueTicket(context.Background(), signed, adOp); !errors.Is(err, domain.ErrUnavailable) {
			t.Fatalf("%s: ticket while off: %v", name, err)
		}
		if _, err := ads.Callback(context.Background(), "a=b"); !errors.Is(err, domain.ErrUnavailable) {
			t.Fatalf("%s: callback while off: %v", name, err)
		}
	}
	if len(store.issued) != 0 || len(store.credits) != 0 {
		t.Fatal("an unconfigured channel reached the store")
	}
	// The offer still answers, saying the channel is off.
	off := &AdRewards{Store: store, Policy: domain.DefaultAdRewardPolicy(), Clock: func() time.Time { return adClock }}
	offer, err := off.Offer(context.Background(), Principal{AccountID: adAccount, FamilyID: adFamily}, "")
	if err != nil || offer.Enabled || offer.CanRequest || offer.Reason != domain.AdOff {
		t.Fatalf("off offer: %+v %v", offer, err)
	}
}

func TestAdTicketNeedsSignedOwnerAndValidOperation(t *testing.T) {
	store := &fakeAdStore{}
	ads := newAdRewards(store, fakeAdVerifier{})
	for name, p := range map[string]Principal{
		"no signer":   {AccountID: adAccount, FamilyID: adFamily},
		"no key":      {AccountID: adAccount, FamilyID: adFamily, ContributorID: adSigner},
		"bad account": {AccountID: "x", FamilyID: adFamily, ContributorID: adSigner, KeyID: adKey},
	} {
		if _, err := ads.IssueTicket(context.Background(), p, adOp); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	signed := Principal{AccountID: adAccount, FamilyID: adFamily, ContributorID: adSigner, KeyID: adKey}
	if _, err := ads.IssueTicket(context.Background(), signed, "not-a-uuid"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("invalid operation: %v", err)
	}
	issue, err := ads.IssueTicket(context.Background(), signed, adOp)
	if err != nil || issue.TicketID != adTicket || len(store.issued) != 1 || store.issued[0] != adOp+"/"+adTicket {
		t.Fatalf("issue: %+v %v %v", issue, err, store.issued)
	}
}

func TestAdOfferRefusesAnotherOwnersTicketShape(t *testing.T) {
	store := &fakeAdStore{}
	ads := newAdRewards(store, fakeAdVerifier{})
	if _, err := ads.Offer(context.Background(), Principal{AccountID: adAccount, FamilyID: adFamily}, "nope"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("malformed ticket id: %v", err)
	}
	if _, err := ads.Offer(context.Background(), Principal{AccountID: adAccount}, ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("missing session family: %v", err)
	}
	offer, err := ads.Offer(context.Background(), Principal{AccountID: adAccount, FamilyID: adFamily}, adTicket)
	if err != nil || !offer.Enabled || store.offerFor != adAccount+"/"+adTicket {
		t.Fatalf("offer: %+v %v %s", offer, err, store.offerFor)
	}
}

func TestAdCallbackCreditsOnlyVerifiedTicketsOfTheConfiguredUnit(t *testing.T) {
	valid := AdCallback{AdUnit: "1234567890", CustomData: adTicket, TransactionID: "tx-1"}
	cases := []struct {
		name     string
		verifier fakeAdVerifier
		want     string
		wantErr  error
		credits  int
	}{
		{"bad signature", fakeAdVerifier{err: ErrAdSignature}, "", domain.ErrInvalid, 0},
		{"malformed", fakeAdVerifier{err: ErrAdMalformed}, "", domain.ErrInvalid, 0},
		{"keys down", fakeAdVerifier{err: ErrAdKeys}, "", domain.ErrUnavailable, 0},
		{"other unit", fakeAdVerifier{callback: AdCallback{AdUnit: "999", CustomData: adTicket, TransactionID: "tx-1"}}, AdOutcomeWrongUnit, nil, 0},
		{"no ticket (AdMob test call)", fakeAdVerifier{callback: AdCallback{AdUnit: "1234567890", TransactionID: "tx-1"}}, AdOutcomeNoTicket, nil, 0},
		{"no transaction", fakeAdVerifier{callback: AdCallback{AdUnit: "1234567890", CustomData: adTicket}}, AdOutcomeNoTicket, nil, 0},
		{"verified", fakeAdVerifier{callback: valid}, AdOutcomeCredited, nil, 1},
	}
	for _, c := range cases {
		store := &fakeAdStore{outcome: AdOutcomeCredited}
		got, err := newAdRewards(store, c.verifier).Callback(context.Background(), "raw")
		if got != c.want || !errors.Is(err, c.wantErr) || len(store.credits) != c.credits {
			t.Fatalf("%s: %q %v credits=%v", c.name, got, err, store.credits)
		}
	}
	store := &fakeAdStore{outcome: AdOutcomeCredited}
	if _, err := newAdRewards(store, fakeAdVerifier{callback: valid}).Callback(context.Background(), "raw"); err != nil {
		t.Fatal(err)
	}
	if store.credits[0] != adTicket+"/"+domain.AdTransactionDigest("tx-1") {
		t.Fatalf("the store must receive the ticket and the transaction digest only: %v", store.credits)
	}
}

func TestAdRewardsSecondUnitOnlyAfterVerifiedConfiguration(t *testing.T) {
	const ios = "ca-app-pub-1234567890123456/1234567891"
	p := Principal{AccountID: adAccount, FamilyID: adFamily, ContributorID: adSigner, KeyID: adKey}
	for _, unit := range []string{"", "bad", "ca-app-pub-2234567890123456/1234567891", "ca-app-pub-1234567890123456/1234567890", ios} {
		store := &fakeAdStore{outcome: AdOutcomeCredited}
		v := fakeAdVerifier{callback: AdCallback{AdUnit: "1234567891", CustomData: adTicket, TransactionID: "test"}}
		ads := newAdRewards(store, v)
		ads.IOSAdUnit = unit
		want := ""
		if unit == ios {
			want = ios
		}
		offer, err := ads.Offer(t.Context(), p, "")
		if err != nil || !offer.Enabled || offer.IOSAdUnit != want {
			t.Fatal("wrong offer")
		}
		issued, err := ads.IssueTicket(t.Context(), p, adOp)
		if err != nil || issued.Offer.IOSAdUnit != want {
			t.Fatal("wrong issued offer")
		}
		result, err := ads.Callback(t.Context(), "test")
		if err != nil || (result == AdOutcomeCredited) != (unit == ios) || (len(store.credits) == 1) != (unit == ios) {
			t.Fatal("incorrect secondary unit admission")
		}
		v.callback.AdUnit = "1234567890"
		ads.Verifier = v
		if result, err = ads.Callback(t.Context(), "test"); err != nil || result != AdOutcomeCredited {
			t.Fatal("primary unit unavailable")
		}
		v.err = domain.ErrInvalid
		ads.Verifier = v
		if _, err = ads.Callback(t.Context(), "test"); !errors.Is(err, domain.ErrInvalid) {
			t.Fatal("unverified callback admitted")
		}
		ads.Verifier = nil
		off, err := ads.Offer(t.Context(), p, "")
		if err != nil || off.Enabled || off.IOSAdUnit != "" {
			t.Fatal("off offer advertised iOS")
		}
	}
}
