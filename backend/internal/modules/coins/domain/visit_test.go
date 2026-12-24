package domain

import (
	"slices"
	"testing"
	"time"
)

var (
	visitAt  = utc("2026-12-22T12:00:00Z")
	gasoline = PriceKey{"GASOLINE_REGULAR", "LITRE", "STANDARD", ""}
	ethanol  = PriceKey{"ETHANOL", "LITRE", "STANDARD", ""}
	cash     = PriceKey{"GASOLINE_REGULAR", "LITRE", "CASH", ""}
)

func price(key PriceKey, milli int64) Price { return Price{Key: key, AmountMilli: milli} }

func report(reporter string, p Price, age time.Duration) Report {
	return Report{Price: p, At: visitAt.Add(-age), Reporter: reporter, Account: reporter[0] != '~', Photo: true}
}

// typed is a report without a photo.
func typed(reporter string, p Price, age time.Duration) Report {
	r := report(reporter, p, age)
	r.Photo = false
	return r
}

// B-BR-COIN-08: every line of the table and each of its edges.
func TestAmountTakesTheHighestLine(t *testing.T) {
	const day, week = 24 * time.Hour, 7 * 24 * time.Hour
	p := price(gasoline, 5990)
	for _, tc := range []struct {
		name    string
		prices  []Price
		reports []Report
		want    int
	}{
		{"station never had a price", []Price{p}, nil, 20},
		{"exactly 7 days", []Price{p}, []Report{report("bob", p, week)}, 20},
		{"6 d 23 h 59 min", []Price{p}, []Report{report("bob", p, week-time.Minute)}, 10},
		{"another fuel within 7 days", []Price{p}, []Report{report("bob", price(ethanol, 3990), 6*day)}, 10},
		{"older than 24 hours", []Price{p}, []Report{report("bob", p, day+time.Second)}, 10},
		{"exactly 24 hours, same price", []Price{p}, []Report{report("bob", p, day)}, 5},
		{"changed one minute ago", []Price{p}, []Report{report("bob", price(gasoline, 5980), time.Minute)}, 10},
		{"changed, own earlier price", []Price{p}, []Report{report("me", price(gasoline, 5980), time.Hour)}, 10},
		{"changed, typed price of another person", []Price{p}, []Report{typed("bob", price(gasoline, 5980), time.Hour)}, 10},
		{"changed, own typed price only", []Price{p}, []Report{typed("me", price(gasoline, 5980), time.Hour)}, 0},
		{"own typed price before a price from last week", []Price{price(cash, 5890)}, []Report{report("bob", price(cash, 5890), 30*time.Hour), report("bob", p, time.Hour), typed("me", price(cash, 5790), time.Minute)}, 0},
		{"own typed price does not hide a change", []Price{p}, []Report{report("bob", price(gasoline, 5980), 2*time.Hour), typed("me", p, 25*time.Hour)}, 10},
		{"a typed price is a recent price of the station", []Price{price(ethanol, 3990)}, []Report{typed("me", p, time.Hour)}, 10},
		{"back to a price of the same day, one person", []Price{p}, []Report{report("bob", p, 3*time.Hour), report("eve", price(gasoline, 5980), time.Hour)}, 5},
		{"back to a price of the same day, two people", []Price{p}, []Report{report("bob", p, 3*time.Hour), report("ann", p, 2*time.Hour), typed("eve", price(gasoline, 5980), time.Hour)}, 0},
		{"back to a price of the day before", []Price{p}, []Report{report("bob", p, day+time.Second), report("eve", price(gasoline, 5980), time.Hour)}, 10},
		{"fuel without a recent price", []Price{price(ethanol, 3990)}, []Report{report("bob", p, time.Hour)}, 10},
		{"first confirmation", []Price{p}, []Report{report("bob", p, time.Hour)}, 5},
		{"one person twice is one person", []Price{p}, []Report{report("bob", p, time.Hour), report("bob", p, 2*time.Hour)}, 5},
		{"second confirmation", []Price{p}, []Report{report("bob", p, 2*time.Hour), report("eve", p, time.Hour)}, 0},
		{"own price again", []Price{p}, []Report{report("me", p, time.Hour)}, 0},
		{"own price that another confirmed", []Price{p}, []Report{report("me", p, 2*time.Hour), report("bob", p, time.Hour)}, 0},
		{"reporter without an account", []Price{p}, []Report{report("~anonymous", p, time.Hour)}, 0},
		{"confirmed without an account before", []Price{p}, []Report{report("bob", p, 2*time.Hour), report("~anonymous", p, time.Hour)}, 0},
		{"highest line of two fuels", []Price{p, price(ethanol, 3990)}, []Report{report("bob", p, time.Hour), report("bob", price(ethanol, 3980), time.Hour)}, 10},
		{"another condition of a recent fuel is not new", []Price{price(cash, 5890)}, []Report{report("bob", p, time.Hour)}, 0},
		{"change of the same condition", []Price{price(cash, 5890)}, []Report{report("bob", p, time.Hour), report("bob", price(cash, 5790), 30*time.Hour)}, 10},
		{"reports sent later do not count", []Price{p}, []Report{report("bob", p, -time.Second), report("eve", p, 0)}, 20},
		{"no price left", nil, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Amount("me", tc.prices, tc.reports, visitAt); got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
			slices.Reverse(tc.reports)
			if got := Amount("me", tc.prices, tc.reports, visitAt); got != tc.want {
				t.Fatalf("order changed the amount: %d", got)
			}
		})
	}
}

