package client

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanFis2AllowanceFits(t *testing.T) {
	type in struct {
		Plan               string
		Confirmed, Pending int64
	}
	type out struct {
		Limit int64
		Fits  bool
	}
	leancontract.Replay(t, "fis2/allowance-fits", func(c in) out {
		return out{Limit: DocumentLimit(c.Plan), Fits: DocumentFits(c.Plan, c.Confirmed, c.Pending)}
	})
}

// The database keeps the places. Here a map stands for it, so that the
// decision of DocumentFits is seen over a whole sequence.
func TestLeanFis2AllowanceRun(t *testing.T) {
	type in struct {
		Confirmed int
		Steps     []struct {
			Reserve, Settle int
			Document        bool
		}
	}
	type out struct {
		Accepted           []bool
		Confirmed, Pending int64
	}
	leancontract.Replay(t, "fis2/allowance-run", func(c in) out {
		places := map[int]string{}
		for i := range c.Confirmed {
			places[i+1] = "confirmed"
		}
		count := func(worth string) (n int64) {
			for _, v := range places {
				if v == worth {
					n++
				}
			}
			return n
		}
		got := out{Accepted: []bool{}}
		for _, s := range c.Steps {
			accepted := true
			if s.Reserve != 0 {
				if places[s.Reserve] == "" {
					if accepted = DocumentFits("STARTER", count("confirmed"), count("pending")); accepted {
						places[s.Reserve] = "pending"
					}
				}
			} else if places[s.Settle] == "pending" {
				places[s.Settle] = map[bool]string{true: "confirmed", false: "released"}[s.Document]
			}
			got.Accepted = append(got.Accepted, accepted)
		}
		got.Confirmed, got.Pending = count("confirmed"), count("pending")
		return got
	})
}
