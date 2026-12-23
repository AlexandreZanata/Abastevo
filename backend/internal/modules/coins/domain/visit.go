package domain

import "time"

// Presence is the band that the photo receipt keeps (B-BR-COIN-03).
type Presence string

const (
	Near    Presence = "NEAR"
	Far     Presence = "FAR"
	Unknown Presence = "UNKNOWN"
	NoPin   Presence = "NO_PIN"
)

// State is the life of a visit. CREDITED and CLOSED are final.
type State string

const (
	Open     State = "OPEN"
	Pending  State = "PENDING"
	Credited State = "CREDITED"
	Closed   State = "CLOSED"
)

// ReviewState is the life of the review of a visit. Expired means that it
// ended without a decision of a person.
type ReviewState string

const (
	ReviewNone     ReviewState = "NONE"
	ReviewWaiting  ReviewState = "WAITING"
	ReviewApproved ReviewState = "APPROVED"
	ReviewRejected ReviewState = "REJECTED"
	ReviewFraud    ReviewState = "FRAUD"
	ReviewExpired  ReviewState = "EXPIRED"
)

// Reason tells the driver why a visit earned zero coins.
type Reason string

const (
	ReasonPriceRemoved  Reason = "price-removed"
	ReasonSuspended     Reason = "suspended"
	ReasonBlocked       Reason = "blocked"
	ReasonOwnStation    Reason = "own-station"
	ReasonTooFar        Reason = "too-far"
	ReasonNoLocation    Reason = "no-location"
	ReasonRecentPrice   Reason = "recent-price"
	ReasonDailyLimit    Reason = "daily-limit"
	ReasonStationLimit  Reason = "station-limit"
	ReasonWeeklyLimit   Reason = "weekly-limit"
	ReasonReviewExpired Reason = "review-expired"
	ReasonRejected      Reason = "rejected"
	ReasonFraud         Reason = "fraud"
	ReasonExpired       Reason = "expired"
)

// Flag names a rule that sends a visit to review.
type Flag string

const (
	FlagNoStationPin   Flag = "no-station-pin"
	FlagExternalCamera Flag = "external-camera"
	FlagSimilarPhoto   Flag = "similar-photo"
	FlagUnusualPrice   Flag = "unusual-price"
	FlagNewMember      Flag = "new-member"
	FlagSample         Flag = "sample"
)

// needsPerson reports a flag of B-BR-COIN-04, -05 or -06: without a decision
// of a person the visit earns nothing. The other two flags only choose who is
// looked at.
func (f Flag) needsPerson() bool { return f != FlagNewMember && f != FlagSample }

// PriceKey is the exact price a report is about.
type PriceKey struct {
	Product, Unit, Condition, Qualifier string
}

// Price is one price of the visit that still counts: validated and visible.
type Price struct {
	Key         PriceKey
	AmountMilli int64
}

// Report is a validated, visible price that another receipt sent for the same
// station before the visit.
type Report struct {
	Price
	At time.Time
	// Reporter identifies the person: the account, or the contributor when no
	// account is bound. Account tells the two apart.
	Reporter string
	Account  bool
	// Photo tells a photographed price from a typed one.
	Photo bool
}

// Amount takes the highest line of the table that applies (B-BR-COIN-08).
// owner is the reporter identity of the visit's own account; reports may come
// in any order and those not sent before at are ignored.
func Amount(owner string, prices []Price, reports []Report, at time.Time) int {
	if len(prices) == 0 {
		return 0
	}
	type fuel struct{ product, unit string }
	var stationRecent bool
	fuelRecent := map[fuel]bool{}
	last := map[PriceKey]Report{}
	seenToday := map[Price]bool{}
	for _, r := range reports {
		if !r.At.Before(at) {
			continue
		}
		age := at.Sub(r.At)
		stationRecent = stationRecent || age < StationStaleAfter
		if age <= FuelStaleAfter {
			fuelRecent[fuel{r.Key.Product, r.Key.Unit}] = true
			seenToday[r.Price] = true
		}
		// A driver cannot make a change by typing another price first.
		if r.Reporter == owner && !r.Photo {
			continue
		}
		if seen, ok := last[r.Key]; !ok || r.At.After(seen.At) {
			last[r.Key] = r
		}
	}
	if !stationRecent {
		return CoinsStaleStation
	}
	best := 0
	for _, p := range prices {
		previous, known := last[p.Key]
		switch {
		// The age belongs to the fuel, so another payment condition of the
		// same fuel does not turn a recent price into a new one.
		case !fuelRecent[fuel{p.Key.Product, p.Key.Unit}], known && previous.AmountMilli != p.AmountMilli && !seenToday[p]:
			return CoinsNewPrice
		case firstConfirmation(owner, p, reports, at):
			best = CoinsConfirmation
		}
	}
	return best
}

// firstConfirmation: exactly one person reported this price in the last 24
// hours, and that person is another account.
func firstConfirmation(owner string, p Price, reports []Report, at time.Time) bool {
	reporter, account := "", false
	for _, r := range reports {
		if r.Price != p || !r.At.Before(at) || at.Sub(r.At) > FuelStaleAfter {
			continue
		}
		if reporter != "" && r.Reporter != reporter {
			return false
		}
		reporter, account = r.Reporter, r.Account
	}
	return account && reporter != "" && reporter != owner
}

