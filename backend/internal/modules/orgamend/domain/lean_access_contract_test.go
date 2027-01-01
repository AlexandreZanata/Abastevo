package domain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgamend/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/AccessAmend.lean.

var leanReasons = map[string]string{"GIVEN": "synthetic reason", "ABSENT": "", "BLANK": "  ", "TOO_LONG": strings.Repeat("a", domain.MaxReasonRunes+1)}

type leanFacts struct {
	State             domain.ReviewState
	Effective, Latest int64
	Period            string
}

func leanPeriod(raw string) domain.Period {
	parts := strings.Fields(raw)
	period := domain.Period{State: domain.PeriodState(parts[0])}
	if period.State == domain.PeriodReopened {
		period.Reopening = &domain.Reopening{AuthorityProven: parts[1] == "PROVEN", Reason: leanReasons[parts[2]]}
	}
	return period
}

func (f leanFacts) facts() domain.Facts {
	return domain.Facts{RecordID: uuid(1), State: f.State, Effective: f.Effective, Latest: f.Latest, ReportingDay: "2026-10-20", Period: leanPeriod(f.Period)}
}

func leanMarker(t *testing.T, r *domain.Recalculation) string {
	t.Helper()
	if r == nil {
		return ""
	}
	if r.RecordID != uuid(1) || r.Day == "" || r.At.IsZero() {
		t.Errorf("the recalculation does not say what and when: %+v", r)
	}
	return fmt.Sprintf("%s %d", r.Cause, r.Revision)
}

func TestLeanAccessAmend(t *testing.T) {
	type in struct {
		Facts   leanFacts
		Request struct {
			Intent                     domain.Intent
			Expected, Revision, Base   int64
			Reason                     string
			MayEdit, MayAmend, MayVoid bool
			Posting                    string
		}
	}
	type out struct {
		Error                     string
		Revision, Base, Effective int64
		Voided                    bool
		Recalculate               string
	}
	leancontract.Replay(t, "access/amend", func(c in) out {
		r := domain.Request{Intent: c.Request.Intent, Expected: c.Request.Expected, Revision: c.Request.Revision, Base: c.Request.Base, ActorID: uuid(2),
			At: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC), Reason: leanReasons[c.Request.Reason],
			Authority: domain.Authority{Edit: c.Request.MayEdit, Amend: c.Request.MayAmend, Void: c.Request.MayVoid}}
		if c.Request.Posting != "" {
			period := leanPeriod(c.Request.Posting)
			r.PostingDay, r.PostingPeriod = "2026-11-12", &period
		}
		d, err := domain.Decide(c.Facts.facts(), r)
		if err != nil {
			return out{Error: errorCode(err)}
		}
		if d.ActorID != r.ActorID || !d.At.Equal(r.At) || d.Reason != r.Reason {
			t.Errorf("the decision lost the author, the time or the reason: %+v", d)
		}
		return out{Revision: d.Revision, Base: d.Base, Effective: d.Effective, Voided: d.Voided, Recalculate: leanMarker(t, d.Derived)}
	})
}

func TestLeanAccessAmendReview(t *testing.T) {
	type in struct {
		Facts    leanFacts
		Revision int64
		Result   domain.ReviewState
	}
	type out struct {
		Error                 string
		Effective, Superseded int64
		Pending               bool
		Recalculate           string
	}
	leancontract.Replay(t, "access/amend-review", func(c in) out {
		d, err := domain.Resolve(c.Facts.facts(), domain.Review{Revision: c.Revision, Result: c.Result, At: time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)})
		if err != nil {
			return out{Error: errorCode(err)}
		}
		return out{Effective: d.Effective, Superseded: d.Superseded, Pending: d.Pending, Recalculate: leanMarker(t, d.Derived)}
	})
}
