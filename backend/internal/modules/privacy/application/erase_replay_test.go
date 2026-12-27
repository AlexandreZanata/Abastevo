package application

import (
	"context"
	"errors"
	"testing"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
)

// SEC04-D lost responses and partial restores (AUD-05, B-BR-016): a
// retried intent converges on the recorded request; a restored ledger
// holding only some scopes replays exactly those scopes and stamps
// them; worker failure in one scope marks the request without
// touching the others (covered in erase_test.go).

func TestLostResponseConvergesOnRecordedIntent(t *testing.T) {
	store := newFakeEraseStore()
	p := erasePorts(store)
	dto := EraseDTO{ClientSubmissionID: "erase-lost-1", Reason: "owner request"}
	first, err := RequestDeletion(context.Background(), p, "c-lost", dto)
	if err != nil || first.Replayed {
		t.Fatalf("first intent = %+v, %v", first, err)
	}
	// The response never arrived: the identical retry converges on the
	// recorded request instead of minting a second job.
	second, err := RequestDeletion(context.Background(), p, "c-lost", dto)
	if err != nil || !second.Replayed || second.RequestID != first.RequestID {
		t.Fatalf("retry = %+v, %v, want replay of %q", second, err, first.RequestID)
	}
}

func TestPartialRestoreReplaysRecordedScopesOnly(t *testing.T) {
	store := newFakeEraseStore()
	p := erasePorts(store)
	dto := EraseDTO{ClientSubmissionID: "erase-partial-1", Reason: "owner request"}
	if _, err := RequestDeletion(context.Background(), p, "c-partial", dto); err != nil {
		t.Fatal(err)
	}
	if _, err := Erase(context.Background(), p, "c-partial", dto); err != nil {
		t.Fatalf("erase: %v", err)
	}
	// Simulate a partial restore: only the identity and community
	// ledger rows survived. Replay runs exactly those scopes and
	// stamps them; missing scopes are not invented.
	for id, e := range store.ledger {
		if e.Scope != "IDENTITY" && e.Scope != "COMMUNITY" {
			delete(store.ledger, id)
		}
	}
	report, err := ReplayLedger(context.Background(), erasePorts(store), "c-partial")
	if err != nil {
		t.Fatalf("partial replay: %v", err)
	}
	if !report.IdentityRevoked || report.ObsUnlinked == 0 {
		t.Errorf("partial report = %+v, want recorded scopes applied", report)
	}
	if report.SessionsPurged != 0 || report.TrainingRevoked != 0 || report.TrustUnlinked != 0 {
		t.Errorf("partial report = %+v, want unrestored scopes untouched", report)
	}
	entries, err := store.ListLedger(context.Background(), "c-partial")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.ReplayedAt.IsZero() {
			t.Errorf("scope %q unstamped after replay", e.Scope)
		}
	}
}

// A scope whose ledger row was not stamped is still pending after a restore, so
// the replay reports it. The other scopes run, and repeating it ends the work.
func TestReplayLedgerReportsUnstampedRows(t *testing.T) {
	store := newFakeEraseStore()
	if _, err := Erase(context.Background(), erasePorts(store), "c1", EraseDTO{ClientSubmissionID: "erase-1", Reason: "owner request"}); err != nil {
		t.Fatal(err)
	}
	store.failStamp = domain.ScopeEvidence
	if _, err := ReplayLedger(context.Background(), erasePorts(store), "c1"); !errors.Is(err, errStamp) {
		t.Errorf("replay = %v, want the stamp failure", err)
	}
	if len(store.replays) != 5 {
		t.Errorf("stamped rows = %d, want the 5 other scopes", len(store.replays))
	}
	store.failStamp = ""
	if _, err := ReplayLedger(context.Background(), erasePorts(store), "c1"); err != nil || len(store.replays) != 6 {
		t.Errorf("repeated replay = %v with %d stamped rows", err, len(store.replays))
	}
}

func TestReplayLedgerUsesTheReferenceOfEachScope(t *testing.T) {
	store := newFakeEraseStore()
	if _, err := Erase(context.Background(), erasePorts(store), "c1", EraseDTO{ClientSubmissionID: "erase-1", Reason: "owner request"}); err != nil {
		t.Fatal(err)
	}
	for id, e := range store.ledger {
		e.ContributorRef = "ref-" + e.Scope
		store.ledger[id] = e
	}
	p := erasePorts(store)
	trust, community, evidence, training := &fakeTrust{}, &fakeCommunity{}, &fakeEvidence{}, &fakeTraining{}
	p.Trust, p.Community, p.Evidence, p.Training = trust, community, evidence, training
	if _, err := ReplayLedger(context.Background(), p, "c1"); err != nil {
		t.Fatal(err)
	}
	_, unlinked := community.unlinked["ref-"+domain.ScopeCommunity]
	for scope, ok := range map[string]bool{
		domain.ScopeTrust: trust.erased["ref-"+domain.ScopeTrust], domain.ScopeCommunity: unlinked,
		domain.ScopeEvidence: evidence.purged["ref-"+domain.ScopeEvidence], domain.ScopeTraining: training.ref == "ref-"+domain.ScopeTraining,
	} {
		if !ok {
			t.Errorf("scope %s ran with the reference of another scope", scope)
		}
	}
}
