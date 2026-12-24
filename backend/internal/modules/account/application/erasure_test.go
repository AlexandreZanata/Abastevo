package application

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type recoveryStore struct {
	claim                 ErasureClaim
	found                 bool
	ackCalled, ackSuccess bool
	ackErr                error
	acked                 ErasureClaim
}

func (s *recoveryStore) ClaimErasure(context.Context, string, int64) (ErasureClaim, bool, error) {
	return s.claim, s.found, nil
}
func (s *recoveryStore) FinishErasure(ctx context.Context, claim ErasureClaim, success bool, _ int64) error {
	s.acked = claim
	s.ackCalled = true
	s.ackSuccess = success
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.ackErr
}
func TestRecoveryAcknowledgesFailureAfterCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &recoveryStore{claim: ErasureClaim{AccountID: "a1", ContributorID: "c1", Nonce: "n1"}, found: true}
	scopeErr := errors.New("reply lost after effect")
	r := ErasureRecovery{Store: store, NewNonce: func() (string, error) { return "n1", nil }, Now: time.Now, EraseFeedback: func(context.Context, string) error { cancel(); return scopeErr }, EraseContributor: func(context.Context, string, string) error { t.Fatal("subsequent scope ran after failure"); return nil }}
	if err := r.Reconcile(ctx); !errors.Is(err, scopeErr) {
		t.Fatal(err)
	}
	if !store.ackCalled || store.ackSuccess {
		t.Fatal("failed scope falsely completed or acknowledgement was lost")
	}
}
func TestRecoveryDoesNotCompleteWhenAcknowledgementFails(t *testing.T) {
	store := &recoveryStore{claim: ErasureClaim{AccountID: "a1", Nonce: "n1"}, found: true, ackErr: errors.New("database unavailable")}
	r := ErasureRecovery{Store: store, NewNonce: func() (string, error) { return "n1", nil }, Now: time.Now, EraseFeedback: func(context.Context, string) error { return nil }, EraseContributor: func(context.Context, string, string) error { t.Fatal("binding-free account expanded"); return nil }}
	if err := r.Reconcile(context.Background()); !errors.Is(err, store.ackErr) {
		t.Fatal(err)
	}
}

// The private data scope (ledger, alerts) never holds back the contributor
// scope, nor the reverse; a finished contributor is recorded even while the
// request stays open; a real failure is never reported as mere pending work.
func TestRecoveryKeepsItsScopesIndependent(t *testing.T) {
	broken, private := errors.New("contributor broken"), errors.New("ledger broken")
	for name, c := range map[string]struct {
		feedback, contributor, private error
		ran                            []string
		erased                         bool
		want, not                      []error
	}{
		"private failing":      {private: private, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{private}},
		"private pending":      {private: ErrErasurePending, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{ErrErasurePending}},
		"feedback failing":     {feedback: broken, ran: []string{"feedback", "private"}, want: []error{broken}},
		"failure then pending": {contributor: broken, private: ErrErasurePending, ran: []string{"feedback", "contributor", "private"}, want: []error{broken}, not: []error{ErrErasurePending}},
		"pending then failure": {feedback: ErrErasurePending, private: private, ran: []string{"feedback", "private"}, want: []error{private}, not: []error{ErrErasurePending}},
	} {
		store := &recoveryStore{claim: ErasureClaim{AccountID: "a1", ContributorID: "c1", Nonce: "n1"}, found: true}
		var ran []string
		r := ErasureRecovery{Store: store, NewNonce: func() (string, error) { return "n1", nil }, Now: time.Now,
			EraseFeedback: func(context.Context, string) error { ran = append(ran, "feedback"); return c.feedback },
			EraseContributor: func(context.Context, string, string) error {
				ran = append(ran, "contributor")
				return c.contributor
			},
			ErasePrivate: func(context.Context, ErasureClaim) error { ran = append(ran, "private"); return c.private },
		}
		err := r.Reconcile(context.Background())
		if !slices.Equal(ran, c.ran) || store.ackSuccess || store.acked.ContributorErased != c.erased {
			t.Error(name, ran, store.ackSuccess, store.acked.ContributorErased)
		}
		for _, want := range c.want {
			if !errors.Is(err, want) {
				t.Error(name, "lost", want, err)
			}
		}
		for _, not := range c.not {
			if errors.Is(err, not) {
				t.Error(name, "reports", not, err)
			}
		}
	}
}
