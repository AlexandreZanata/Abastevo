//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/sourcereport"
	dbprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	syncer "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registrysync"
	profile "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// ibgeCountry is the answer of IBGE with every city of the country.
func ibgeCountry() string {
	var known map[string]municipalities.Entry
	if err := json.Unmarshal(municipalities.Raw(), &known); err != nil {
		panic(err)
	}
	var rows []string
	for _, code := range slices.Sorted(maps.Keys(known)) {
		rows = append(rows, fmt.Sprintf(`{"id":%s,"nome":%q,"microrregiao":{"mesorregiao":{"UF":{"sigla":%q}}}}`, code, known[code].Name, known[code].UF))
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// anpFile is the registry of 200 invented stations. cells changes the cells of one
// of them, and separator is what is between two.
func anpFile(separator string, cells func(i int, station map[string]string)) string {
	columns := []string{"CODIGOISIMP", "AUTORIZACAO", "DATAPUBLICACAO", "RAZAOSOCIAL", "CNPJ", "ENDERECO", "COMPLEMENTO", "BAIRRO", "CEP", "UF", "MUNICIPIO", "BANDEIRA", "DATAVINCULACAO"}
	if separator != ";" {
		slices.Reverse(columns)
	}
	lines := []string{strings.Join(columns, separator)}
	for i := range 200 {
		station := map[string]string{"CODIGOISIMP": fmt.Sprint(i), "AUTORIZACAO": "SP/1", "DATAPUBLICACAO": "01/03/2024", "RAZAOSOCIAL": fmt.Sprintf("POSTO %d", i), "CNPJ": syntheticCNPJ(i),
			"ENDERECO": fmt.Sprintf("RUA UM %d", i), "BAIRRO": "CENTRO", "CEP": "01000000", "UF": "SP", "MUNICIPIO": "EMBU", "BANDEIRA": "BRANCA", "DATAVINCULACAO": "10/03/2024"}
		if cells != nil {
			cells(i, station)
		}
		var line []string
		for _, column := range columns {
			line = append(line, station[column])
		}
		lines = append(lines, strings.Join(line, separator))
	}
	return strings.Join(lines, "\n") + "\n"
}

// Five days of the refresh with the real preparer and the real publication. Each
// one leaves its last word in the database.
func TestEveryDayOfTheRefreshLeavesItsWordInTheDatabase(t *testing.T) {
	preparer := os.Getenv("ANPFUEL_TEST_PREPARER_PATH")
	if preparer == "" {
		t.Fatal("ANPFUEL_TEST_PREPARER_PATH required for selected full pipeline")
	}
	pool, store, canon := freshRegistryDB(t)
	ctx := context.Background()
	ports := registry.PreparedPublicationPorts{Canonical: canon, Locality: canon.SetInitialLocality, EnsureProfile: profile.Store{Q: dbprofile.New(pool)}.EnsureUnclaimed}
	today, cities := "", ibgeCountry()
	var kept int64
	manifestOf := func(dir string) []byte {
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	counted := func(report registry.ReconReport, err error) error {
		kept = report.KeptCities
		if errors.Is(err, registry.ErrCityConflicts) {
			return syncer.Refusal{Reason: "city-conflicts"}
		}
		return err
	}
	r := syncer.Runner{
		Root: t.TempDir(), Now: time.Now,
		Client: &http.Client{Transport: syncTransport(func(req *http.Request) (*http.Response, error) {
			body, status := today, 200
			if req.URL.String() == syncer.IBGEURL {
				if body = cities; body == "" {
					status = 503
				}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})},
		Analyze: func(previous, current string) error {
			_, err := syncer.AnalyzeRegistryEdition(previous, current)
			return err
		},
		ValidatePrepared: syncer.ValidateRegistryAdmission,
		Prepare: func(ctx context.Context, dir string, s syncer.Snapshot) error {
			said, err := exec.CommandContext(ctx, preparer, filepath.Join(dir, "registry.csv"), filepath.Join(dir, "aliases.json"), filepath.Join(dir, "prepared"),
				syncer.ANPURL, "synthetic-only", s.RunID, s.FetchedAt).CombinedOutput()
			if err != nil {
				t.Logf("preparer: %s", said)
			}
			return err
		},
		Apply: func(ctx context.Context, dir string) error {
			manifest := manifestOf(dir)
			if _, err := registry.LoadPreparedBatch(ctx, pool, manifest, func(name string) (io.ReadCloser, error) { return os.Open(filepath.Join(dir, name)) }); err != nil {
				return err
			}
			return counted(registry.PublishPreparedRegistry(ctx, store, ports, manifest))
		},
		Verify: func(ctx context.Context, dir string) error {
			return counted(registry.VerifyPreparedPublication(ctx, store, manifestOf(dir)))
		},
		Record: func(ctx context.Context, v syncer.Verdict) {
			outcome := map[bool]string{false: "ok", true: "held"}[v.Held]
			if err := sourcereport.New(pool).SaveReport(ctx, sourcereport.SaveReportParams{Source: v.Source, Outcome: outcome, Reason: v.Reason, Edition: v.Edition}); err != nil {
				t.Error(err)
			}
		},
	}
	said := func(source string) string {
		t.Helper()
		var outcome, reason string
		if err := pool.QueryRow(ctx, "SELECT outcome, reason FROM source_reports WHERE source=$1", source).Scan(&outcome, &reason); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(outcome + " " + reason)
	}
	station := func(i int) (name, city string) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT s.display_name, s.municipality_code FROM directory_stations s JOIN directory_identifiers i ON i.station_id=s.id WHERE i.normalized_value=$1", syntheticCNPJ(i)).Scan(&name, &city); err != nil {
			t.Fatal(err)
		}
		return name, city
	}

	today = anpFile(";", nil)
	if err := r.Run(ctx); err != nil {
		t.Fatal("first day", err)
	}
	if _, city := station(7); city != "3515004" || said("anp-registry") != "ok" || said("ibge-cities") != "ok" {
		t.Fatalf("first day: the old name of Embu das Artes is %s, %s, %s", city, said("anp-registry"), said("ibge-cities"))
	}

	// Another form, one line that is no station, a city corrected here by hand, and
	// no answer of IBGE.
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET municipality_code='3509502' WHERE id=(SELECT station_id FROM directory_identifiers WHERE normalized_value=$1)", syntheticCNPJ(7)); err != nil {
		t.Fatal(err)
	}
	cities = ""
	good := anpFile(",", func(i int, station map[string]string) {
		if i == 9 {
			station["RAZAOSOCIAL"] = "POSTO NOVO"
		}
		if i == 8 {
			station["CNPJ"] = "SEM CNPJ"
		}
	})
	today = good
	if err := r.Run(ctx); err != nil {
		t.Fatal("second day", err)
	}
	name, _ := station(9)
	_, city := station(7)
	if name != "POSTO NOVO" || city != "3509502" || kept != 1 || said("anp-registry") != "ok" || said("ibge-cities") != "ok stored-list" {
		t.Fatalf("second day: %s, %s, %d, %s, %s", name, city, kept, said("anp-registry"), said("ibge-cities"))
	}

	// Every brand is gone: held before the load.
	today = anpFile(";", func(i int, station map[string]string) {
		station["BANDEIRA"], station["RAZAOSOCIAL"] = "", "POSTO VAZIO"
	})
	if err := r.Run(ctx); err == nil || said("anp-registry") != "held column-emptied" {
		t.Fatalf("third day: %v, %s", err, said("anp-registry"))
	}
	if name, _ := station(9); name != "POSTO NOVO" {
		t.Error("a held edition was published:", name)
	}

	// The good edition is back and has nothing new.
	today, cities, kept = good, ibgeCountry(), 0
	if err := r.Run(ctx); err != nil || kept != 1 || said("anp-registry") != "ok" || said("ibge-cities") != "ok" {
		t.Fatalf("fourth day: %v, %d, %s, %s", err, kept, said("anp-registry"), said("ibge-cities"))
	}

	// Too many cities corrected by hand: held by the database.
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET municipality_code='3509502' WHERE id IN (SELECT station_id FROM directory_identifiers WHERE normalized_value=ANY($1))", []string{syntheticCNPJ(10), syntheticCNPJ(11)}); err != nil {
		t.Fatal(err)
	}
	today = anpFile(";", func(i int, station map[string]string) {
		if i == 9 {
			station["RAZAOSOCIAL"] = "POSTO TARDIO"
		}
	})
	if err := r.Run(ctx); err == nil || said("anp-registry") != "held city-conflicts" {
		t.Fatalf("fifth day: %v, %s", err, said("anp-registry"))
	}
	if name, _ := station(9); name != "POSTO NOVO" {
		t.Error("a held edition was published:", name)
	}
}
