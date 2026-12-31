package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Distances and accuracies of the model are quarters of a metre, which a
// float64 holds exactly.
func TestLeanContractPresenceBand(t *testing.T) {
	type in struct {
		Verified, Pinned   bool
		Accuracy, Distance int64
	}
	leancontract.Replay(t, "coins/presence-band", func(c in) Presence {
		return Band(Fix{Verified: c.Verified, AccuracyM: float64(c.Accuracy) / 4}, c.Pinned, float64(c.Distance)/4)
	})
}

const leanOwner = "owner"

// leanPrice names the numbers of the model: fuel 1 differs from fuel 0 only
// in the unit, and condition 2 from condition 1 only in the qualifier.
func leanPrice(fuel, condition, milli int64) Price {
	fuels := [][2]string{{"GASOLINE_REGULAR", "LITRE"}, {"GASOLINE_REGULAR", "M3"}, {"ETHANOL", "LITRE"}}
	conditions := [][2]string{{"STANDARD", ""}, {"CASH", ""}, {"CASH", "app"}}
	return Price{
		Key: PriceKey{
			Product: fuels[fuel][0], Unit: fuels[fuel][1],
			Condition: conditions[condition][0], Qualifier: conditions[condition][1],
		},
		AmountMilli: milli,
	}
}

func leanReporter(number int64) string {
	return []string{leanOwner, "one", "two", "three"}[number]
}

func TestLeanContractVisitAmount(t *testing.T) {
	type in struct {
		Prices  [][3]int64
		Reports [][7]int64 // fuel, condition, thousandths, age, reporter, account, photo
	}
	leancontract.Replay(t, "coins/visit-amount", func(c in) int {
		var prices []Price
		for _, p := range c.Prices {
			prices = append(prices, leanPrice(p[0], p[1], p[2]))
		}
		var reports []Report
		for _, r := range c.Reports {
			reports = append(reports, Report{
				Price: leanPrice(r[0], r[1], r[2]), At: visitAt.Add(-time.Duration(r[3]) * time.Second),
				Reporter: leanReporter(r[4]), Account: r[5] == 1, Photo: r[6] == 1,
			})
		}
		return Amount(leanOwner, prices, reports, visitAt)
	})
}

func TestLeanContractVisitSettlement(t *testing.T) {
	type in struct {
		Presence                         Presence
		Priced                           bool
		Worth                            int
		External, Similar, Unusual       bool
		Own, Blocked, Suspended, Sampled bool
		Approved                         int
		Usage                            [4]int // day, station and day, station and week, coins of the week
	}
	type out struct {
		Coins  int
		Reason Reason
		Flags  []Flag
		Review bool
	}
	mine := leanPrice(0, 0, 5990)
	hour := visitAt.Add(-time.Hour)
	// The reports that make the visit worth each line of the table.
	worth := map[int][]Report{
		20: nil,
		10: {{Price: leanPrice(0, 0, 5980), At: hour, Reporter: "one", Account: true, Photo: true}},
		5:  {{Price: mine, At: hour, Reporter: "one", Account: true, Photo: true}},
		0:  {{Price: mine, At: hour, Reporter: leanOwner, Account: true, Photo: true}},
	}
	leancontract.Replay(t, "coins/visit-settlement", func(c in) out {
		facts := VisitFacts{
			Owner: leanOwner, ReceivedAt: visitAt, Presence: c.Presence, Reports: worth[c.Worth],
			ExternalCamera: c.External, SimilarPhoto: c.Similar, UnusualPrice: c.Unusual,
			OwnStation: c.Own, Blocked: c.Blocked, Suspended: c.Suspended, Sampled: c.Sampled, ApprovedVisits: c.Approved,
			Usage: Usage{Day: c.Usage[0], StationDay: c.Usage[1], StationWeek: c.Usage[2], WeekCoins: c.Usage[3]},
		}
		if c.Priced {
			facts.Prices = []Price{mine}
		}
		got := Settle(facts)
		return out{got.Coins, got.Reason, append([]Flag{}, got.Flags...), got.Review}
	})
}

