package domain

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model counts minutes from this instant.
var leanEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func leanMinute(at int64) time.Time { return leanEpoch.Add(time.Duration(at) * time.Minute) }

func TestLeanContractConsensus(t *testing.T) {
	type vote struct {
		Voter, Event, Amount, Received, Anchor, Confirms, Photo int64
		Tier                                                    string
	}
	type in struct {
		Now    int64
		Review bool
		Votes  []vote
	}
	type out struct {
		Verdict, Confidence, Freshness                     string
		Amount, Expires, Supporters, Confirmations, Groups int64
		Reasons                                            []string
	}
	key := PriceKey{StationID: "s", Product: "ETHANOL", Unit: "L", ConditionKind: "STANDARD", Qualifier: StandardQualifier}
	leancontract.Replay(t, "core/consensus", func(c in) out {
		votes := make([]Vote, 0, len(c.Votes))
		for _, v := range c.Votes {
			one := Vote{
				VoterRef: fmt.Sprintf("p%02d", v.Voter), AuthorRef: fmt.Sprintf("p%02d", v.Voter),
				ObservationID: fmt.Sprintf("o%02d", v.Event), EventID: fmt.Sprintf("e%02d", v.Event),
				AmountMilli: v.Amount, ReceivedAt: leanMinute(v.Received), AnchorReceivedAt: leanMinute(v.Anchor),
				TrustTier: v.Tier, StationID: key.StationID, Product: key.Product, Unit: key.Unit,
				ConditionKind: key.ConditionKind, Qualifier: key.Qualifier,
			}
			if v.Tier == "" {
				one.TrustTier = "NEW"
			}
			if v.Confirms != 0 {
				one.ConfirmationID, one.AuthorRef = "c"+one.EventID, fmt.Sprintf("p%02d", v.Confirms)
			}
			if v.Photo != 0 {
				one.PhotoValidated, one.MediaKey = true, fmt.Sprintf("m%02d", v.Photo)
			}
			votes = append(votes, one)
		}
		got, err := Compute(key, votes, leanMinute(c.Now), Options{Version: ConsensusCommunity, ModerationOpen: c.Review})
		if err != nil {
			t.Fatal(err)
		}
		answer := out{
			Verdict: got.Verdict, Confidence: got.Confidence, Freshness: got.Freshness, Amount: got.AmountMilli,
			Supporters: int64(got.Supporters), Confirmations: int64(got.Confirmations), Groups: int64(got.Groups),
			Reasons: append([]string{}, got.Reasons...),
		}
		if !got.ExpiresAt.IsZero() {
			answer.Expires = int64(got.ExpiresAt.Sub(leanEpoch) / time.Minute)
		}
		// The exclusions keep the order of the input; the model has them sorted.
		slices.Sort(answer.Reasons)
		return answer
	})
}
