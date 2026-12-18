package domain

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func week(start, end string) Week { return Week{Start: day(start), End: day(end)} }

func TestDecideWeekNotice(t *testing.T) {
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	latest := week("2026-12-07", "2026-12-13")
	recorded := week("2026-11-30", "2026-12-06")
	cases := []struct {
		name     string
		latest   Week
		recorded *Week
		want     NoticeAction
	}{
		{"first check records a baseline", latest, nil, NoticeBaseline},
		{"newer week is sent", latest, &recorded, NoticeSend},
		{"same week sends nothing", latest, &latest, NoticeNone},
		{"older week sends nothing", recorded, &latest, NoticeNone},
		{"week ended over 14 days ago is skipped", week("2026-11-23", "2026-11-29"), &Week{Start: day("2026-11-16"), End: day("2026-11-22")}, NoticeSkip},
		{"week ended exactly 14 days ago is sent", week("2026-11-28", "2026-12-04"), &recorded2, NoticeSend},
	}
	for _, c := range cases {
		if got := DecideWeekNotice(c.latest, c.recorded, now); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

var recorded2 = Week{Start: day("2026-11-21"), End: day("2026-11-27")}

func TestWeekNoticeData(t *testing.T) {
	got := WeekNoticeData(week("2026-12-07", "2026-12-13"))
	want := map[string]string{"kind": "anp_week", "v": "1", "survey_start": "2026-12-07", "survey_end": "2026-12-13"}
	if len(got) != len(want) {
		t.Fatalf("data = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if WeekNoticeTopic != "anp_week" || WeekNoticeTTL != 72*time.Hour {
		t.Errorf("topic %q ttl %v", WeekNoticeTopic, WeekNoticeTTL)
	}
}

func TestWeekNoticeAgeUsesTheBrasiliaDate(t *testing.T) {
	recorded := week("2026-11-14", "2026-11-20")
	latest := week("2026-11-28", "2026-12-04")
	// 02:30 UTC on the 19th is still the 18th in Brasília: 14 days.
	if got := DecideWeekNotice(latest, &recorded, time.Date(2026, 12, 19, 2, 30, 0, 0, time.UTC)); got != NoticeSend {
		t.Errorf("late evening in Brasília: %v", got)
	}
	if got := DecideWeekNotice(latest, &recorded, time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC)); got != NoticeSkip {
		t.Errorf("after midnight in Brasília: %v", got)
	}
}
