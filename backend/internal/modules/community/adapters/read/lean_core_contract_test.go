package read

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	community "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/community"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractCurrentPrice(t *testing.T) {
	type in struct {
		Now                      int64
		Availability, Confidence string
		Amount, Anchor, Expires  *int64
	}
	type out struct {
		Availability, Confidence, Freshness string
		Amount                              *int64
	}
	epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	minute := func(at int64) time.Time { return epoch.Add(time.Duration(at) * time.Minute) }
	leancontract.Replay(t, "core/current-price", func(c in) out {
		row := community.CommunityCurrentPrice{Availability: c.Availability, Confidence: c.Confidence}
		if c.Amount != nil {
			row.AmountMilliBrl = pgtype.Int8{Int64: *c.Amount, Valid: true}
			row.RepresentativeObservationID = pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
		}
		if c.Anchor != nil {
			row.AnchorReceivedAt = pgtype.Timestamptz{Time: minute(*c.Anchor), Valid: true}
		}
		if c.Expires != nil {
			row.ExpiresAt = pgtype.Timestamptz{Time: minute(*c.Expires), Valid: true}
		}
		view := mapView(row, minute(c.Now))
		if view.HasAmount != (view.RepresentativeID != "") {
			t.Errorf("%+v: the amount and its observation do not go together", c)
		}
		answer := out{Availability: view.Availability, Confidence: view.Confidence, Freshness: view.Freshness}
		if view.HasAmount {
			answer.Amount = &view.AmountMilliBrl
		}
		return answer
	})
}
