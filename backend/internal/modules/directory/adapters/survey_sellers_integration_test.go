//go:build integration

package adapters

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

func surveyWeek(n int) time.Time { return time.Date(2026, 1, 4+7*n, 0, 0, 0, 0, time.UTC) }

func describeOne(t *testing.T, repo *Repository, week int, cnpj, name, city, state string) {
	t.Helper()
	seller := application.SurveySeller{CNPJ: cnpj, LegalName: name, MunicipalityCode: city, State: state}
	if err := repo.DescribeSurveySellers(t.Context(), surveyWeek(week), []application.SurveySeller{seller}); err != nil {
		t.Fatal(err)
	}
}

func shownStation(t *testing.T, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(t.Context(), "SELECT concat_ws('|', display_name, municipality_code, state) FROM directory_stations WHERE id = $1::uuid", id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheRegistryWinsOverTheSurvey(t *testing.T) {
	pool, store, canon := freshRegistryDB(t)
	ctx := t.Context()
	const cnpj = "91000000000066"
	station, err := canon.Repo.ResolveCNPJ(ctx, cnpj, "Posto "+cnpj, nil)
	if err != nil {
		t.Fatal(err)
	}
	describeOne(t, canon.Repo, 1, cnpj, "GAS DA PESQUISA", "5103403", "MT")
	if got := shownStation(t, pool, station.ID); got != "GAS DA PESQUISA|5103403|MT" {
		t.Fatalf("survey = %q", got)
	}
	// The daily registry sync must not stop at a city that a survey wrote.
	if err := canon.SetInitialLocality(ctx, station.ID, "3550308", "SP"); err != nil {
		t.Fatalf("the registry was refused: %v", err)
	}
	_, facts := factVersion(t, pool, store, canon, 1, "[P25-TEST] Registry", registry.SourceCSV, true)
	if err := canon.ProjectSourceFacts(ctx, station.ID, facts); err != nil {
		t.Fatal(err)
	}
	describeOne(t, canon.Repo, 2, cnpj, "GAS DA PESQUISA", "5103403", "MT")
	if got := shownStation(t, pool, station.ID); got != "[P25-TEST] Registry|3550308|SP" {
		t.Errorf("after the registry = %q", got)
	}
}

func TestTheRegistryNamesAStationThatNobodyNamed(t *testing.T) {
	pool, store, canon := freshRegistryDB(t)
	station, err := canon.Repo.ResolveCNPJ(t.Context(), "91000000000066", "Posto 91000000000066", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, facts := factVersion(t, pool, store, canon, 1, "[P25-TEST] Registry", registry.SourceCSV, true)
	if err := canon.ProjectSourceFacts(t.Context(), station.ID, facts); err != nil {
		t.Fatal(err)
	}
	if got := shownStation(t, pool, station.ID); got != "[P25-TEST] Registry" {
		t.Errorf("name = %q", got)
	}
}

func TestTheSurveyKeepsWhatPeopleDecided(t *testing.T) {
	pool, _, canon := freshRegistryDB(t)
	ctx := t.Context()
	const corrected, curated = "91000000000066", "91000000000147"
	first, err := canon.Repo.ResolveCNPJ(ctx, corrected, "Posto "+corrected, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := canon.Repo.ResolveCNPJ(ctx, curated, "POSTO CURADO", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET municipality_code = '3509502', state = 'SP' WHERE id = $1::uuid", second.ID); err != nil {
		t.Fatal(err)
	}
	describeOne(t, canon.Repo, 1, corrected, "GAS DA PESQUISA", "5103403", "MT")
	id, _ := NewUUIDv4()
	account, _ := NewUUIDv4()
	correctionUID, _ := mustUUID(id)
	stationUID, _ := mustUUID(first.ID)
	accountUID, _ := mustUUID(account)
	if _, err := directory.New(pool).CreateCorrection(ctx, directory.CreateCorrectionParams{ID: correctionUID, StationID: stationUID, AccountID: accountUID,
		Field: "display_name", ProposedValue: []byte(`{"value":"GAS DA COMUNIDADE"}`), ClientSubmissionID: "survey-synthetic"}); err != nil {
		t.Fatal(err)
	}
	if n, err := (CorrectionStore{Pool: pool, Repo: canon.Repo}).Decide(ctx, id, "accepted", []string{}, "accepted", "synthetic evidence", "staff", "[P25-TEST] reviewer", []byte(`{}`)); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	describeOne(t, canon.Repo, 2, corrected, "GAS DA PESQUISA", "5107909", "MT")
	describeOne(t, canon.Repo, 2, curated, "GAS DA PESQUISA", "5107909", "MT")
	// The name is of the community, the city still of the survey.
	if got := shownStation(t, pool, first.ID); got != "GAS DA COMUNIDADE|5107909|MT" {
		t.Errorf("corrected = %q", got)
	}
	if got := shownStation(t, pool, second.ID); got != "POSTO CURADO|3509502|SP" {
		t.Errorf("curated = %q", got)
	}
}

// The weekly import and the price history may describe the same sellers at once.
func TestConcurrentSheetsEndWithTheNewest(t *testing.T) {
	repo := freshRepo(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cnpjs := []string{"91000000000066", "91000000000147", "11222333000181", "91000000000228"}
	for _, cnpj := range cnpjs {
		if _, err := repo.ResolveCNPJ(ctx, cnpj, "Posto "+cnpj, nil); err != nil {
			t.Fatal(err)
		}
	}
	cities := []string{"5103403", "5107909"}
	var wg sync.WaitGroup
	for week := range 16 {
		wg.Go(func() {
			sheet := make([]application.SurveySeller, 0, len(cnpjs))
			for _, cnpj := range cnpjs {
				sheet = append(sheet, application.SurveySeller{CNPJ: cnpj, LegalName: "GAS " + surveyWeek(week).Format("0102"), MunicipalityCode: cities[week%2], State: "MT"})
			}
			if week%2 == 0 {
				slices.Reverse(sheet)
			}
			if err := repo.DescribeSurveySellers(ctx, surveyWeek(week), sheet); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var newest int
	if err := repo.pool.QueryRow(ctx, "SELECT count(*) FROM directory_stations WHERE display_name = $1 AND municipality_code = '5107909' AND name_survey_start = $2 AND locality_survey_start = $2",
		"GAS "+surveyWeek(15).Format("0102"), surveyWeek(15)).Scan(&newest); err != nil || newest != len(cnpjs) {
		t.Errorf("%d of %d stations end with the newest sheet, %v", newest, len(cnpjs), err)
	}
}
