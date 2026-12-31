package mapdata

import (
	"bufio"
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Contract: contracts/lean/Abastevo/Rules/MapsPublication.lean. The answer is
// the keys of each line, so a price or a company number would be seen.
func TestLeanMapsPhonePins(t *testing.T) {
	type record struct {
		Station, Directory, Fuel, Lat, Lon bool
		Quality                            string
	}
	type input struct{ Records []record }
	pick := func(yes bool, a, b string) string {
		if yes {
			return a
		}
		return b
	}
	leancontract.Replay(t, "maps/phone-pins", func(in input) [][]string {
		uf := staticOverlayUF{Generation: "g", UF: "PR"}
		for _, r := range in.Records {
			uf.Assertions = append(uf.Assertions, StaticOverlayAssertion{
				MunicipalityCode: "4106902", StationID: pick(r.Station, "station", ""), Name: "Station", CNPJ: "00000000000000",
				Source: pick(r.Directory, "DIRECTORY", "OSM"), Kind: pick(r.Fuel, "FUEL_STATION", "CHARGING_SITE"),
				Quality: r.Quality, LatitudeDeg: pick(r.Lat, "-25.1", ""), LongitudeDeg: pick(r.Lon, "-49.1", ""),
				Prices: []StaticOverlayPrice{{Source: "ANP", AmountMilliBRL: 5890}},
			})
		}
		raw, count, err := writeMobilePins(uf, time.Unix(0, 0))
		if err != nil {
			t.Fatal(err)
		}
		lines := [][]string{}
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		for header := true; scanner.Scan(); header = false {
			if header {
				continue
			}
			var line map[string]any
			if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
				t.Fatal(err)
			}
			keys := []string{}
			for key := range line {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			lines = append(lines, keys)
		}
		if scanner.Err() != nil || count != len(lines) {
			t.Fatalf("%d pins counted, %d written, %v", count, len(lines), scanner.Err())
		}
		return lines
	})
}
