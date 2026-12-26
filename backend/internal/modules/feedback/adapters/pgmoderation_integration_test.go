//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/domain"
	moderationadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/adapters"
	moderationapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/application"
	moderationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/moderation/domain"
)

var modIDMu sync.Mutex
var modIDSeq int

func modUUID() string {
	modIDMu.Lock()
	defer modIDMu.Unlock()
	modIDSeq++
	return fmt.Sprintf("bbbbbbbb-2222-4222-8222-%012d", modIDSeq)
}

func moderationSetup(t *testing.T) (*application.Service, *pgxpool.Pool, string, string, string) {
	t.Helper()
	svc, pool := freshService(t)
	svc.Comments = svc.Store.(application.CommentStore)
	svc.Votes = svc.Store.(application.VoteStore)
	modStore := moderationadapters.NewStore(pool)
	svc.ReportQuota = func(context.Context, string, string) (time.Duration, error) {
		return 0, nil
	}
	svc.OpenCase = func(ctx context.Context, _, commentID, reason string) (string, error) {
		res, err := moderationapp.Open(ctx, moderationapp.Ports{
			Clock: time.Now,
			NewID: func() (string, error) { return modUUID(), nil },
			Store: modStore,
		}, moderationapp.OpenDTO{
			TargetType: moderationdomain.TargetComment,
			TargetID:   commentID,
			Reason:     reason,
		})
		if err != nil {
			return "", err
		}
		return res.CaseID, nil
	}
	station := testUUID(9001)
	author := seedAccount(t, pool, 1, "active")
	reporter := seedAccount(t, pool, 2, "active")
	return svc, pool, station, author, reporter
}

func TestPGReportFlagsAndHides(t *testing.T) {
	svc, _, station, author, reporter := moderationSetup(t)
	ctx := context.Background()

	top, err := svc.SubmitComment(ctx, author, station, "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ReportComment(ctx, reporter, top.ID, "spam"); err != nil {
		t.Fatalf("ReportComment: %v", err)
	}
	raw, found, err := svc.Comments.GetComment(ctx, top.ID)
	if err != nil || !found {
		t.Fatalf("raw read: %+v %v %v", raw, found, err)
	}
	if raw.Visibility != domain.VisibilityFlagged {
		t.Errorf("report must flag, got %q", raw.Visibility)
	}
	// Flagged rows still read publicly.
	if _, err := svc.ViewComment(ctx, top.ID); err != nil {
		t.Errorf("flagged view must read, got %v", err)
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityHidden); err != nil {
		t.Fatalf("SetVisibility: %v", err)
	}
	// Hidden text leaks nowhere through reads…
	if _, err := svc.ViewComment(ctx, top.ID); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("hidden view must be not-found, got %v", err)
	}
	page, err := svc.ListComments(ctx, station, "GASOLINE_REGULAR", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.ID == top.ID {
			t.Errorf("hidden row leaked into list: %+v", item)
		}
	}
	// …but stays for audit through the raw store.
	raw, found, err = svc.Comments.GetComment(ctx, top.ID)
	if err != nil || !found || raw.Visibility != domain.VisibilityHidden {
		t.Errorf("audit read must keep hidden rows: %+v %v %v", raw, found, err)
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityVisible); err != nil {
		t.Fatalf("unhide: %v", err)
	}
	if _, err := svc.ViewComment(ctx, top.ID); err != nil {
		t.Errorf("unhidden view must read, got %v", err)
	}
}

// A hidden comment keeps the text that was moderated and hides its replies; its
// author may still delete it.
func TestPGHiddenCommentKeepsItsText(t *testing.T) {
	svc, _, station, author, other := moderationSetup(t)
	ctx := context.Background()
	top, err := svc.SubmitComment(ctx, author, station, "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reply(ctx, other, station, "GASOLINE_REGULAR", top.ID, "Reply"); err != nil {
		t.Fatal(err)
	}
	replies := func(want int) {
		t.Helper()
		page, err := svc.ListReplies(ctx, top.ID, "", 20)
		if err != nil || len(page.Items) != want {
			t.Errorf("replies: got %+v (%v), want %d", page.Items, err, want)
		}
	}
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityHidden); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EditComment(ctx, author, top.ID, "Rewritten", 1); !errors.Is(err, domain.ErrCommentNotFound) {
		t.Errorf("edit of a hidden comment: want not-found, got %v", err)
	}
	if raw, _, err := svc.Comments.GetComment(ctx, top.ID); err != nil || raw.Text != "Thread" || raw.Revision != 1 {
		t.Errorf("the hidden text changed: %+v (%v)", raw, err)
	}
	replies(0)
	if err := svc.SetVisibility(ctx, top.ID, domain.VisibilityVisible); err != nil {
		t.Fatal(err)
	}
	replies(1)
	if err := svc.DeleteComment(ctx, author, top.ID); err != nil {
		t.Fatal(err)
	}
	replies(1)

	// The operator command uses the store: the author's deletion is final.
	for _, id := range []string{top.ID, testUUID(4040)} {
		if err := svc.Comments.SetVisibility(ctx, id, domain.VisibilityHidden); !errors.Is(err, domain.ErrCommentNotFound) {
			t.Errorf("visibility of %s: want not-found, got %v", id, err)
		}
	}
	if raw, _, err := svc.Comments.GetComment(ctx, top.ID); err != nil || raw.Visibility != domain.VisibilityVisible {
		t.Errorf("a deleted comment moved: %+v (%v)", raw, err)
	}
	second, err := svc.SubmitComment(ctx, author, station, "GASOLINE_REGULAR", "Second")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetVisibility(ctx, second.ID, domain.VisibilityHidden); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteComment(ctx, author, second.ID); err != nil {
		t.Errorf("the author deletes a hidden comment: %v", err)
	}
}

