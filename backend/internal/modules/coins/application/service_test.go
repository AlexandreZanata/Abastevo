package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

const (
	idA = "11111111-1111-4111-8111-111111111111"
	idB = "22222222-2222-4222-8222-222222222222"
	idC = "33333333-3333-4333-8333-333333333333"
	idD = "44444444-4444-4444-8444-444444444444"
)

// countingStore records which use case reached storage.
type countingStore struct {
	Store
	calls   []string
	sampled func() bool
}

func (s *countingStore) hit(name string) { s.calls = append(s.calls, name) }

func (s *countingStore) Wallet(context.Context, Principal, time.Time, bool) (Wallet, error) {
	s.hit("wallet")
	return Wallet{}, nil
}

func (s *countingStore) Join(context.Context, Principal, string, string, time.Time) (Membership, error) {
	s.hit("join")
	return Membership{}, nil
}

func (s *countingStore) Leave(context.Context, Principal, time.Time) (Membership, error) {
	s.hit("leave")
	return Membership{}, nil
}

func (s *countingStore) Redeem(context.Context, Principal, string, domain.Offer, time.Time) (Redemption, error) {
	s.hit("redeem")
	return Redemption{}, nil
}

func (s *countingStore) RecordValidated(context.Context, pgx.Tx, string, string, time.Time) (bool, error) {
	s.hit("record")
	return true, nil
}

func (s *countingStore) Decide(context.Context, pgx.Tx, Decision, time.Time) (DecisionResult, error) {
	s.hit("decide")
	return DecisionResult{}, nil
}

func (s *countingStore) SetSuspension(context.Context, pgx.Tx, SuspensionChange, time.Time) error {
	s.hit("suspend")
	return nil
}

func (s *countingStore) Settle(_ context.Context, _ time.Time, _ int, sampled func() bool) (int, error) {
	s.hit("settle")
	s.sampled = sampled
	return 0, nil
}

// anyTx stands for the caller's transaction, which these tests never use.
type anyTx struct{ pgx.Tx }

func newService() (*Service, *countingStore) {
	store := &countingStore{}
	return &Service{Store: store, Enabled: true, TermsVersion: "coins-terms-v1", NewID: func() (string, error) { return idD, nil }}, store
}

