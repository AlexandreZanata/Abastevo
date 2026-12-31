package domain

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanPricesCNPJ(number int) string { return fmt.Sprintf("11222333%06d", number) }

func leanPricesStation(number int) string {
	if number == 0 {
		return ""
	}
	return "station-" + strconv.Itoa(number)
}

func TestLeanPricesRecordStation(t *testing.T) {
	type in struct {
		CNPJ   *int `json:"cnpj"`
		Days   bool `json:"days"`
		Branch bool `json:"branch"`
		Rows   []struct {
			CNPJ    int  `json:"cnpj"`
			Station int  `json:"station"`
			Current bool `json:"current"`
			Active  bool `json:"active"`
		} `json:"rows"`
	}
	type out struct {
		Kind    string `json:"kind"`
		Station *int   `json:"station"`
	}
	leancontract.Replay(t, "prices/record-station", func(c in) out {
		record := SourceRecord{RecordKey: "record", CNPJ: "not a CNPJ", ObservedAt: "2026-12-20"}
		if c.CNPJ != nil {
			record.CNPJ = leanPricesCNPJ(*c.CNPJ)
		}
		if !c.Days {
			record.ObservedAt = "2026-02-30"
		}
		var evidence []IdentityEvidence
		for _, row := range c.Rows {
			evidence = append(evidence, IdentityEvidence{
				CNPJ: leanPricesCNPJ(row.CNPJ), StationID: leanPricesStation(row.Station), Current: row.Current, StationActive: row.Active,
			})
		}
		got := ResolveCurrentIdentity(record, "2026-12-29", evidence, c.Branch)
		answer := out{Kind: string(got.Kind)}
		if got.Link.Active {
			var station int
			if _, err := fmt.Sscanf(got.Link.StationID, "station-%d", &station); err != nil {
				t.Fatal(err)
			}
			answer.Station = &station
		}
		return answer
	})
}

// Days are days of December 2026.
func TestLeanPricesFuelCoverage(t *testing.T) {
	type in struct {
		Samples []struct {
			Fuel       int    `json:"fuel"`
			Station    int    `json:"station"`
			Day        *int   `json:"day"`
			Identified bool   `json:"identified"`
			Verdict    string `json:"verdict"`
		} `json:"samples"`
	}
	type out struct {
		Samples       int64 `json:"samples"`
		Visits        int64 `json:"visits"`
		Conforming    int64 `json:"conforming"`
		Nonconforming int64 `json:"nonconforming"`
		Unresolved    int64 `json:"unresolved"`
		Oldest        *int  `json:"oldest"`
		Newest        *int  `json:"newest"`
	}
	fuels := []Fuel{FuelEthanol, FuelGasolineRegular, FuelDieselS10}
	day := func(text string) *int {
		if text == "" {
			return nil
		}
		at, err := time.Parse(time.DateOnly, text)
		if err != nil {
			t.Fatal(err)
		}
		number := at.Day()
		return &number
	}
	leancontract.Replay(t, "prices/fuel-coverage", func(c in) []out {
		var samples []SampleFacts
		for i, s := range c.Samples {
			facts := SampleFacts{StationID: leanPricesStation(s.Station), Fuel: fuels[s.Fuel], Judgment: SampleJudgment{Verdict: SampleVerdict(s.Verdict)}}
			if s.Identified {
				facts.SampleKey = "sample-" + strconv.Itoa(i)
			}
			if s.Day != nil {
				facts.ObservedOn = fmt.Sprintf("2026-12-%02d", *s.Day)
			}
			samples = append(samples, facts)
		}
		dimensions, answer := ProjectFuelDimensions(samples), []out{}
		for _, fuel := range fuels {
			d := dimensions[fuel]
			if d.Samples > 0 && (d.Fuel != fuel || d.Score != ScoreUnscored) {
				t.Errorf("%s: %+v", fuel, d)
			}
			answer = append(answer, out{
				Samples: d.Samples, Visits: d.Visits, Conforming: d.Conforming, Nonconforming: d.Nonconforming, Unresolved: d.Unresolved,
				Oldest: day(d.OldestObservedOn), Newest: day(d.NewestObservedOn),
			})
		}
		return answer
	})
}

func TestLeanPricesCommunitySignal(t *testing.T) {
	type in struct {
		Claims []struct {
			Account    int    `json:"account"`
			Status     string `json:"status"`
			Active     bool   `json:"active"`
			Superseded bool   `json:"superseded"`
		} `json:"claims"`
	}
	type out struct {
		Accounts int `json:"accounts"`
		Repeated int `json:"repeated"`
		Pending  int `json:"pending"`
		Excluded int `json:"excluded"`
	}
	leancontract.Replay(t, "prices/community-signal", func(c in) out {
		var claims []SignalClaim
		for _, one := range c.Claims {
			claims = append(claims, SignalClaim{
				Owner: leanPricesStation(one.Account), Status: one.Status, OwnerActive: one.Active, OfficialLinkSuperseded: one.Superseded,
			})
		}
		got := ReviewOnlySignal(claims)
		if got.Publication != "REVIEW_ONLY" || got.Independence != "UNPROVEN" {
			t.Errorf("a signal that says more than it knows: %+v", got)
		}
		return out{Accounts: got.ReviewedAccounts, Repeated: got.DuplicateAccountClaims, Pending: got.Pending, Excluded: got.Excluded}
	})
}

func TestLeanPricesReportReview(t *testing.T) {
	type in struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	type out struct {
		Status string `json:"status"`
		Erased bool   `json:"erased"`
	}
	leancontract.Replay(t, "prices/report-review", func(c in) *out {
		got, err := DecideReportReview(c.Action, c.Reason)
		if err != nil {
			return nil
		}
		return &out{Status: got.Status, Erased: got.ClearText}
	})
}
