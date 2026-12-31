package domain_test

import (
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Amend.lean. It adds the text
// of the reason and the days to the cases of AccessAmend.
func TestLeanEmp1Amend(t *testing.T) {
	type in struct {
		Facts   leanFacts
		Request struct {
			Intent                     domain.Intent
			Expected, Revision, Base   int64
			Reason                     string
			MayEdit, MayAmend, MayVoid bool
			Posting                    string
		}
		Text       [][2]any
		PostingDay int
	}
	type out struct {
		Error                     string
		Revision, Base, Effective int64
		Voided                    bool
		Recalculate               string
	}
	marks := map[string]string{"LETTER": "a", "WIDE": "漢", "SPACE": " ", "CONTROL": "\x07", "BROKEN": "\xff"}
	// Day 20 of the model is the reporting day of leanFacts.
	first := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "emp1/amend", func(c in) out {
		var text strings.Builder
		for _, run := range c.Text {
			mark, known := marks[run[0].(string)]
			if !known {
				t.Fatalf("unknown mark %v", run)
			}
			text.WriteString(strings.Repeat(mark, int(run[1].(float64))))
		}
		facts := c.Facts.facts()
		if day := first.AddDate(0, 0, 20).Format(time.DateOnly); day != facts.ReportingDay {
			t.Fatalf("day 20 is %s, the record is of %s", day, facts.ReportingDay)
		}
		r := domain.Request{Intent: c.Request.Intent, Expected: c.Request.Expected, Revision: c.Request.Revision,
			Base: c.Request.Base, ActorID: uuid(2),
			At: time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC), Reason: text.String(),
			Authority: domain.Authority{Edit: c.Request.MayEdit, Amend: c.Request.MayAmend, Void: c.Request.MayVoid}}
		if c.Request.Posting != "" {
			period := leanPeriod(c.Request.Posting)
			r.PostingDay, r.PostingPeriod = first.AddDate(0, 0, c.PostingDay).Format(time.DateOnly), &period
		}
		d, err := domain.Decide(facts, r)
		if err != nil {
			return out{Error: errorCode(err)}
		}
		if d.ActorID != r.ActorID || !d.At.Equal(r.At) || d.Reason != r.Reason || d.PostingDay != r.PostingDay {
			t.Errorf("the decision lost the author, the time, the reason or the day: %+v", d)
		}
		return out{Revision: d.Revision, Base: d.Base, Effective: d.Effective, Voided: d.Voided,
			Recalculate: leanMarker(t, d.Derived)}
	})
}
