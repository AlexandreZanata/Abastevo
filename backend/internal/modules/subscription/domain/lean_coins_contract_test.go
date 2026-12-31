package domain

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanTime places the seconds of the model on the calendar.
func leanTime(seconds int64) time.Time { return time.Unix(1_800_000_000+seconds, 0).UTC() }

func leanOptional(seconds *int64) time.Time {
	if seconds == nil {
		return time.Time{}
	}
	return leanTime(*seconds)
}

func leanSeconds(at time.Time) int64 { return at.Unix() - leanTime(0).Unix() }

// The coins module admits an exchange and this one gives the days; both
// models are proved to agree in contracts/lean/Abastevo/Rules/CoinsExchange.lean.
func TestLeanContractCoinTime(t *testing.T) {
	type in struct {
		Current             *int64
		Now, Duration, Bank int64
	}
	type out [2]any // the error and the new end
	leancontract.Replay(t, "coins/coin-time", func(c in) out {
		end, err := ExtendCoinEnd(leanOptional(c.Current), leanTime(c.Now),
			time.Duration(c.Duration)*time.Second, time.Duration(c.Bank)*time.Second)
		switch {
		case errors.Is(err, ErrInvalid):
			return out{"invalid", 0.0}
		case errors.Is(err, ErrCoinBank):
			return out{"full", 0.0}
		default:
			return out{"", float64(leanSeconds(end))}
		}
	})
}

func TestLeanContractPremiumSources(t *testing.T) {
	type held struct {
		Apple, Retired bool
		State          State
		Stop, Verified *int64
		Web, Admin     []int
		WebStop        *int64 `json:"web_stop"`
		Ads, Coins     *int64
		Grants         []*int64
	}
	type in struct {
		Now  int64
		Live bool
		Held *held
	}
	type out struct {
		State   State
		Reason  string
		Caps    []int
		Stop    *int64
		Sources []string
		Ends    []*int64
	}
	bundle := PremiumCapabilities()
	names := func(numbers []int) []string {
		var list []string
		for _, number := range numbers {
			list = append(list, bundle[number])
		}
		return list
	}
	seconds := func(at *time.Time) *int64 {
		if at == nil {
			return nil
		}
		value := leanSeconds(*at)
		return &value
	}
	leancontract.Replay(t, "coins/premium-sources", func(c in) out {
		var snapshot *Snapshot
		if h := c.Held; h != nil {
			snapshot = &Snapshot{
				State: h.State, ValidUntil: leanOptional(h.Stop), VerifiedAt: leanOptional(h.Verified), Retired: h.Retired,
				WebCapabilities: names(h.Web), WebValidUntil: leanOptional(h.WebStop),
				AdValidUntil: leanOptional(h.Ads), CoinValidUntil: leanOptional(h.Coins), AdminCapabilities: names(h.Admin),
			}
			if h.Apple {
				snapshot.Provider = ProviderAppStore
			}
			// The store gives the latest end of the grants, as adminGrants does.
			for _, end := range h.Grants {
				tier := TierStatus{Tier: "PRO", Source: "admin"}
				if end != nil {
					until := leanTime(*end)
					tier.ValidUntil = &until
					if until.After(snapshot.AdminValidUntil) {
						snapshot.AdminValidUntil = until
					}
				}
				snapshot.Tiers = append(snapshot.Tiers, tier)
			}
		}
		status := Evaluate(snapshot, leanTime(c.Now), c.Live)
		got := out{status.State, status.Reason, []int{}, seconds(status.ValidUntil), []string{}, []*int64{}}
		for _, name := range status.Capabilities {
			got.Caps = append(got.Caps, slices.Index(bundle, name))
		}
		for _, tier := range status.Tiers {
			got.Sources, got.Ends = append(got.Sources, tier.Source), append(got.Ends, seconds(tier.ValidUntil))
		}
		return got
	})
}

func TestLeanContractAppStoreState(t *testing.T) {
	type in struct {
		Status          int
		Renews, Revoked bool
		Expires         int64
		Grace           *int64
	}
	type out [2]any // the state and the end of the access
	leancontract.Replay(t, "coins/app-store-state", func(c in) out {
		state := AppStoreState(c.Status, c.Renews, c.Revoked)
		return out{string(state), float64(leanSeconds(AppStoreValidUntil(state, leanTime(c.Expires), leanOptional(c.Grace))))}
	})
}

func TestLeanContractAcknowledgementRetry(t *testing.T) {
	// The wait after the attempt and the minute when that attempt starts.
	leancontract.Replay(t, "coins/acknowledgement-retry", func(attempt int32) [2]int64 {
		var start time.Duration
		for n := int32(1); n < attempt; n++ {
			start += AcknowledgementRetryDelay(n)
		}
		return [2]int64{int64(AcknowledgementRetryDelay(attempt) / time.Minute), int64(start / time.Minute)}
	})
	if AcknowledgementAttempts != 80 || AcknowledgementWindow != 72*time.Hour {
		t.Error("the proof counts 80 attempts over three days")
	}
}

