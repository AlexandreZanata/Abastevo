package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/fcm"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type fakeNoticeStore struct {
	releaseCtxErr  error
	action         odomain.NoticeAction
	claimErr       error
	sent, released []odomain.Week
	week           odomain.Week
}

func (f *fakeNoticeStore) Claim(context.Context, time.Time) (odomain.Week, odomain.NoticeAction, error) {
	return f.week, f.action, f.claimErr
}
func (f *fakeNoticeStore) MarkSent(_ context.Context, w odomain.Week, _ time.Time) error {
	f.sent = append(f.sent, w)
	return nil
}
func (f *fakeNoticeStore) Release(ctx context.Context, w odomain.Week, _ time.Time) error {
	f.releaseCtxErr = ctx.Err()
	f.released = append(f.released, w)
	return nil
}

type fakeSender struct {
	err  error
	sent []fcm.TopicMessage
}

func (f *fakeSender) SendToTopic(_ context.Context, m fcm.TopicMessage) error {
	f.sent = append(f.sent, m)
	return f.err
}

var noticeWeek = odomain.Week{Start: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)}

func runNotice(store *fakeNoticeStore, sender *fakeSender) error {
	return WeekNotice{Store: store, Sender: sender, Now: func() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) }}.Handle(context.Background(), jobs.Job{})
}

func TestWeekNoticeSendsAClaimedWeekOnceAndSettlesIt(t *testing.T) {
	store, sender := &fakeNoticeStore{action: odomain.NoticeSend, week: noticeWeek}, &fakeSender{}
	if err := runNotice(store, sender); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || len(store.sent) != 1 || len(store.released) != 0 {
		t.Fatalf("sent %d, marked %d, released %d", len(sender.sent), len(store.sent), len(store.released))
	}
	m := sender.sent[0]
	if m.Topic != "anp_week" || !m.HighPriority || m.CollapseKey != "anp_week" || m.TTL != 72*time.Hour || m.Data["survey_end"] != "2026-12-13" {
		t.Errorf("message = %+v", m)
	}
}

func TestWeekNoticeSendsNothingUnlessClaimed(t *testing.T) {
	for _, action := range []odomain.NoticeAction{odomain.NoticeNone, odomain.NoticeBaseline, odomain.NoticeSkip} {
		store, sender := &fakeNoticeStore{action: action, week: noticeWeek}, &fakeSender{}
		if err := runNotice(store, sender); err != nil || len(sender.sent) != 0 || len(store.sent) != 0 {
			t.Errorf("%v: err %v, sent %d", action, err, len(sender.sent))
		}
	}
	store, sender := &fakeNoticeStore{claimErr: errors.New("db down")}, &fakeSender{}
	if err := runNotice(store, sender); err == nil || len(sender.sent) != 0 {
		t.Errorf("claim failure: err %v, sent %d", err, len(sender.sent))
	}
}

func TestWeekNoticeReleasesTheWeekWhenTheSendFails(t *testing.T) {
	for _, failure := range []error{fcm.ErrUnavailable, fcm.ErrRejected} {
		store, sender := &fakeNoticeStore{action: odomain.NoticeSend, week: noticeWeek}, &fakeSender{err: failure}
		if err := runNotice(store, sender); !errors.Is(err, failure) {
			t.Errorf("err = %v, want %v", err, failure)
		}
		if len(store.released) != 1 || len(store.sent) != 0 {
			t.Errorf("%v: released %d, marked %d", failure, len(store.released), len(store.sent))
		}
	}
}

func TestWeekNoticeIdentity(t *testing.T) {
	if (WeekNotice{}).Kind() != "anp-week-notice" || (WeekNotice{}).Version() != 1 {
		t.Fatalf("kind/version = %s/%d", WeekNotice{}.Kind(), WeekNotice{}.Version())
	}
}

// cancellingSender fails after the job's context is cancelled, as a worker
// shutdown would.
type cancellingSender struct{ cancel context.CancelFunc }

func (c cancellingSender) SendToTopic(context.Context, fcm.TopicMessage) error {
	c.cancel()
	return context.Canceled
}

func TestWeekNoticeReleasesEvenWhenTheJobIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &fakeNoticeStore{action: odomain.NoticeSend, week: noticeWeek}
	job := WeekNotice{Store: store, Sender: cancellingSender{cancel}, Now: time.Now}
	if err := job.Handle(ctx, jobs.Job{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(store.released) != 1 || store.releaseCtxErr != nil {
		t.Fatalf("released %d with ctx err %v: the week would stay claimed", len(store.released), store.releaseCtxErr)
	}
}
