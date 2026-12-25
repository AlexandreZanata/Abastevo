//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
)

// Stamping a ledger row twice is fine; stamping one that is not there is not.
func TestMarkLedgerReplayedRefusesARowThatIsNotThere(t *testing.T) {
	s, _ := freshStore(t)
	ctx := context.Background()
	at := time.Now().Truncate(time.Millisecond)
	entry, err := domain.NewLedgerEntry(domain.LedgerParams{
		ID: "d0000000-0000-4000-8000-000000000001", ContributorID: "c1", ContributorRef: "tok-c1",
		Scope: domain.ScopeIdentity, Reason: "r", OccurredAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RecordLedger(ctx, entry); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.MarkLedgerReplayed(ctx, entry.ID, at); err != nil {
			t.Fatalf("stamp = %v", err)
		}
	}
	if rows, err := s.ListLedger(ctx, "c1"); err != nil || len(rows) != 1 || !rows[0].ReplayedAt.Equal(at) {
		t.Fatalf("ledger = %+v, %v", rows, err)
	}
	if err := s.MarkLedgerReplayed(ctx, "d0000000-0000-4000-8000-000000000002", at); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing row = %v, want %v", err, domain.ErrNotFound)
	}
}
