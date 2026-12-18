//go:build integration

package adapters

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5/pgxpool"
)

type noticeEnv struct {
	admin *pgxpool.Pool
	store WeekNoticeStore
	runs  int
}

func newNoticeEnv(t *testing.T) *noticeEnv {
	t.Helper()
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	return &noticeEnv{admin: f.Admin, store: WeekNoticeStore{Pool: f.ScriptRuntimePool(t, role, secret, 8)}}
}

// publish makes a published revision current for the window, as the
// importer does.
func (e *noticeEnv) publish(t *testing.T, start, end string) {
	t.Helper()
	e.runs++
	run := fmt.Sprintf("00000000-0000-4000-8000-%012d", e.runs)
	rev := fmt.Sprintf("00000000-0000-4000-9000-%012d", e.runs)
	ctx := context.Background()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version,status) VALUES($1,$2,$3,'anp-v2','completed')", []any{run, "https://example.invalid/anp-" + end, fmt.Sprint(e.runs)}},
		{"INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,published_at,status) VALUES($1,$2,$3,$4,now(),'published')", []any{rev, run, start, end}},
		{"INSERT INTO official_current_revisions(survey_start,survey_end,revision_id) VALUES($1,$2,$3) ON CONFLICT (survey_start,survey_end) DO UPDATE SET revision_id=EXCLUDED.revision_id", []any{start, end, rev}},
	} {
		if _, err := e.admin.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *noticeEnv) state(t *testing.T, end string) string {
	t.Helper()
	var state string
	if err := e.admin.QueryRow(context.Background(), "SELECT state FROM anp_week_notices WHERE survey_end=$1", end).Scan(&state); err != nil {
		return "absent"
	}
	return state
}

func (e *noticeEnv) claim(t *testing.T, now time.Time) (domain.Week, domain.NoticeAction) {
	t.Helper()
	week, action, err := e.store.Claim(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	return week, action
}

var noticeNow = time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)

func TestWeekNoticeBaselineThenOneSendPerNewWeek(t *testing.T) {
	e := newNoticeEnv(t)
	ctx := context.Background()
	if _, action := e.claim(t, noticeNow); action != domain.NoticeNone {
		t.Fatalf("no published week: %v", action)
	}
	e.publish(t, "2026-11-30", "2026-12-06")
	if _, action := e.claim(t, noticeNow); action != domain.NoticeBaseline || e.state(t, "2026-12-06") != "baseline" {
		t.Fatalf("first check: %v %s", action, e.state(t, "2026-12-06"))
	}
	if _, action := e.claim(t, noticeNow); action != domain.NoticeNone {
		t.Fatalf("same week again: %v", action)
	}
	e.publish(t, "2026-12-07", "2026-12-13")
	week, action := e.claim(t, noticeNow)
	if action != domain.NoticeSend || week.End.Format("2006-01-02") != "2026-12-13" || week.Start.Format("2006-01-02") != "2026-12-07" {
		t.Fatalf("new week: %v %v", action, week)
	}
	if _, again := e.claim(t, noticeNow.Add(time.Minute)); again != domain.NoticeNone {
		t.Fatalf("a fresh claim must block a second sender: %v", again)
	}
	if err := e.store.MarkSent(ctx, week, noticeNow); err != nil || e.state(t, "2026-12-13") != "sent" {
		t.Fatalf("mark sent: %v %s", err, e.state(t, "2026-12-13"))
	}
	// A corrected revision of the same week sends nothing.
	e.publish(t, "2026-12-07", "2026-12-13")
	if _, action := e.claim(t, noticeNow.Add(time.Hour)); action != domain.NoticeNone {
		t.Fatalf("republished week: %v", action)
	}
}

func TestWeekNoticeRetriesAfterAFailedOrAbandonedSend(t *testing.T) {
	e := newNoticeEnv(t)
	ctx := context.Background()
	e.publish(t, "2026-11-30", "2026-12-06")
	e.claim(t, noticeNow)
	e.publish(t, "2026-12-07", "2026-12-13")
	week, _ := e.claim(t, noticeNow)
	if err := e.store.Release(ctx, week, noticeNow); err != nil || e.state(t, "2026-12-13") != "pending" {
		t.Fatalf("release: %v %s", err, e.state(t, "2026-12-13"))
	}
	if _, action := e.claim(t, noticeNow.Add(15*time.Minute)); action != domain.NoticeSend {
		t.Fatalf("pending week is not retried: %v", action)
	}
	// The worker dies mid-send: the claim is taken over once it is stale.
	if _, action := e.claim(t, noticeNow.Add(20*time.Minute)); action != domain.NoticeNone {
		t.Fatalf("fresh claim taken over: %v", action)
	}
	if _, action := e.claim(t, noticeNow.Add(15*time.Minute+WeekNoticeClaimTTL+time.Second)); action != domain.NoticeSend {
		t.Fatalf("stale claim not taken over: %v", action)
	}
}

func TestWeekNoticeSkipsAWeekThatEndedLongAgo(t *testing.T) {
	e := newNoticeEnv(t)
	e.publish(t, "2026-11-09", "2026-11-15")
	e.claim(t, noticeNow)
	e.publish(t, "2026-11-23", "2026-11-29")
	if _, action := e.claim(t, noticeNow); action != domain.NoticeSkip || e.state(t, "2026-11-29") != "skipped" {
		t.Fatalf("old week: %v %s", action, e.state(t, "2026-11-29"))
	}
}

func TestConcurrentChecksSendANewWeekOnce(t *testing.T) {
	e := newNoticeEnv(t)
	e.publish(t, "2026-11-30", "2026-12-06")
	e.claim(t, noticeNow)
	e.publish(t, "2026-12-07", "2026-12-13")
	var wg sync.WaitGroup
	var mu sync.Mutex
	sends := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, action, err := e.store.Claim(context.Background(), noticeNow)
			if err != nil {
				t.Error(err)
				return
			}
			if action == domain.NoticeSend {
				mu.Lock()
				sends++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if sends != 1 {
		t.Fatalf("sends = %d, want 1", sends)
	}
}

func TestWeekNoticeTableRefusesInconsistentRows(t *testing.T) {
	e := newNoticeEnv(t)
	for _, sql := range []string{
		"INSERT INTO anp_week_notices(survey_end,survey_start,state,updated_at) VALUES ('2026-12-13','2026-12-07','queued',now())",
		"INSERT INTO anp_week_notices(survey_end,survey_start,state,updated_at) VALUES ('2026-12-13','2026-12-07','sending',now())",
		"INSERT INTO anp_week_notices(survey_end,survey_start,state,updated_at) VALUES ('2026-12-13','2026-12-07','sent',now())",
		"INSERT INTO anp_week_notices(survey_end,survey_start,state,updated_at) VALUES ('2026-12-01','2026-12-07','baseline',now())",
	} {
		if _, err := e.admin.Exec(context.Background(), sql); err == nil {
			t.Errorf("accepted: %s", sql)
		}
	}
}
