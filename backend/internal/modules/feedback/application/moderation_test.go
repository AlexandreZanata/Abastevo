package application

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
)

func testModerationService() (*Service, *MemStore, *int, *[]string) {
	store := NewMemStore()
	var quotaCalls int
	var opened []string
	return &Service{
		Clock:         &fakeClock{now: 1_700_000_000},
		Store:         store,
		Comments:      store,
		Votes:         store,
		CheckAccount:  allowAll,
		StationExists: knownStations,
		ReportQuota: func(context.Context, string, string) (time.Duration, error) {
			quotaCalls++
			return 0, nil
		},
		OpenCase: func(_ context.Context, accountID, commentID, reason string) (string, error) {
			opened = append(opened, accountID+"/"+commentID+"/"+reason)
			return "case-1", nil
		},
		IDGen: func() (string, error) {
			return "comment-1", nil
		},
	}, store, &quotaCalls, &opened
}

func TestReportFlagsAndOpensCase(t *testing.T) {
	svc, store, quotaCalls, opened := testModerationService()
	ctx := context.Background()

	top, err := svc.SubmitComment(ctx, "acc-1", "station-1", "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportComment(ctx, "acc-2", top.ID, "spam"); err != nil {
		t.Fatalf("ReportComment: %v", err)
	}
	if *quotaCalls != 1 || len(*opened) != 1 || !strings.Contains((*opened)[0], top.ID+"/spam") {
		t.Errorf("report must quota-check and open exactly one case, got %d %v", *quotaCalls, *opened)
	}
	store.mu.Lock()
	visibility := store.comments[top.ID].Visibility
	store.mu.Unlock()
	if visibility != domain.VisibilityFlagged {
		t.Errorf("first report must flag, got %q", visibility)
	}
	// Second report converges on the flag without error.
	if err := svc.ReportComment(ctx, "acc-2", top.ID, "spam again"); err != nil {
		t.Fatalf("repeat report: %v", err)
	}
	if len(*opened) != 2 {
		t.Errorf("repeat reports open converging cases, got %v", *opened)
	}
}

func TestReportValidation(t *testing.T) {
	svc, _, _, _ := testModerationService()
	ctx := context.Background()
	top, err := svc.SubmitComment(ctx, "acc-1", "station-1", "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"", "   ", strings.Repeat("x", 201), "\x00", "spam\x00", "bad\x00reason"} {
		if err := svc.ReportComment(ctx, "acc-2", top.ID, reason); !errors.Is(err, domain.ErrReportInvalid) {
			t.Errorf("reason %q must refuse, got %v", reason, err)
		}
	}
	if err := svc.ReportComment(ctx, "acc-2", "missing", "spam"); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("missing target must be not-found, got %v", err)
	}
	svc.CheckAccount = func(context.Context, string) error { return domain.ErrAuthorForbidden }
	if err := svc.ReportComment(ctx, "acc-2", top.ID, "spam"); !errors.Is(err, domain.ErrAuthorForbidden) {
		t.Errorf("gate failure must map to author-forbidden, got %v", err)
	}
	bare := &Service{Clock: &fakeClock{now: 1_700_000_000}, Store: NewMemStore(), Comments: NewMemStore(), Votes: NewMemStore()}
	if err := bare.ReportComment(ctx, "acc-2", top.ID, "spam"); !errors.Is(err, domain.ErrGateRequired) {
		t.Errorf("missing ports must fail closed, got %v", err)
	}
}

