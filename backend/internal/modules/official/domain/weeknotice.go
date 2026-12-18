package domain

import "time"

// New ANP week notice (B-BR-NOTIF-07): one push per newly published survey
// week, telling devices to run their own weekly import.
const (
	// WeekNoticeTopic is the FCM topic the Play app joins.
	WeekNoticeTopic = "anp_week"
	// WeekNoticeTTL bounds how long Google keeps an undelivered notice.
	WeekNoticeTTL = 72 * time.Hour
	// WeekNoticeMaxAgeDays skips weeks that ended more calendar days ago in
	// Brasília, such as a backfill after an outage.
	WeekNoticeMaxAgeDays = 14
	// WeekNoticeInterval is how often the worker checks.
	WeekNoticeInterval = 15 * time.Minute
)

// Week is one ANP survey window, as calendar dates.
type Week struct {
	Start, End time.Time
}

// NoticeAction is what one check does with the latest published week.
type NoticeAction int

const (
	NoticeNone NoticeAction = iota
	// NoticeBaseline records the week without sending (first check).
	NoticeBaseline
	// NoticeSkip records a week too old to announce.
	NoticeSkip
	// NoticeSend records and announces the week.
	NoticeSend
)

func (a NoticeAction) String() string {
	names := [...]string{"none", "baseline", "skip", "send"}
	if a < 0 || int(a) >= len(names) {
		return "unknown"
	}
	return names[a]
}

// DecideWeekNotice compares the latest current published week with the
// newest recorded one. recorded is nil before the first check.
func DecideWeekNotice(latest Week, recorded *Week, now time.Time) NoticeAction {
	switch {
	case recorded == nil:
		return NoticeBaseline
	case !latest.End.After(recorded.End):
		return NoticeNone
	case ageDays(latest.End, now) > WeekNoticeMaxAgeDays:
		return NoticeSkip
	default:
		return NoticeSend
	}
}

var brasilia = time.FixedZone("BRT", -3*60*60)

// ageDays counts calendar days from the survey end date to today in Brasília.
func ageDays(end, now time.Time) int {
	y, m, d := now.In(brasilia).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	ey, em, ed := end.Date()
	return int(today.Sub(time.Date(ey, em, ed, 0, 0, 0, 0, time.UTC)).Hours() / 24)
}

// WeekNoticeData is the whole message payload: no person, device or place.
func WeekNoticeData(w Week) map[string]string {
	return map[string]string{
		"kind":         WeekNoticeTopic,
		"v":            "1",
		"survey_start": w.Start.Format("2006-01-02"),
		"survey_end":   w.End.Format("2006-01-02"),
	}
}