// A decision closes its case for good, so the restoration of a comment hidden
// by one starts from the new report of its author.
func TestPGHiddenCommentIsRestoredThroughANewCase(t *testing.T) {
	svc, pool, station, author, reporter := moderationSetup(t)
	ctx := context.Background()
	store := moderationadapters.NewStore(pool)
	top, err := svc.SubmitComment(ctx, author, station, "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	openCase := func() (id string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT COALESCE((SELECT id::text FROM moderation_cases
			WHERE target_type = 'COMMENT' AND target_id = $1 AND status IN ('OPEN', 'IN_REVIEW')), '')`, top.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if err := svc.ReportComment(ctx, reporter, top.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	first := openCase()
	if _, err := moderationapp.Act(ctx, moderationapp.ActPorts{
		Clock: time.Now, NewID: func() (string, error) { return modUUID(), nil }, Store: store,
		SettleComment: svc.Store.(*PGStore).SettleReportedTx,
	}, moderationapp.Caller{OperatorID: "op-1"}, moderationapp.ActDTO{
		CaseID: first, Action: moderationdomain.ActionInvalidate, Reason: "spam",
	}); err != nil {
		t.Fatal(err)
	}
	if raw, _, err := svc.Comments.GetComment(ctx, top.ID); err != nil || raw.Visibility != domain.VisibilityHidden || openCase() != "" {
		t.Fatalf("after the decision: %+v (%v), open case %q", raw, err, openCase())
	}
	if err := svc.ReportComment(ctx, author, top.ID, "please review"); err != nil {
		t.Errorf("report by the author of the hidden comment: %v", err)
	}
	if again := openCase(); again == "" || again == first {
		t.Errorf("open case after the report of the author: %q, the closed one was %q", again, first)
	}
	if raw, _, err := svc.Comments.GetComment(ctx, top.ID); err != nil || raw.Visibility != domain.VisibilityHidden {
		t.Errorf("a report moved the visibility: %+v (%v)", raw, err)
	}
}

func TestPGReporterDeletionKeepsCase(t *testing.T) {
	svc, pool, station, author, reporter := moderationSetup(t)
	ctx := context.Background()

	top, err := svc.SubmitComment(ctx, author, station, "GASOLINE_REGULAR", "Thread")
	if err != nil {
		t.Fatal(err)
	}
	caseID, err := svc.OpenCase(ctx, reporter, top.ID, "spam")
	if err != nil {
		t.Fatalf("OpenCase: %v", err)
	}
	// The reporter has no other footprint: deleting the account row
	// succeeds, proving reports pin no account (no FK, no reporter
	// column) and the case survives.
	if _, err := pool.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, reporter); err != nil {
		t.Fatalf("reporter delete must succeed: %v", err)
	}
	var targetType, targetID, status string
	err = pool.QueryRow(ctx,
		`SELECT target_type, target_id, status FROM moderation_cases WHERE id = $1`, caseID).
		Scan(&targetType, &targetID, &status)
	if err != nil {
		t.Fatalf("case must survive reporter deletion: %v", err)
	}
	if targetType != moderationdomain.TargetComment || targetID != top.ID || status != moderationdomain.StatusOpen {
		t.Errorf("case wrong: %v %v %v", targetType, targetID, status)
	}
	// Reporting with a deleted reporter fails closed at the gate.
	if err := svc.ReportComment(ctx, reporter, top.ID, "again"); err == nil {
		t.Error("deleted reporter must refuse")
	}
}
