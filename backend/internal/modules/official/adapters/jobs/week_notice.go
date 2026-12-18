package jobs

import (
	"context"
	"time"

	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/fcm"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// WeekNoticeStore records which survey weeks were announced.
type WeekNoticeStore interface {
	Claim(ctx context.Context, now time.Time) (odomain.Week, odomain.NoticeAction, error)
	MarkSent(ctx context.Context, week odomain.Week, now time.Time) error
	Release(ctx context.Context, week odomain.Week, now time.Time) error
}

// TopicSender delivers one data message to every device on a topic.
type TopicSender interface {
	SendToTopic(ctx context.Context, m fcm.TopicMessage) error
}

// WeekNotice announces a newly published ANP survey week (B-BR-NOTIF-07).
// The scheduler runs it every WeekNoticeInterval; a failed send returns the
// week to pending, so the next check retries it.
type WeekNotice struct {
	Store  WeekNoticeStore
	Sender TopicSender
	Now    func() time.Time
}

// Kind implements jobs.Handler.
func (WeekNotice) Kind() string { return "anp-week-notice" }

// Version implements jobs.Handler.
func (WeekNotice) Version() int { return 1 }

func (w WeekNotice) Handle(ctx context.Context, _ jobs.Job) error {
	week, action, err := w.Store.Claim(ctx, w.Now())
	if err != nil || action != odomain.NoticeSend {
		return err
	}
	err = w.Sender.SendToTopic(ctx, fcm.TopicMessage{
		Topic: odomain.WeekNoticeTopic, Data: odomain.WeekNoticeData(week),
		TTL: odomain.WeekNoticeTTL, CollapseKey: odomain.WeekNoticeTopic, HighPriority: true,
	})
	if err != nil {
		// Detached so a cancelled job still frees the week for the next check.
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = w.Store.Release(release, week, w.Now())
		return err
	}
	return w.Store.MarkSent(ctx, week, w.Now())
}
