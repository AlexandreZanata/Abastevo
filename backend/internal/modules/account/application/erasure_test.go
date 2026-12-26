package application

import (
	"context"
	"errors"
	"fmt"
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
	found := s.found
	s.found = false // a claimed request is leased, then postponed or done
	return s.claim, found, nil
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

// The scopes of the account, of the identity and of the private data (ledger,
// alerts) never hold each other back; a finished contributor is recorded even
// while the request stays open; a real failure is never reported as mere
// pending work.
func TestRecoveryKeepsItsScopesIndependent(t *testing.T) {
	broken, other, private := errors.New("contributor broken"), errors.New("identity broken"), errors.New("ledger broken")
	for name, c := range map[string]struct {
		feedback, contributor, private error
		ran                            []string
		erased                         bool
		want, not                      []error
	}{
		"private failing":      {private: private, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{private}},
		"private pending":      {private: ErrErasurePending, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{ErrErasurePending}},
		"feedback failing":     {feedback: broken, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{broken}},
		"feedback pending":     {feedback: ErrErasurePending, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{ErrErasurePending}},
		"all failing":          {feedback: broken, contributor: other, private: private, ran: []string{"feedback", "contributor", "private"}, want: []error{broken, other, private}},
		"failure then pending": {contributor: broken, private: ErrErasurePending, ran: []string{"feedback", "contributor", "private"}, want: []error{broken}, not: []error{ErrErasurePending}},
		"pending then failure": {feedback: ErrErasurePending, private: private, ran: []string{"feedback", "contributor", "private"}, erased: true, want: []error{private}, not: []error{ErrErasurePending}},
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

// Every scope runs in order, whatever the ones before it answered. Work left is
// reported as such only while nothing failed.
func TestEraseScopesRunsEveryScope(t *testing.T) {
	first, second := errors.New("first broken"), errors.New("second broken")
	for name, c := range map[string]struct {
		answers   []error
		cancelAt  int
		ran       int
		want, not []error
	}{
		"all done":              {answers: []error{nil, nil, nil}, ran: 3},
		"none":                  {},
		"failures":              {answers: []error{first, nil, second}, ran: 3, want: []error{first, second}, not: []error{ErrErasurePending}},
		"work left":             {answers: []error{ErrErasurePending, nil, ErrErasurePending}, ran: 3, want: []error{ErrErasurePending}},
		"work left and failure": {answers: []error{ErrErasurePending, first, ErrErasurePending}, ran: 3, want: []error{first}, not: []error{ErrErasurePending}},
		"ended after a success": {answers: []error{nil, nil, nil}, cancelAt: 1, ran: 1, want: []error{ErrErasurePending}},
		"ended by a failure":    {answers: []error{nil, first, nil}, cancelAt: 2, ran: 2, want: []error{first}, not: []error{ErrErasurePending}},
		"ended in the last":     {answers: []error{nil, nil}, cancelAt: 2, ran: 2},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		var ran []int
		var scopes []EraseScope
		for i, answer := range c.answers {
			scopes = append(scopes, func(_ context.Context, account string) error {
				if ran = append(ran, i+1); account != "a1" {
					t.Errorf("%s: scope %d got account %q", name, i+1, account)
				}
				if c.cancelAt == i+1 {
					cancel()
				}
				return answer
			})
		}
		err := EraseScopes(ctx, "a1", scopes...)
		cancel()
		if len(ran) != c.ran || !slices.IsSorted(ran) || (err == nil) != (len(c.want) == 0) {
			t.Errorf("%s: ran %v, answered %v", name, ran, err)
		}
		for _, want := range c.want {
			if !errors.Is(err, want) {
				t.Errorf("%s lost %v: %v", name, want, err)
			}
		}
		for _, not := range c.not {
			if errors.Is(err, not) {
				t.Errorf("%s reports %v: %v", name, not, err)
			}
		}
	}
}

func TestEraseInBatchesKeepsWorkLeftPending(t *testing.T) {
	broken := errors.New("broken")
	for _, c := range []struct {
		done      bool
		err, want error
	}{{true, nil, nil}, {false, nil, ErrErasurePending}, {false, broken, broken}, {true, broken, broken}} {
		scope := EraseInBatches(func(context.Context, string) (bool, error) { return c.done, c.err })
		if err := scope(context.Background(), "a1"); err != c.want {
			t.Errorf("done %v, error %v = %v", c.done, c.err, err)
		}
	}
}

type recoveryQueue struct {
	due      []ErasureClaim
	finished []string
	ackErr   error
}

func (s *recoveryQueue) ClaimErasure(_ context.Context, nonce string, _ int64) (ErasureClaim, bool, error) {
	if len(s.due) == 0 {
		return ErasureClaim{}, false, nil
	}
	claim := s.due[0]
	s.due, claim.Nonce = s.due[1:], nonce
	return claim, true, nil
}
func (s *recoveryQueue) FinishErasure(_ context.Context, claim ErasureClaim, success bool, _ int64) error {
	s.finished = append(s.finished, fmt.Sprintf("%s %s %v", claim.AccountID, claim.Nonce, success))
	return s.ackErr
}

// A request that does not end leaves its run to the next one due, each under
// its own lease. A run that advanced a request, lost its acknowledgement or was
// cancelled claims nothing more.
func TestRecoveryGoesOnAfterARequestThatDoesNotEnd(t *testing.T) {
	broken := errors.New("scope broken")
	for name, c := range map[string]struct {
		scopes    map[string]error
		ackErr    error
		cancelled bool
		finished  []string
		want, not error
	}{
		"failed then done":    {scopes: map[string]error{"a1": broken}, finished: []string{"a1 n1 false", "a2 n2 true"}, want: broken},
		"pending then done":   {scopes: map[string]error{"a1": ErrErasurePending}, finished: []string{"a1 n1 false", "a2 n2 true"}, want: ErrErasurePending},
		"pending then failed": {scopes: map[string]error{"a1": ErrErasurePending, "a2": broken}, finished: []string{"a1 n1 false", "a2 n2 false", "a3 n3 true"}, want: broken, not: ErrErasurePending},
		"done":                {finished: []string{"a1 n1 true"}},
		"none ends":           {scopes: map[string]error{"a1": broken, "a2": broken, "a3": broken}, finished: []string{"a1 n1 false", "a2 n2 false", "a3 n3 false"}, want: broken},
		"lost acknowledgement": {scopes: map[string]error{"a1": broken}, ackErr: errors.New("database unavailable"),
			finished: []string{"a1 n1 false"}, want: broken},
		"cancelled": {scopes: map[string]error{"a1": broken}, cancelled: true, finished: []string{"a1 n1 false"}, want: broken},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		store := &recoveryQueue{due: []ErasureClaim{{AccountID: "a1"}, {AccountID: "a2"}, {AccountID: "a3"}}, ackErr: c.ackErr}
		nonces := 0
		r := ErasureRecovery{Store: store, Now: time.Now,
			NewNonce: func() (string, error) { nonces++; return fmt.Sprintf("n%d", nonces), nil },
			EraseFeedback: func(_ context.Context, account string) error {
				if c.cancelled {
					cancel()
				}
				return c.scopes[account]
			},
			EraseContributor: func(context.Context, string, string) error { return nil },
		}
		err := r.Reconcile(ctx)
		cancel()
		if !slices.Equal(store.finished, c.finished) {
			t.Errorf("%s: finished %v, want %v", name, store.finished, c.finished)
		}
		if !errors.Is(err, c.want) || (c.not != nil && errors.Is(err, c.not)) {
			t.Errorf("%s = %v", name, err)
		}
	}
}
