package domain

import (
	"fmt"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The number of a company stands for a full synthetic CNPJ. The first two are
// branches of one company.
var leanCNPJ = []string{"", "11222333000181", "11222333000262", "11444777000161"}

// The record writes the CNPJ as people do; the Directory keeps only its digits.
func leanWritten(company *int64) string {
	if company == nil {
		return "11.222.333/0001"
	}
	c := leanCNPJ[*company]
	return c[:2] + "." + c[2:5] + "." + c[5:8] + "/" + c[8:12] + "-" + c[12:]
}

func leanStation(number *int64) string {
	if number == nil {
		return ""
	}
	return fmt.Sprintf("station-%d", *number)
}

func TestLeanContractRecordCompany(t *testing.T) {
	type in struct {
		Company  *int64
		Dated    bool
		Evidence []struct {
			Company         int64
			Station         *int64
			Current, Active bool
		}
		OtherBranch bool `json:"other_branch"`
	}
	type out struct {
		Kind    string `json:"kind"`
		Station *int64 `json:"station"`
	}
	leancontract.Replay(t, "coins/record-company", func(c in) out {
		day := "2026-10-04"
		if !c.Dated {
			day = "2026-02-30"
		}
		var evidence []IdentityEvidence
		for _, e := range c.Evidence {
			evidence = append(evidence, IdentityEvidence{
				CNPJ: leanCNPJ[e.Company], StationID: leanStation(e.Station), Current: e.Current, StationActive: e.Active,
			})
		}
		record := SourceRecord{RecordKey: "record", CNPJ: leanWritten(c.Company), ObservedAt: day}
		d := ResolveCurrentIdentity(record, "2026-10-22", evidence, c.OtherBranch)
		answer := out{Kind: string(d.Kind)}
		// Only an active link publishes a record on the page of a station.
		if d.Link.Active != (d.Kind == ResolutionBound) || d.Link.Active == (d.Link.StationID == "") {
			t.Fatalf("link and decision differ: %+v", d)
		}
		if d.Link.Active {
			for n := range int64(4) {
				if leanStation(&n) == d.Link.StationID {
					answer.Station = &n
				}
			}
		}
		return answer
	})
}
