package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	parent "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	evidenceapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type fakeSessions struct {
	status   string
	verified int
	rejected int
	reasons  []string
}

func (f *fakeSessions) Session(_ context.Context, id string) (domain.Session, error) {
	if id == "" {
		return domain.Session{}, errors.New("unknown session")
	}
	now := time.Now()
	s, _, err := domain.NewSession(domain.Params{
		ID: id, ContributorRef: "tok-c1",
		ClientSessionID: "upl-1", MIME: "image/jpeg", DeclaredBytes: 100,
		ClaimedSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		QuarantineKey: "q/k", CreatedAt: now,
	})
	if err != nil {
		panic(err)
	}
	s.Status = f.status
	return s, nil
}

func (f *fakeSessions) RecordVerifiedGuarded(_ context.Context, sessionID string, obj parent.ObjectData, authority evidenceapp.FinalWrite) (string, error) {
	if authority.Nonce == "" && !authority.Reused {
		return "", domain.ErrBadTransition
	}
	f.verified++
	return "e0000000-0000-4000-8000-000000000009", nil
}

func (f *fakeSessions) RecordRejected(_ context.Context, sessionID string, reasons []string) error {
	f.rejected++
	f.reasons = append([]string{}, reasons...)
	return nil
}

func testHandler(store *fakeSessions, verify func(context.Context, domain.Session) (evidenceapp.Outcome, error)) Verify {
	return Verify{
		Store:  store,
		Verify: verify,
		NewID:  func() (string, error) { return "e0000000-0000-4000-8000-000000000009", nil },
	}
}

func okOutcome() evidenceapp.Outcome {
	return evidenceapp.Outcome{Write: evidenceapp.FinalWrite{Nonce: "fixture-authority"}, FinalKey: "f/x", SourceSHA256: "a", Width: 4, Height: 4}
}

func TestHandleRejectsBadPayload(t *testing.T) {
	h := testHandler(&fakeSessions{}, func(context.Context, domain.Session) (evidenceapp.Outcome, error) {
		return okOutcome(), nil
	})
	for name, raw := range map[string]string{
		"malformed":  `{`,
		"version":    `{"version":2,"upload_id":"s1"}`,
		"empty-id":   `{"version":1,"upload_id":"  "}`,
		"missing-id": `{"version":1}`,
	} {
		if err := h.Handle(context.Background(), jobs.Job{ID: "job-1", Payload: []byte(raw)}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := (Verify{}).Handle(context.Background(), jobs.Job{ID: "job-1", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); err == nil {
		t.Error("nil dependencies accepted")
	}
}

func TestHandleTerminalIsIdempotent(t *testing.T) {
	for _, state := range []string{domain.StateReady, domain.StateRejected, domain.StateExpired} {
		store := &fakeSessions{status: state}
		called := false
		h := testHandler(store, func(context.Context, domain.Session) (evidenceapp.Outcome, error) {
			called = true
			return okOutcome(), nil
		})
		if err := h.Handle(context.Background(), jobs.Job{ID: "j", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		if called || store.verified+store.rejected != 0 {
			t.Errorf("%s replay caused work", state)
		}
	}
}

func TestHandleSpuriousIssuedFails(t *testing.T) {
	// A verify job for a never-completed session is a bug, not a pass:
	// fail toward DEAD with cause instead of succeeding silently.
	h := testHandler(&fakeSessions{status: domain.StateIssued}, func(context.Context, domain.Session) (evidenceapp.Outcome, error) {
		return okOutcome(), nil
	})
	if err := h.Handle(context.Background(), jobs.Job{ID: "j", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); err == nil {
		t.Error("issued session completed")
	}
}

func TestHandleVerifiesAndPersists(t *testing.T) {
	store := &fakeSessions{status: domain.StateVerifying}
	var got domain.Session
	h := testHandler(store, func(_ context.Context, s domain.Session) (evidenceapp.Outcome, error) {
		got = s
		return okOutcome(), nil
	})
	if err := h.Handle(context.Background(), jobs.Job{ID: "j", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); err != nil {
		t.Fatalf("handle = %v", err)
	}
	if got.ID != "s1" || store.verified != 1 {
		t.Errorf("verified = %d for %q", store.verified, got.ID)
	}
}

// B-BR-C03: the stored copy belongs to the first submission. A READY session
// without a photo of its own can never be read or sent again.
func TestHandleRefusesAPhotoThatIsAlreadyStored(t *testing.T) {
	store := &fakeSessions{status: domain.StateVerifying}
	h := testHandler(store, func(context.Context, domain.Session) (evidenceapp.Outcome, error) {
		out := okOutcome()
		out.Write = evidenceapp.FinalWrite{Reused: true}
		return out, nil
	})
	if err := h.Handle(context.Background(), jobs.Job{ID: "j", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); err != nil {
		t.Fatal(err)
	}
	if store.verified != 0 || store.rejected != 1 || len(store.reasons) != 1 || store.reasons[0] != evidenceapp.ReasonDuplicatePhoto {
		t.Fatalf("verified %d, rejected %d for %v", store.verified, store.rejected, store.reasons)
	}
}

func TestHandleMapsRejectionAndTransient(t *testing.T) {
	store := &fakeSessions{status: domain.StateVerifying}
	rejecting := testHandler(store, func(context.Context, domain.Session) (evidenceapp.Outcome, error) {
		return evidenceapp.Outcome{}, &evidenceapp.RejectionError{Reasons: []string{"invalid-image"}}
	})
	if err := rejecting.Handle(context.Background(), jobs.Job{ID: "j", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); err != nil {
		t.Fatalf("rejection = %v", err)
	}
	if store.rejected != 1 || len(store.reasons) != 1 || store.reasons[0] != "invalid-image" {
		t.Errorf("rejected = %d %v", store.rejected, store.reasons)
	}
	boom := errors.New("r2 down")
	failing := testHandler(store, func(context.Context, domain.Session) (evidenceapp.Outcome, error) {
		return evidenceapp.Outcome{}, boom
	})
	if err := failing.Handle(context.Background(), jobs.Job{ID: "j", Payload: []byte(`{"version":1,"upload_id":"s1"}`)}); !errors.Is(err, boom) {
		t.Errorf("transient = %v", err)
	}
}

func TestVerifyRetriesOutliveAShortOutage(t *testing.T) {
	var handler jobs.Handler = Verify{}
	backoff, ok := handler.(jobs.Backoff)
	if !ok {
		t.Fatal("verification retries at the flat default of the dispatcher")
	}
	const attempts = 5 // as cmd/api enqueues the job
	var span, previous time.Duration
	for attempt := int32(1); attempt < attempts; attempt++ {
		delay := backoff.RetryDelay(attempt)
		if delay <= previous {
			t.Errorf("attempt %d waits %s, not longer than %s", attempt, delay, previous)
		}
		previous = delay
		span += delay
	}
	if span < 30*time.Minute || span >= time.Hour {
		t.Errorf("attempts span %s, want 30 minutes to one hour", span)
	}
	// Replayed jobs may exceed the usual attempts.
	for _, attempt := range []int32{-1, 0, 5, 1000} {
		if delay := backoff.RetryDelay(attempt); delay < time.Minute || delay > 30*time.Minute {
			t.Errorf("attempt %d waits %s", attempt, delay)
		}
	}
}
