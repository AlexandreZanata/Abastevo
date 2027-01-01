package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/domain"
)

const testOfficialRevision = "df12742d-7361-4308-ad01-0167408e778a"

func TestDatasetReviewsAreExactAndCurrent(t *testing.T) {
	registry := domain.SourcePin{Source: domain.PublicRegistry, Digest: "sha256:" + strings.Repeat("a", 64), ReviewRevision: 3}
	prices := domain.SourcePin{Source: domain.OfficialPrices, Digest: "sha256:" + strings.Repeat("b", 64), ReviewRevision: 1}
	definition := domain.Definition{
		Key: "regional-prices", DisplayName: "Synthetic regional dataset", Revision: 1,
		MarketState: "MT", MinimumStations: 5, OfficialRevision: testOfficialRevision,
		Method: analytics.MetricsVersion, Snapshot: "sha256:" + strings.Repeat("c", 64),
		Registry: registry, Prices: prices,
	}
	review := func(pin domain.SourcePin) domain.Review {
		return domain.Review{Pin: pin, State: domain.Approved, LicenseRef: "synthetic-approved-license", Attribution: "Synthetic official dataset"}
	}
	reviews := []domain.Review{review(registry), review(prices)}
	if err := definition.CheckAdmission(reviews); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func([]domain.Review){
		func(r []domain.Review) { r[1].State = domain.RightsPending },
		func(r []domain.Review) { r[0].State = domain.Withdrawn },
		func(r []domain.Review) { r[0].Pin.ReviewRevision++ },
		func(r []domain.Review) { r[0].Pin.Digest = r[1].Pin.Digest },
		func(r []domain.Review) { r[0].Attribution = "" },
		func(r []domain.Review) { r[0] = r[1] },
	} {
		input := append([]domain.Review(nil), reviews...)
		change(input)
		if err := definition.CheckAdmission(input); !errors.Is(err, domain.ErrRightsPending) {
			t.Fatalf("unreviewed or mismatched source entered a commercial dataset: %v", err)
		}
	}
	unsafe := definition
	unsafe.MinimumStations = 1
	if err := unsafe.CheckAdmission(reviews); !errors.Is(err, domain.ErrInvalidDataset) {
		t.Fatalf("unreviewed small-cell threshold was accepted: %v", err)
	}
}

func briefCatalog() (domain.Definition, enterpriseexport.Manifest) {
	digest := func(seed string) string { return "sha256:" + strings.Repeat(seed, 64) }
	definition := domain.Definition{
		Key: "regional-prices", DisplayName: "Synthetic regional dataset", Revision: 1,
		MarketState: "MT", MinimumStations: 5, OfficialRevision: testOfficialRevision,
		Method: analytics.MetricsVersion, Snapshot: digest("1"),
		Registry: domain.SourcePin{Source: domain.PublicRegistry, Digest: digest("2"), ReviewRevision: 1},
		Prices:   domain.SourcePin{Source: domain.OfficialPrices, Digest: digest("3"), ReviewRevision: 1},
	}
	manifest := enterpriseexport.Manifest{
		SchemaVersion: enterpriseexport.SchemaVersion, ContentVersion: enterpriseexport.ContentVersion,
		PublicFieldPolicy: enterpriseexport.PublicFieldPolicy, ContentSHA256: definition.Snapshot,
		Sources: enterpriseexport.Sources{
			Directory: enterpriseexport.DirectoryPin{Source: string(domain.PublicRegistry), Kind: "directory"},
			Official:  []enterpriseexport.RevisionPin{{RevisionID: testOfficialRevision, SourceChecksum: definition.Prices.Digest}},
		},
		Files: []enterpriseexport.FileDigest{{Name: "stations.jsonl", SHA256: definition.Registry.Digest},
			{Name: "revisions.jsonl", SHA256: digest("4")}, {Name: "prices.jsonl", SHA256: digest("5")}},
	}
	return definition, manifest
}

func TestDatasetBindsOnlyOfficialExportInputs(t *testing.T) {
	definition, manifest := briefCatalog()
	if err := definition.MatchManifest(manifest); err != nil {
		t.Fatal(err)
	}
	mixed := manifest
	mixed.Sources.Forum = &enterpriseexport.ForumPin{Kind: enterpriseexport.ForumKind}
	if err := definition.MatchManifest(mixed); !errors.Is(err, domain.ErrSourceBinding) {
		t.Fatalf("mixed editorial source admitted: %v", err)
	}
	foreign := manifest
	foreign.ContentSHA256 = "sha256:" + strings.Repeat("6", 64)
	if err := definition.MatchManifest(foreign); !errors.Is(err, domain.ErrSourceBinding) {
		t.Fatalf("foreign snapshot admitted: %v", err)
	}
}

func TestRegionalBriefKeepsGapsAndRejectsMixedRevisions(t *testing.T) {
	d, m := briefCatalog()
	pin := &m.Sources.Official[0]
	pin.SurveyStart = "2026-01-01"
	pin.SurveyEnd = "2026-01-07"
	pin.PublishedAt = "2026-01-08T12:00:00Z"
	pin.SourceURL = "https://anp.example.invalid/revision"
	r := []domain.Review{{Pin: d.Registry, State: domain.Approved, LicenseRef: "synthetic", Attribution: "fixture"}, {Pin: d.Prices, State: domain.Approved, LicenseRef: "synthetic", Attribution: "fixture"}}
	snapshot := enterpriseexport.Snapshot{Revisions: []enterpriseexport.Revision{enterpriseexport.Revision(*pin)},
		Stations: []enterpriseexport.Station{
			{StationID: "a", State: "MT", MunicipalityCode: "5103403"},
			{StationID: "b", State: "MT"},
			{StationID: "c", State: "SP", MunicipalityCode: "3509502"},
			{StationID: "d", State: "MT", MunicipalityCode: "5100250", OperationStatus: "revoked"},
		},
		Prices: []enterpriseexport.Price{
			{StationID: "a", RevisionID: "previous", AmountMilliBRL: 5200, FuelProduct: "ETHANOL", Unit: "L", Currency: "BRL", CollectedOn: pin.SurveyEnd},
			{StationID: "b", RevisionID: d.OfficialRevision, AmountMilliBRL: 5300, FuelProduct: "ETHANOL", Unit: "L", Currency: "BRL", CollectedOn: pin.SurveyEnd},
		}}
	b, err := domain.BuildBrief(d, r, m, snapshot)
	if err != nil || len(b.Rows) != 2 || len(b.MunicipalitiesWithoutObservations) != 1 || b.MunicipalitiesWithoutObservations[0] != "5103403" || b.StationsWithoutMunicipality != 1 || b.NationalCoverage.SourceObservations != 1 {
		t.Fatalf("coverage: %+v %v", b, err)
	}
	snapshot.Revisions[0].SurveyEnd = "2026-01-06"
	if _, err = domain.BuildBrief(d, r, m, snapshot); !errors.Is(err, domain.ErrSourceBinding) {
		t.Fatal("changed period", err)
	}
}