// Usage counts the pending and credited visits of the account that weigh on
// the limits of the visit being settled (B-BR-COIN-09).
type Usage struct {
	Day         int
	StationDay  int
	StationWeek int
	WeekCoins   int
}

// VisitFacts is what the server knows ten minutes after the first price.
type VisitFacts struct {
	Owner          string
	ReceivedAt     time.Time
	Presence       Presence
	Prices         []Price
	Reports        []Report
	ExternalCamera bool
	SimilarPhoto   bool
	UnusualPrice   bool
	OwnStation     bool
	Blocked        bool
	Suspended      bool
	Usage          Usage
	ApprovedVisits int
	Sampled        bool
}

// Settlement is the single decision of a visit. A zero amount has a reason.
// Flags of the photo and the prices are reported for every visit; Review says
// whether a person must look.
type Settlement struct {
	Coins  int
	Reason Reason
	Flags  []Flag
	Review bool
}

// Settle decides a visit once (B-BR-COIN-04..10).
func Settle(f VisitFacts) Settlement {
	var out Settlement
	for _, c := range []struct {
		on   bool
		flag Flag
	}{
		{f.Presence == NoPin, FlagNoStationPin},
		{f.ExternalCamera, FlagExternalCamera},
		{f.SimilarPhoto, FlagSimilarPhoto},
		{f.UnusualPrice, FlagUnusualPrice},
	} {
		if c.on {
			out.Flags = append(out.Flags, c.flag)
		}
	}
	amount := Amount(f.Owner, f.Prices, f.Reports, f.ReceivedAt)
	left := WeeklyCoins - f.Usage.WeekCoins
	switch {
	case len(f.Prices) == 0:
		out.Reason = ReasonPriceRemoved
	case f.Suspended:
		out.Reason = ReasonSuspended
	case f.Blocked:
		out.Reason = ReasonBlocked
	case f.OwnStation:
		out.Reason = ReasonOwnStation
	case f.Presence == Far:
		out.Reason = ReasonTooFar
	case f.Presence != Near && f.Presence != NoPin:
		out.Reason = ReasonNoLocation
	case amount == 0:
		out.Reason = ReasonRecentPrice
	case f.Usage.Day >= DailyVisits:
		out.Reason = ReasonDailyLimit
	case f.Usage.StationDay >= DailyStationVisits || f.Usage.StationWeek >= WeekStationVisits:
		out.Reason = ReasonStationLimit
	case left <= 0:
		out.Reason = ReasonWeeklyLimit
	default:
		out.Coins = min(amount, left)
	}
	if out.Coins == 0 {
		return out
	}
	if f.ApprovedVisits < ReviewedVisits {
		out.Flags = append(out.Flags, FlagNewMember)
	}
	if len(out.Flags) == 0 && f.Sampled {
		out.Flags = append(out.Flags, FlagSample)
	}
	out.Review = len(out.Flags) > 0
	return out
}

// PendingFacts is what the server knows about a pending visit.
type PendingFacts struct {
	Review         ReviewState
	Flags          []Flag
	ReceivedAt     time.Time
	ReviewDeadline time.Time
	ReleaseAt      time.Time
	// PricesLeft counts the prices that are still validated and visible.
	PricesLeft int
	Disputed   bool
	Confirmed  bool
	Suspended  bool
	// Blocked: community trust blocked the driver now (B-BR-COIN-07).
	Blocked bool
}

// late reports that the driver sent the prices when the photo had little time
// left. The team then had no fair chance to look (B-BR-COIN-11).
func (f PendingFacts) late() bool { return f.ReviewDeadline.Sub(f.ReceivedAt) < PhotoReviewWindow }

// Step is what happens to a pending visit now.
type Step struct {
	// Credit pays the visit and Close ends it with zero coins and Reason; with
	// neither, the visit keeps waiting.
	Credit, Close bool
	Reason        Reason
	// ReviewEnded reports that the photo expired without a decision.
	ReviewEnded bool
}

// Release decides a pending visit (B-BR-COIN-11 and -12).
func Release(f PendingFacts, now time.Time) Step {
	var step Step
	if f.Review == ReviewWaiting && !now.Before(f.ReviewDeadline) {
		step.ReviewEnded = true
	}
	if f.PricesLeft == 0 {
		step.Close, step.Reason = true, ReasonPriceRemoved
		return step
	}
	if f.Blocked {
		step.Close, step.Reason = true, ReasonBlocked
		return step
	}
	if step.ReviewEnded {
		if f.late() {
			step.Close, step.Reason = true, ReasonReviewExpired
			return step
		}
		for _, flag := range f.Flags {
			if flag.needsPerson() {
				step.Close, step.Reason = true, ReasonReviewExpired
				return step
			}
		}
	}
	waiting := f.Review == ReviewWaiting && !step.ReviewEnded
	due := f.Confirmed || !now.Before(f.ReleaseAt)
	step.Credit = due && !waiting && !f.Disputed && !f.Suspended
	return step
}
