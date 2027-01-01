package mapcontract

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

const instant = "2026-10-18T12:00:00Z"

func leanUUID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// leanAssertion is a sound assertion without a point and without a price. Each
// model changes the part that it decides.
func leanAssertion(id int) Assertion {
	return Assertion{
		ID: leanUUID(id), Source: "ANP", Kind: "FUEL_STATION", Name: "Station", Location: Location{Quality: "unknown"},
		Identities: Identities{StationUUID: ptr(leanUUID(1))}, Services: []string{"FUEL"}, Prices: []Price{},
		Clocks: Clocks{ObservedAt: instant, PublishedAt: instant, FetchedAt: instant},
		Rights: Rights{Source: "ANP", License: "ADMITTED", Attribution: "synthetic", SourceSHA256: strings.Repeat("a", 64)},
	}
}

func leanAccepts(t *testing.T, assertions ...Assertion) bool {
	t.Helper()
	raw, err := json.Marshal(AssertionCorpus{
		Format: AssertionFormat, Version: Version, Generation: "g", Assertions: assertions,
	})
	if err != nil {
		t.Fatal(err)
	}
	corpus, err := ParseAssertions(raw)
	if err != nil && corpus != nil {
		t.Fatal("a refused generation came with a part of it")
	}
	return err == nil
}

func ptr[T any](v T) *T { return &v }

func degrees(v *int) *string {
	if v == nil {
		return nil
	}
	return ptr(strconv.Itoa(*v))
}

// Contract: contracts/lean/Abastevo/Rules/MapsPublication.lean.
func TestLeanMapsLocation(t *testing.T) {
	type input struct {
		Quality                            string
		Lat, Lon, EntranceLat, EntranceLon *int
		Spot                               *string
		Pin, Entrance                      bool
	}
	leancontract.Replay(t, "maps/location", func(in input) bool {
		a := leanAssertion(1)
		a.Location = Location{
			LatitudeDeg: degrees(in.Lat), LongitudeDeg: degrees(in.Lon), Quality: in.Quality, DisplayPoint: in.Spot,
			EntranceLatitudeDeg: degrees(in.EntranceLat), EntranceLongitudeDeg: degrees(in.EntranceLon),
		}
		a.Capabilities = Capabilities{PinEligible: in.Pin, EntranceKnown: in.Entrance}
		return leanAccepts(t, a)
	})
}

func TestLeanMapsPrices(t *testing.T) {
	type price struct {
		Source, Product, Unit string
		Station               int
		Amount                int64
		First, Last           *int
	}
	type input struct {
		Source  string
		Station *int
		Known   bool
		Prices  []price
	}
	day := func(n *int) *string {
		if n == nil {
			return nil
		}
		return ptr(fmt.Sprintf("2026-10-%02d", *n))
	}
	leancontract.Replay(t, "maps/prices", func(in input) bool {
		a := leanAssertion(1)
		a.Source, a.Rights.Source, a.Identities.StationUUID = in.Source, in.Source, nil
		if in.Station != nil {
			a.Identities.StationUUID = ptr(leanUUID(*in.Station))
		}
		for _, p := range in.Prices {
			a.Prices = append(a.Prices, Price{
				Source: p.Source, StationUUID: leanUUID(p.Station), Product: p.Product, Unit: p.Unit, AmountMilliBRL: p.Amount,
				ObservedAt: "2026-10-05", PeriodStart: day(p.First), PeriodEnd: day(p.Last),
			})
		}
		a.Capabilities.PriceKnown = in.Known
		return leanAccepts(t, a)
	})
}

func TestLeanMapsPublication(t *testing.T) {
	type item struct {
		ID, Attribution                                             int
		Source, RightsSource, License, Observed, Published, Fetched string
		Hash, Live                                                  bool
	}
	type input struct{ Items []item }
	leancontract.Replay(t, "maps/publication", func(in input) bool {
		assertions := []Assertion{}
		for _, i := range in.Items {
			a := leanAssertion(i.ID)
			a.Source, a.Capabilities.LiveStatus = i.Source, i.Live
			a.Clocks = Clocks{ObservedAt: i.Observed, PublishedAt: i.Published, FetchedAt: i.Fetched}
			a.Rights.Source, a.Rights.License = i.RightsSource, i.License
			a.Rights.Attribution = strings.Repeat("a", i.Attribution)
			if !i.Hash {
				a.Rights.SourceSHA256 = ""
			}
			assertions = append(assertions, a)
		}
		return leanAccepts(t, assertions...)
	})
}

func TestLeanMapsPackagePath(t *testing.T) {
	leancontract.Replay(t, "maps/package-path", func(in struct{ Path string }) bool { return ValidPackagePath(in.Path) })
}

func TestLeanMapsManifest(t *testing.T) {
	type file struct {
		ID, Path string
		Bytes    int64
	}
	type input struct {
		Files                               []file
		Needs                               []string
		Commercial, Offline, Redistribution bool
	}
	leancontract.Replay(t, "maps/manifest", func(in input) bool {
		m := NativeManifest{
			Format: ManifestFormat, Version: Version, Generation: "g", Dependencies: in.Needs, GeneratedAt: instant,
			Engine: Engine{Name: "comaps", UpstreamSHA: strings.Repeat("a", 40),
				GeneratorSHA: strings.Repeat("b", 40), FormatVersion: "1"},
			Region: Region{ID: "r", Name: "Region", Overview: "o",
				BBox: BBox{MinLonDeg: -1, MinLatDeg: -1, MaxLonDeg: 1, MaxLatDeg: 1}},
			Sources: []Source{{ID: "s", License: "ODbL-1.0", Attribution: "synthetic", SHA256: strings.Repeat("c", 64)}},
			Rights: ManifestRights{License: "ODbL-1.0", Attribution: "synthetic", Commercial: in.Commercial,
				Offline: in.Offline, Redistribution: in.Redistribution},
		}
		for _, f := range in.Files {
			m.Packages = append(m.Packages, Package{ID: f.ID, Role: "REGION", Path: f.Path, Bytes: f.Bytes,
				SHA256: strings.Repeat("d", 64)})
		}
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParseNativeManifest(raw)
		return err == nil
	})
}