// leanAdPolicy is minutes, ads a day and days of the bank.
type leanAdPolicy [3]int

func (p leanAdPolicy) policy() AdRewardPolicy {
	return AdRewardPolicy{RewardMinutes: p[0], DailyLimit: p[1], BankDays: p[2]}
}

func TestLeanContractAdOffer(t *testing.T) {
	type in struct {
		Policy               leanAdPolicy
		Credited, Open, Hour int
		Earned               *int64
		Now                  int64
		On                   bool
	}
	type credit struct {
		Reason  AdReason
		Stop    *int64
		Minutes int
	}
	type out struct {
		Can    bool
		Reason AdReason
		Earned *int64
		Credit credit
	}
	leancontract.Replay(t, "coins/ad-offer", func(c in) out {
		policy, now := c.Policy.policy(), leanTime(c.Now)
		ledger := AdLedger{
			CreditedToday: c.Credited, OpenTickets: c.Open, IssuedLastHour: c.Hour, EarnedUntil: leanOptional(c.Earned),
		}
		offer := policy.Offer(ledger, now, c.On)
		if offer.Enabled != c.On || offer.MinutesPerAd != c.Policy[0] || offer.DailyLimit != c.Policy[1] ||
			offer.CreditedToday != c.Credited || offer.OpenTickets != c.Open {
			t.Errorf("%+v: the offer names another rule: %+v", c, offer)
		}
		got := out{Can: offer.CanRequest, Reason: offer.Reason}
		if offer.EarnedUntil != nil {
			until := leanSeconds(*offer.EarnedUntil)
			got.Earned = &until
		}
		stop, minutes, reason := policy.Credit(ledger, now)
		got.Credit = credit{Reason: reason, Minutes: minutes}
		if !stop.IsZero() {
			until := leanSeconds(stop)
			got.Credit.Stop = &until
		}
		return got
	})
}

func TestLeanContractAdPolicy(t *testing.T) {
	leancontract.Replay(t, "coins/ad-policy", func(p leanAdPolicy) bool { return p.policy().Valid() })
}

func TestLeanContractAdDay(t *testing.T) {
	leancontract.Replay(t, "coins/ad-day", func(now int64) [2]int64 {
		day, reset := AdDay(time.Unix(now, 0))
		if day.Unix()%86400 != 0 {
			t.Errorf("%s is not a date", day)
		}
		return [2]int64{day.Unix() / 86400, reset.Unix()}
	})
}

func TestLeanContractAdTicket(t *testing.T) {
	type in struct {
		State     string
		Stop, Now int64
		Minutes   int
	}
	type out [2]any // the state and the minutes that the owner sees
	leancontract.Replay(t, "coins/ad-ticket", func(c in) out {
		record := AdTicketRecord{ID: "ticket", State: c.State, ExpiresAt: leanTime(c.Stop), CreditedMinutes: c.Minutes}
		view := record.View(leanTime(c.Now))
		return out{view.State, float64(view.CreditedMinutes)}
	})
}

// B-BR-ADS-09: only the subscription and the owner's own data export read an
// ad ticket or the time that ads earned. Trust, moderation, consensus,
// community and every ranking stay without a query of these tables and without
// the package of the generated queries, so an ad cannot change them and no free
// feature can ask for one. The watch over the modules counts the rows that a
// reward left wrong and tells the owner; it decides nothing. A new reader fails
// here until somebody adds it on purpose.
func TestNobodyElseReadsAnAdReward(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime caller unavailable")
	}
	backend := filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
	table := regexp.MustCompile(`\bpremium_ad_(tickets|balances)\b|/db/queries/subscription"`)
	readers := []string{
		"db/queries/subscription/", "internal/modules/subscription/adapters/",
		"internal/modules/privacy/adapters/account_export_sections.go",
		"internal/platform/modulehealth/contracts_revenue.go",
	}
	found := map[string]bool{}
	for _, root := range []string{"cmd", "db/queries", "internal"} {
		err := filepath.WalkDir(filepath.Join(backend, root), func(path string, entry fs.DirEntry, err error) error {
			code := strings.HasSuffix(path, ".sql") || strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
			if err != nil || entry.IsDir() || !code {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil || !table.Match(raw) {
				return err
			}
			name, err := filepath.Rel(backend, path)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			reader := slices.IndexFunc(readers, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
			if reader < 0 {
				t.Errorf("%s reads an ad reward", name)
				return nil
			}
			found[readers[reader]] = true
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A list that no longer matches the tree would guard nothing.
	for _, reader := range readers {
		if !found[reader] {
			t.Errorf("%s no longer reads an ad reward", reader)
		}
	}
}