func TestReportQuotaDenies(t *testing.T) {
	svc, _, _, _ := testModerationService()
	svc.ReportQuota = func(context.Context, string, string) (time.Duration, error) {
		return 30 * time.Second, &domain.QuotaDeniedError{RetryAfterSeconds: 30}
	}
	ctx := context.Background()
	top, err := svc.SubmitComment(ctx, "acc-1", "station-1", "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	err = svc.ReportComment(ctx, "acc-2", top.ID, "spam")
	var denied *domain.QuotaDeniedError
	if !errors.As(err, &denied) || denied.RetryAfterSeconds != 30 {
		t.Errorf("quota denial must propagate with delay, got %v", err)
	}
}

// A hidden comment answers like a deleted one until it is restored.
func TestHiddenCommentRefusesInteractions(t *testing.T) {
	svc, _, _, opened := testModerationService()
	n := 0
	svc.IDGen = func() (string, error) { n++; return "comment-" + strconv.Itoa(n), nil }
	ctx := context.Background()
	const station, product = "station-1", "GASOLINE_REGULAR"
	top, err := svc.SubmitComment(ctx, "acc-1", station, product, "Thread")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reply(ctx, "acc-2", station, product, top.ID, "Reply"); err != nil {
		t.Fatal(err)
	}
	interactions := func() map[string]error {
		_, vote := svc.Vote(ctx, "acc-2", top.ID, domain.VoteValid)
		_, tally := svc.Tally(ctx, top.ID)
		_, edit := svc.EditComment(ctx, "acc-1", top.ID, "Edited", 1)
		return map[string]error{
			"vote": vote, "tally": tally, "edit": edit,
			"unvote": svc.RemoveVote(ctx, "acc-2", top.ID),
			"report": svc.ReportComment(ctx, "acc-2", top.ID, "spam"),
		}
	}
	replies := func() int {
		t.Helper()
		page, err := svc.ListReplies(ctx, top.ID, "", 20)
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Items)
	}

	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityHidden); err != nil {
		t.Fatal(err)
	}
	for name, err := range interactions() {
		if !errors.Is(err, domain.ErrCommentNotFound) {
			t.Errorf("%s of a hidden comment: want not-found, got %v", name, err)
		}
	}
	if _, err := svc.Reply(ctx, "acc-2", station, product, top.ID, "Late"); !errors.Is(err, domain.ErrParentInvalid) {
		t.Errorf("reply to a hidden comment: want parent-invalid, got %v", err)
	}
	if got := replies(); got != 0 {
		t.Errorf("a hidden comment lists %d replies", got)
	}
	if len(*opened) != 0 {
		t.Errorf("a hidden comment opened cases: %v", *opened)
	}

	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityVisible); err != nil {
		t.Fatal(err)
	}
	for name, err := range interactions() {
		if err != nil {
			t.Errorf("%s of a restored comment: %v", name, err)
		}
	}
	if got := replies(); got != 1 {
		t.Errorf("a restored comment lists %d replies, want 1", got)
	}
	if err := svc.DeleteComment(ctx, "acc-1", top.ID); err != nil {
		t.Fatal(err)
	}
	if got := replies(); got != 1 {
		t.Errorf("a deleted comment lists %d replies, want the reply of the other person", got)
	}
}

// The author of a hidden comment contests the decision with a new report. It
// opens the new case that a restoration needs; other people still find nothing.
func TestAuthorContestsAHiddenComment(t *testing.T) {
	svc, _, _, opened := testModerationService()
	ctx := context.Background()
	top, err := svc.SubmitComment(ctx, "acc-1", "station-1", "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityHidden); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportComment(ctx, "acc-2", top.ID, "please review"); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("report by another account: want not-found, got %v", err)
	}
	if err := svc.ReportComment(ctx, "acc-1", top.ID, "please review"); err != nil {
		t.Errorf("report by the author: %v", err)
	}
	if len(*opened) != 1 || (*opened)[0] != "acc-1/"+top.ID+"/please review" {
		t.Errorf("cases opened: %v, want the one of the author", *opened)
	}
	if _, err := svc.ViewComment(ctx, top.ID); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("a report must not publish the comment, got %v", err)
	}
	if err := svc.DeleteComment(ctx, "acc-1", top.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportComment(ctx, "acc-1", top.ID, "please review"); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("report of a deleted comment: want not-found, got %v", err)
	}
}

func TestSetVisibilityLane(t *testing.T) {
	svc, _, _, _ := testModerationService()
	ctx := context.Background()
	top, err := svc.SubmitComment(ctx, "acc-1", "station-1", "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityHidden); err != nil {
		t.Fatalf("SetVisibility: %v", err)
	}
	if _, err := svc.ViewComment(ctx, top.ID); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("hidden view must be not-found, got %v", err)
	}
	page, err := svc.ListComments(ctx, "station-1", "GASOLINE_REGULAR", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 {
		t.Errorf("hidden rows must leave reads, got %+v", page)
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityVisible); err != nil {
		t.Fatalf("unhide: %v", err)
	}
	if _, err := svc.ViewComment(ctx, top.ID); err != nil {
		t.Errorf("unhidden view must read, got %v", err)
	}
	if err := svc.SetVisibility(ctx, top.ID, "removed"); !errors.Is(err, domain.ErrVisibilityInvalid) {
		t.Errorf("unknown visibility must refuse, got %v", err)
	}
	if err := svc.DeleteComment(ctx, "acc-1", top.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityVisible); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("tombstoned visibility must refuse, got %v", err)
	}
	if err := svc.SetVisibility(ctx, "missing", domain.VisibilityHidden); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("missing visibility must be not-found, got %v", err)
	}
}