// B-BR-COIN-01, -19: refusals happen before storage.
func TestServiceRefusesBeforeStorage(t *testing.T) {
	signed := Principal{AccountID: idA, FamilyID: idB, ContributorID: idC, KeyID: idD}
	session := Principal{AccountID: idA, FamilyID: idB}
	ctx := context.Background()
	cases := map[string]struct {
		run  func(*Service) error
		want error
	}{
		"wallet without a session":   {func(s *Service) error { _, err := s.Wallet(ctx, Principal{}); return err }, domain.ErrUnauthorized},
		"join without a signature":   {func(s *Service) error { _, err := s.Join(ctx, session, idA, "coins-terms-v1"); return err }, domain.ErrUnauthorized},
		"leave without a signature":  {func(s *Service) error { _, err := s.Leave(ctx, session); return err }, domain.ErrUnauthorized},
		"title without a signature":  {func(s *Service) error { _, err := s.SetGuardian(ctx, session, true); return err }, domain.ErrUnauthorized},
		"redeem without a signature": {func(s *Service) error { _, err := s.Redeem(ctx, session, idA, domain.OfferWeek); return err }, domain.ErrUnauthorized},
		"bad installation":           {func(s *Service) error { _, err := s.Join(ctx, signed, "phone", "coins-terms-v1"); return err }, domain.ErrInvalid},
		"bad terms":                  {func(s *Service) error { _, err := s.Join(ctx, signed, idA, "V 1"); return err }, domain.ErrInvalid},
		"old terms":                  {func(s *Service) error { _, err := s.Join(ctx, signed, idA, "coins-terms-v0"); return err }, domain.ErrTermsOutdated},
		"join while off": {func(s *Service) error {
			s.Enabled = false
			_, err := s.Join(ctx, signed, idA, "coins-terms-v1")
			return err
		}, domain.ErrOff},
		"no terms is off": {func(s *Service) error {
			s.TermsVersion = ""
			_, err := s.Redeem(ctx, signed, idA, domain.OfferWeek)
			return err
		}, domain.ErrOff},
		"unknown offer":   {func(s *Service) error { _, err := s.Redeem(ctx, signed, idA, "gold"); return err }, domain.ErrInvalid},
		"bad operation":   {func(s *Service) error { _, err := s.Redeem(ctx, signed, "1", domain.OfferWeek); return err }, domain.ErrInvalid},
		"large page":      {func(s *Service) error { _, err := s.Ledger(ctx, session, 0, MaxPage+1); return err }, domain.ErrInvalid},
		"negative cursor": {func(s *Service) error { _, err := s.Ledger(ctx, session, -1, 10); return err }, domain.ErrInvalid},
		"half a cursor":   {func(s *Service) error { _, err := s.Visits(ctx, session, VisitCursor{ID: idA}, 10); return err }, domain.ErrInvalid},
		"no transaction":  {func(s *Service) error { _, err := s.RecordValidated(ctx, nil, idA); return err }, domain.ErrInvalid},
		"bad observation": {func(s *Service) error { _, err := s.RecordValidated(ctx, anyTx{}, "1"); return err }, domain.ErrInvalid},
		"no reviewer": {func(s *Service) error {
			_, err := s.Decide(ctx, anyTx{}, Decision{VisitID: idA, Action: Approve})
			return err
		}, domain.ErrInvalid},
		"days on a rejection": {func(s *Service) error {
			_, err := s.Decide(ctx, anyTx{}, Decision{VisitID: idA, Action: Reject, Reviewer: "owner", SuspendDays: 1})
			return err
		}, domain.ErrInvalid},
		"endless days": {func(s *Service) error {
			return s.SetSuspension(ctx, anyTx{}, SuspensionChange{AccountID: idA, Days: MaxSuspensionDays + 1})
		}, domain.ErrInvalid},
		"lift with days": {func(s *Service) error {
			return s.SetSuspension(ctx, anyTx{}, SuspensionChange{AccountID: idA, Lift: true, Days: 1})
		}, domain.ErrInvalid},
		"empty batch":     {func(s *Service) error { _, err := s.Settle(ctx, 0); return err }, domain.ErrInvalid},
		"unbounded batch": {func(s *Service) error { _, err := s.Release(ctx, MaxBatch+1); return err }, domain.ErrInvalid},
		"no storage":      {func(s *Service) error { s.Store = nil; _, err := s.Forget(ctx, 1); return err }, domain.ErrUnavailable},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			service, store := newService()
			if err := c.run(service); !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
			if len(store.calls) != 0 {
				t.Fatalf("storage was reached: %v", store.calls)
			}
		})
	}
}

// B-BR-COIN-19: off creates no visit, and everything already made still ends.
func TestProgramOffStillFinishes(t *testing.T) {
	service, store := newService()
	service.Enabled = false
	ctx := context.Background()
	signed := Principal{AccountID: idA, FamilyID: idB, ContributorID: idC, KeyID: idD}
	if created, err := service.RecordValidated(ctx, anyTx{}, idA); created || err != nil || len(store.calls) != 0 {
		t.Fatalf("visit while off: %v %v %v", created, err, store.calls)
	}
	if _, err := service.RecordPostponed(ctx, anyTx{}, idA); err != nil || len(store.calls) != 1 {
		t.Fatalf("a visit of before was dropped: %v %v", err, store.calls)
	}
	if wallet, err := service.Wallet(ctx, signed); err != nil || wallet.TermsVersion != "coins-terms-v1" {
		t.Fatalf("wallet while off: %+v %v", wallet, err)
	}
	if _, err := service.Leave(ctx, signed); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Settle(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Decide(ctx, anyTx{}, Decision{VisitID: idA, Action: Fraud, Reviewer: "owner"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSuspension(ctx, anyTx{}, SuspensionChange{AccountID: idA, Lift: true}); err != nil {
		t.Fatal(err)
	}
	if len(store.calls) != 6 {
		t.Fatalf("calls: %v", store.calls)
	}
}

// B-BR-COIN-10: the default draw is about one in ten.
func TestDefaultSampleIsOneInTen(t *testing.T) {
	service, store := newService()
	if _, err := service.Settle(context.Background(), 1); err != nil || store.sampled == nil {
		t.Fatalf("no draw: %v", err)
	}
	hits := 0
	for range 20000 {
		if store.sampled() {
			hits++
		}
	}
	if hits < 1700 || hits > 2300 {
		t.Fatalf("%d of 20000 sampled", hits)
	}
}
