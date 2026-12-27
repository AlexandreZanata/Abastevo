package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// The run walks every page, unlinks only what the account side settled and
// reports the oldest erasure it found.
func TestForgetErasedIdentitiesUnlinksOnlyWhatIsSettled(t *testing.T) {
	now := time.Date(2027, time.March, 1, 12, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -50)
	var all []ErasedIdentity
	for i := range ErasedIdentitiesPage + 5 {
		all = append(all, ErasedIdentity{ContributorID: fmt.Sprintf("identity-%03d", i), ErasedAt: now.AddDate(0, 0, -36-i%4)})
	}
	var forgotten, unlinked []string
	ports := ErasedIdentityPorts{
		RuleSince: since,
		List: func(_ context.Context, ruleSince, before time.Time, after string, limit int) ([]ErasedIdentity, error) {
			if !ruleSince.Equal(since) || !before.Equal(now.AddDate(0, 0, -35)) {
				t.Errorf("window %v to %v", ruleSince, before)
			}
			from := slices.IndexFunc(all, func(i ErasedIdentity) bool { return i.ContributorID > after })
			if from < 0 {
				return nil, nil
			}
			return all[from:min(from+limit, len(all))], nil
		},
		Forget: func(_ context.Context, ids []string, _ time.Time) ([]string, int64, error) {
			forgotten = append(forgotten, ids...)
			return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "identity-003" }), int64(2 * len(ids)), nil
		},
		Unlink: func(_ context.Context, ids []string, _ time.Time) (int64, error) {
			unlinked = append(unlinked, ids...)
			return int64(len(ids)), nil
		},
	}
	report, err := ForgetErasedIdentities(context.Background(), ports, now)
	if err != nil || len(forgotten) != len(all) || len(unlinked) != len(all)-1 || slices.Contains(unlinked, "identity-003") {
		t.Fatal(len(forgotten), len(unlinked), err)
	}
	if report.Purged != int64(3*len(all)-1) || !report.OldestOverdue.Equal(now.AddDate(0, 0, -39)) {
		t.Fatalf("report %+v", report)
	}
}

// A failure keeps the receipts, which are what the next run starts from.
func TestForgetErasedIdentitiesKeepsTheReceiptsOnFailure(t *testing.T) {
	broken := errors.New("history unavailable")
	_, err := ForgetErasedIdentities(context.Background(), ErasedIdentityPorts{
		List: func(context.Context, time.Time, time.Time, string, int) ([]ErasedIdentity, error) {
			return []ErasedIdentity{{ContributorID: "identity"}}, nil
		},
		Forget: func(context.Context, []string, time.Time) ([]string, int64, error) { return nil, 1, broken },
		Unlink: func(context.Context, []string, time.Time) (int64, error) {
			t.Error("unlinked after a failure")
			return 0, nil
		},
	}, time.Now())
	if !errors.Is(err, broken) {
		t.Fatal(err)
	}
}