func facts(change func(*VisitFacts)) VisitFacts {
	f := VisitFacts{Owner: "me", ReceivedAt: visitAt, Presence: Near, Prices: []Price{price(gasoline, 5990)}, ApprovedVisits: ReviewedVisits}
	if change != nil {
		change(&f)
	}
	return f
}

func TestSettleDecidesOnce(t *testing.T) {
	changed := []Report{report("bob", price(gasoline, 5980), time.Hour)}
	for _, tc := range []struct {
		name   string
		change func(*VisitFacts)
		coins  int
		reason Reason
		review bool
		flags  []Flag
	}{
		{"known member", nil, 20, "", false, nil},
		// B-BR-COIN-04.
		{"too far", func(f *VisitFacts) { f.Presence = Far }, 0, ReasonTooFar, false, nil},
		{"unknown band", func(f *VisitFacts) { f.Presence = Unknown }, 0, ReasonNoLocation, false, nil},
		{"missing band", func(f *VisitFacts) { f.Presence = "" }, 0, ReasonNoLocation, false, nil},
		{"no pin", func(f *VisitFacts) { f.Presence = NoPin }, 20, "", true, []Flag{FlagNoStationPin}},
		{"external camera", func(f *VisitFacts) { f.ExternalCamera = true }, 20, "", true, []Flag{FlagExternalCamera}},
		{"every price removed", func(f *VisitFacts) { f.Prices = nil }, 0, ReasonPriceRemoved, false, nil},
		// B-BR-COIN-05, -06.
		{"similar photo", func(f *VisitFacts) { f.SimilarPhoto = true }, 20, "", true, []Flag{FlagSimilarPhoto}},
		{"unusual price is never refused", func(f *VisitFacts) { f.UnusualPrice = true }, 20, "", true, []Flag{FlagUnusualPrice}},
		// B-BR-COIN-07, -13.
		{"own station", func(f *VisitFacts) { f.OwnStation = true }, 0, ReasonOwnStation, false, nil},
		{"suspended", func(f *VisitFacts) { f.Suspended = true }, 0, ReasonSuspended, false, nil},
		{"blocked contributor", func(f *VisitFacts) { f.Blocked = true }, 0, ReasonBlocked, false, nil},
		{"zero coins still keep the photo flag", func(f *VisitFacts) { f.Presence, f.SimilarPhoto = Far, true }, 0, ReasonTooFar, false, []Flag{FlagSimilarPhoto}},
		{"recent price", func(f *VisitFacts) { f.Reports = []Report{report("me", price(gasoline, 5990), time.Hour)} }, 0, ReasonRecentPrice, false, nil},
		// B-BR-COIN-09.
		{"third visit of the day", func(f *VisitFacts) { f.Usage.Day = 2 }, 20, "", false, nil},
		{"fourth visit of the day", func(f *VisitFacts) { f.Usage.Day = 3 }, 0, ReasonDailyLimit, false, nil},
		{"same station, same day", func(f *VisitFacts) { f.Usage = Usage{Day: 1, StationDay: 1, StationWeek: 1} }, 0, ReasonStationLimit, false, nil},
		{"second visit of the week", func(f *VisitFacts) { f.Usage.StationWeek = 1 }, 20, "", false, nil},
		{"third visit of the week", func(f *VisitFacts) { f.Usage.StationWeek = 2 }, 0, ReasonStationLimit, false, nil},
		{"80 of 100", func(f *VisitFacts) { f.Usage.WeekCoins = 80 }, 20, "", false, nil},
		{"95 of 100 is cut", func(f *VisitFacts) { f.Usage.WeekCoins = 95; f.Reports = changed }, 5, "", false, nil},
		{"99 of 100 is cut", func(f *VisitFacts) { f.Usage.WeekCoins = 99 }, 1, "", false, nil},
		{"100 of 100", func(f *VisitFacts) { f.Usage.WeekCoins = 100 }, 0, ReasonWeeklyLimit, false, nil},
		// B-BR-COIN-10.
		{"fifth visit of a new member", func(f *VisitFacts) { f.ApprovedVisits = 4 }, 20, "", true, []Flag{FlagNewMember}},
		{"sample", func(f *VisitFacts) { f.Sampled = true }, 20, "", true, []Flag{FlagSample}},
		{"a flagged visit needs no sample", func(f *VisitFacts) { f.Sampled, f.ExternalCamera = true, true }, 20, "", true, []Flag{FlagExternalCamera}},
		{"flags add up", func(f *VisitFacts) { f.ApprovedVisits, f.UnusualPrice = 0, true }, 20, "", true, []Flag{FlagUnusualPrice, FlagNewMember}},
		{"zero coins need no review", func(f *VisitFacts) { f.ApprovedVisits, f.Sampled, f.Presence = 0, true, Far }, 0, ReasonTooFar, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Settle(facts(tc.change))
			if got.Coins != tc.coins || got.Reason != tc.reason || got.Review != tc.review || !slices.Equal(got.Flags, tc.flags) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

// B-BR-COIN-11, -12.
func TestReleaseSteps(t *testing.T) {
	received := visitAt
	due, deadline := received.Add(ReleaseDelay), received.Add(23*time.Hour)
	for _, tc := range []struct {
		name string
		f    PendingFacts
		at   time.Time
		want Step
	}{
		{"one second early", PendingFacts{Review: ReviewNone, PricesLeft: 1}, due.Add(-time.Second), Step{}},
		{"48 hours", PendingFacts{Review: ReviewNone, PricesLeft: 1}, due, Step{Credit: true}},
		{"confirmed early", PendingFacts{Review: ReviewNone, PricesLeft: 1, Confirmed: true}, received.Add(time.Hour), Step{Credit: true}},
		{"approved is still pending", PendingFacts{Review: ReviewApproved, PricesLeft: 1}, received.Add(time.Hour), Step{}},
		{"approved and confirmed", PendingFacts{Review: ReviewApproved, PricesLeft: 1, Confirmed: true}, received.Add(time.Hour), Step{Credit: true}},
		{"a waiting review beats a confirmation", PendingFacts{Review: ReviewWaiting, PricesLeft: 1, Confirmed: true}, deadline.Add(-time.Second), Step{}},
		{"new member not reviewed in time", PendingFacts{Review: ReviewWaiting, Flags: []Flag{FlagNewMember}, PricesLeft: 1}, deadline, Step{ReviewEnded: true}},
		{"sample not reviewed, confirmed", PendingFacts{Review: ReviewWaiting, Flags: []Flag{FlagSample}, PricesLeft: 1, Confirmed: true}, deadline, Step{ReviewEnded: true, Credit: true}},
		{"new member not reviewed at 48 hours", PendingFacts{Review: ReviewExpired, Flags: []Flag{FlagNewMember}, PricesLeft: 1}, due, Step{Credit: true}},
		{"flagged and not reviewed", PendingFacts{Review: ReviewWaiting, Flags: []Flag{FlagSimilarPhoto, FlagNewMember}, PricesLeft: 1, Confirmed: true}, deadline, Step{ReviewEnded: true, Close: true, Reason: ReasonReviewExpired}},
		{"flagged and approved", PendingFacts{Review: ReviewApproved, Flags: []Flag{FlagSimilarPhoto}, PricesLeft: 1}, due, Step{Credit: true}},
		{"disputed", PendingFacts{Review: ReviewNone, PricesLeft: 1, Disputed: true, Confirmed: true}, due.Add(1000 * time.Hour), Step{}},
		{"suspended", PendingFacts{Review: ReviewNone, PricesLeft: 1, Suspended: true}, due, Step{}},
		{"new member who sent late", PendingFacts{Review: ReviewWaiting, Flags: []Flag{FlagNewMember}, PricesLeft: 1, Confirmed: true, ReceivedAt: deadline.Add(time.Second - PhotoReviewWindow)}, deadline, Step{ReviewEnded: true, Close: true, Reason: ReasonReviewExpired}},
		{"sample sent just in time", PendingFacts{Review: ReviewWaiting, Flags: []Flag{FlagSample}, PricesLeft: 1, ReceivedAt: deadline.Add(-PhotoReviewWindow)}, deadline, Step{ReviewEnded: true}},
		{"sent late and approved", PendingFacts{Review: ReviewApproved, Flags: []Flag{FlagNewMember}, PricesLeft: 1, ReceivedAt: deadline.Add(-time.Hour)}, due, Step{Credit: true}},
		{"sent late, no review needed", PendingFacts{Review: ReviewNone, PricesLeft: 1, ReceivedAt: deadline.Add(-time.Hour)}, due, Step{Credit: true}},
		{"blocked", PendingFacts{Review: ReviewNone, PricesLeft: 1, Blocked: true}, received, Step{Close: true, Reason: ReasonBlocked}},
		{"blocked during a review", PendingFacts{Review: ReviewWaiting, PricesLeft: 1, Blocked: true, Confirmed: true}, received, Step{Close: true, Reason: ReasonBlocked}},
		{"no price left", PendingFacts{Review: ReviewNone}, received, Step{Close: true, Reason: ReasonPriceRemoved}},
		{"no price left during a review", PendingFacts{Review: ReviewWaiting, Confirmed: true}, received, Step{Close: true, Reason: ReasonPriceRemoved}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.f.ReleaseAt, tc.f.ReviewDeadline = due, deadline
			if tc.f.ReceivedAt.IsZero() {
				tc.f.ReceivedAt = received
			}
			if got := Release(tc.f, tc.at); got != tc.want {
				t.Fatalf("got %+v want %+v", got, tc.want)
			}
		})
	}
	for _, flag := range []Flag{FlagNoStationPin, FlagExternalCamera, FlagSimilarPhoto, FlagUnusualPrice} {
		f := PendingFacts{Review: ReviewWaiting, Flags: []Flag{flag}, PricesLeft: 1, ReceivedAt: received, ReleaseAt: due, ReviewDeadline: deadline}
		if got := Release(f, deadline); !got.Close || got.Reason != ReasonReviewExpired {
			t.Errorf("%s released without a person: %+v", flag, got)
		}
	}
}