// leanTime places the seconds of the model on the calendar.
func leanTime(seconds int64) time.Time { return time.Unix(1_800_000_000+seconds, 0) }

func TestLeanContractVisitRelease(t *testing.T) {
	type in struct {
		Review                                  ReviewState
		Flags                                   []Flag
		Received, Deadline, Now                 int64
		ReleaseAt                               int64 `json:"release_at"`
		Prices                                  int
		Disputed, Confirmed, Suspended, Blocked bool
	}
	type out struct {
		Credit, Close bool
		Reason        Reason
		ReviewEnded   bool `json:"review_ended"`
	}
	leancontract.Replay(t, "coins/visit-release", func(c in) out {
		step := Release(PendingFacts{
			Review: c.Review, Flags: c.Flags, ReceivedAt: leanTime(c.Received), ReviewDeadline: leanTime(c.Deadline),
			ReleaseAt: leanTime(c.ReleaseAt), PricesLeft: c.Prices, Disputed: c.Disputed, Confirmed: c.Confirmed,
			Suspended: c.Suspended, Blocked: c.Blocked,
		}, leanTime(c.Now))
		return out{step.Credit, step.Close, step.Reason, step.ReviewEnded}
	})
}

// leanPeriod is [start, stop]; a null stop is a suspension without an end and
// a null period is no suspension.
type leanPeriod *[2]*int64

func leanSuspension(p leanPeriod) Suspension {
	if p == nil {
		return Suspension{}
	}
	held := Suspension{From: leanTime(*p[0]), Reason: SuspendedByTeam}
	if p[1] != nil {
		held.Until = leanTime(*p[1])
	}
	return held
}

func leanPeriodOf(s Suspension) leanPeriod {
	seconds := func(at time.Time) *int64 {
		if at.IsZero() {
			return nil
		}
		value := at.Unix() - leanTime(0).Unix()
		return &value
	}
	if s.From.IsZero() {
		return nil
	}
	return &[2]*int64{seconds(s.From), seconds(s.Until)}
}

func TestLeanContractSuspensionPeriod(t *testing.T) {
	type in struct {
		Held leanPeriod
		At   int64
	}
	type out struct {
		Covers  bool
		InForce bool `json:"in_force"`
	}
	leancontract.Replay(t, "coins/suspension-period", func(c in) out {
		held := leanSuspension(c.Held)
		return out{held.Covers(leanTime(c.At)), held.InForce(leanTime(c.At))}
	})
}

func TestLeanContractSuspensionChange(t *testing.T) {
	type in struct {
		Held, New leanPeriod
		Now       int64
	}
	type out struct{ Replacing, Longest, Lifted leanPeriod }
	leancontract.Replay(t, "coins/suspension-change", func(c in) out {
		held, next, now := leanSuspension(c.Held), leanSuspension(c.New), leanTime(c.Now)
		replaced, longest := next.Replacing(held, now), next.Longest(held, now)
		return out{leanPeriodOf(replaced), leanPeriodOf(longest), leanPeriodOf(held.Lifted(now))}
	})
}

func leanOptional(seconds *int64) time.Time {
	if seconds == nil {
		return time.Time{}
	}
	return leanTime(*seconds)
}

func TestLeanContractExchangeAdmission(t *testing.T) {
	type in struct {
		Balance, Visits, Days int
		Created               *int64
		Suspended             bool
		OtherPremium          bool   `json:"other_premium"`
		CoinUntil             *int64 `json:"coin_until"`
		Now                   int64
	}
	offer, found := FindOffer(OfferWeek)
	if !found {
		t.Fatal("the offer of the policy is gone")
	}
	leancontract.Replay(t, "coins/exchange-admission", func(c in) ExchangeReason {
		return offer.Admit(ExchangeFacts{
			Balance: c.Balance, AccountCreatedAt: leanOptional(c.Created), CreditedVisits: c.Visits, CreditedDays: c.Days,
			Suspended: c.Suspended, OtherPremium: c.OtherPremium, CoinUntil: leanOptional(c.CoinUntil),
		}, leanTime(c.Now))
	})
}
