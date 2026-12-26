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

	"github.com/jackc/pgx/v5/pgxpool"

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

// refreshDays is the refresh with the real preparer and the real publication, on a
// database of its own. A test gives what ANP and IBGE answer on each day.
type refreshDays struct {
	t      *testing.T
	pool   *pgxpool.Pool
	runner syncer.Runner
	// today is the file of ANP, and cities the answer of IBGE, "" for none.
	today, cities string
	kept          int64
}

func newRefreshDays(t *testing.T) *refreshDays {
	t.Helper()
	preparer := os.Getenv("ANPFUEL_TEST_PREPARER_PATH")
	if preparer == "" {
		t.Fatal("ANPFUEL_TEST_PREPARER_PATH required for selected full pipeline")
	}
	pool, store, canon := freshRegistryDB(t)
	days := &refreshDays{t: t, pool: pool, cities: ibgeCountry()}
	ports := registry.PreparedPublicationPorts{Canonical: canon, Locality: canon.SetInitialLocality, EnsureProfile: profile.Store{Q: dbprofile.New(pool)}.EnsureUnclaimed}
	manifestOf := func(dir string) []byte {
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	counted := func(report registry.ReconReport, err error) error {
		days.kept = report.KeptCities
		if errors.Is(err, registry.ErrCityConflicts) {
			return syncer.Refusal{Reason: "city-conflicts"}
		}
		if errors.Is(err, registry.ErrUnpublished) {
			return syncer.ErrUnpublished
		}
		return err
	}
	days.runner = syncer.Runner{
		Root: t.TempDir(), Now: time.Now,
		Client: &http.Client{Transport: syncTransport(func(req *http.Request) (*http.Response, error) {
			body, status := days.today, 200
			if req.URL.String() == syncer.IBGEURL {
				if body = days.cities; body == "" {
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
	return days
}

// run is one day.
func (d *refreshDays) run() error { return d.runner.Run(d.t.Context()) }

// said is the last word about a source.
func (d *refreshDays) said(source string) string {
	d.t.Helper()
	var outcome, reason string
	if err := d.pool.QueryRow(d.t.Context(), "SELECT outcome, reason FROM source_reports WHERE source=$1", source).Scan(&outcome, &reason); err != nil {
		d.t.Fatal(err)
	}
	return strings.TrimSpace(outcome + " " + reason)
}

// station is what people see of an invented station.
func (d *refreshDays) station(i int) (name, city string) {
	d.t.Helper()
	if err := d.pool.QueryRow(d.t.Context(), "SELECT s.display_name, s.municipality_code FROM directory_stations s JOIN directory_identifiers i ON i.station_id=s.id WHERE i.normalized_value=$1", syntheticCNPJ(i)).Scan(&name, &city); err != nil {
		d.t.Fatal(err)
	}
	return name, city
}

// correct moves stations by hand to another city.
func (d *refreshDays) correct(city string, stations ...int) {
	d.t.Helper()
	var numbers []string
	for _, i := range stations {
		numbers = append(numbers, syntheticCNPJ(i))
	}
	tag, err := d.pool.Exec(d.t.Context(), "UPDATE directory_stations SET municipality_code=$2 WHERE id IN (SELECT station_id FROM directory_identifiers WHERE normalized_value=ANY($1))", numbers, city)
	if err != nil || tag.RowsAffected() != int64(len(stations)) {
		d.t.Fatal(tag, err)
	}
}

// Five days of the refresh with the real preparer and the real publication. Each
// one leaves its last word in the database.
func TestEveryDayOfTheRefreshLeavesItsWordInTheDatabase(t *testing.T) {
	days := newRefreshDays(t)
	days.today = anpFile(";", nil)
	if err := days.run(); err != nil {
		t.Fatal("first day", err)
	}
	if _, city := days.station(7); city != "3515004" || days.said("anp-registry") != "ok" || days.said("ibge-cities") != "ok" {
		t.Fatalf("first day: the old name of Embu das Artes is %s, %s, %s", city, days.said("anp-registry"), days.said("ibge-cities"))
	}

	// Another form, one line that is no station, a city corrected here by hand, and
	// no answer of IBGE.
	days.correct("3509502", 7)
	days.cities = ""
	good := anpFile(",", func(i int, station map[string]string) {
		if i == 9 {
			station["RAZAOSOCIAL"] = "POSTO NOVO"
		}
		if i == 8 {
			station["CNPJ"] = "SEM CNPJ"
		}
	})
	days.today = good
	if err := days.run(); err != nil {
		t.Fatal("second day", err)
	}
	name, _ := days.station(9)
	_, city := days.station(7)
	if name != "POSTO NOVO" || city != "3509502" || days.kept != 1 || days.said("anp-registry") != "ok" || days.said("ibge-cities") != "ok stored-list" {
		t.Fatalf("second day: %s, %s, %d, %s, %s", name, city, days.kept, days.said("anp-registry"), days.said("ibge-cities"))
	}

	// Every brand is gone: held before the load.
	days.today = anpFile(";", func(i int, station map[string]string) {
		station["BANDEIRA"], station["RAZAOSOCIAL"] = "", "POSTO VAZIO"
	})
	if err := days.run(); err == nil || days.said("anp-registry") != "held column-emptied" {
		t.Fatalf("third day: %v, %s", err, days.said("anp-registry"))
	}
	if name, _ := days.station(9); name != "POSTO NOVO" {
		t.Error("a held edition was published:", name)
	}

	// The good edition is back and has nothing new.
	days.today, days.cities, days.kept = good, ibgeCountry(), 0
	if err := days.run(); err != nil || days.kept != 1 || days.said("anp-registry") != "ok" || days.said("ibge-cities") != "ok" {
		t.Fatalf("fourth day: %v, %d, %s, %s", err, days.kept, days.said("anp-registry"), days.said("ibge-cities"))
	}

	// Too many cities corrected by hand: held by the database.
	days.correct("3509502", 10, 11)
	days.today = anpFile(";", func(i int, station map[string]string) {
		if i == 9 {
			station["RAZAOSOCIAL"] = "POSTO TARDIO"
		}
	})
	if err := days.run(); err == nil || days.said("anp-registry") != "held city-conflicts" {
		t.Fatalf("fifth day: %v, %s", err, days.said("anp-registry"))
	}
	if name, _ := days.station(9); name != "POSTO NOVO" {
		t.Error("a held edition was published:", name)
	}
}

// A station may have an older line beside its newest one, and each edition may bring
// another newest one, or none.
func TestAStationFollowsTheNewestOfItsLines(t *testing.T) {
	days := newRefreshDays(t)
	file := anpFile(";", nil)
	line := func(date, name string) string {
		return strings.NewReplacer("01/03/2024", date, "POSTO 5;", name+";").Replace(strings.Split(file, "\n")[6]) + "\n"
	}
	for i, day := range []struct{ more, name string }{
		{"", "POSTO 5"},
		{line("01/05/2024", "POSTO DE MAIO"), "POSTO DE MAIO"},
		{line("01/07/2024", "POSTO DE JULHO"), "POSTO DE JULHO"},
		{line("01/05/2024", "POSTO DE MAIO") + line("01/09/2024", "POSTO DE SETEMBRO"), "POSTO DE SETEMBRO"},
		{line("01/07/2024", "POSTO DE JULHO"), "POSTO DE JULHO"},
		{"", "POSTO 5"},
	} {
		days.today = file + day.more
		if err := days.run(); err != nil {
			t.Fatalf("day %d: %v", i+1, err)
		}
		if name, _ := days.station(5); name != day.name || days.said("anp-registry") != "ok" {
			t.Errorf("day %d: the station is %s, want %s (%s)", i+1, name, day.name, days.said("anp-registry"))
		}
	}
}

// An edition that the database refuses says nothing about the lines of the last good
// one, although it was loaded.
func TestARefusedEditionLeavesTheLinesOfTheGoodOne(t *testing.T) {
	days := newRefreshDays(t)
	file := anpFile(";", nil)
	good := file + strings.NewReplacer("01/03/2024", "01/05/2024", "POSTO 5;", "POSTO DE MAIO;").Replace(strings.Split(file, "\n")[6]) + "\n"
	days.today = good
	if err := days.run(); err != nil {
		t.Fatal(err)
	}
	var older, newer string
	if err := days.pool.QueryRow(t.Context(), "SELECT min(checksum) FILTER (WHERE display_name='POSTO 5'), min(checksum) FILTER (WHERE display_name='POSTO DE MAIO') FROM registry_assertions WHERE source_key=$1", syntheticCNPJ(5)).Scan(&older, &newer); err != nil {
		t.Fatal(err)
	}
	if older <= newer {
		t.Fatal("this test needs an older line with the greater checksum: give the newer one another name")
	}
	days.correct("3509502", 10, 11, 12)
	days.today = file
	if err := days.run(); err == nil || days.said("anp-registry") != "held city-conflicts" {
		t.Fatal(err, days.said("anp-registry"))
	}
	days.correct("3515004", 10, 11, 12)
	days.today = good
	if err := days.run(); err != nil || days.said("anp-registry") != "ok" {
		t.Fatal(err, days.said("anp-registry"))
	}
	if name, _ := days.station(5); name != "POSTO DE MAIO" {
		t.Error("the refused edition changed the station:", name)
	}
}

// Only the preparer reads the dates. When no line has a known one, the edition is
// refused like any other, and the next one enters.
func TestAnEditionWithoutOneUsefulLineGivesWay(t *testing.T) {
	days := newRefreshDays(t)
	days.today = anpFile(";", nil)
	if err := days.run(); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"DATAPUBLICACAO", "DATAVINCULACAO"} {
		days.today = anpFile(";", func(_ int, station map[string]string) { station[column] += " 00:00:00" })
		if err := days.run(); err == nil || days.said("anp-registry") != "held quarantine-share" {
			t.Errorf("%s: %v, %s", column, err, days.said("anp-registry"))
		}
		days.today = anpFile(";", func(i int, station map[string]string) {
			if i == 9 {
				station["RAZAOSOCIAL"] = "POSTO DEPOIS DE " + column
			}
		})
		if err := days.run(); err != nil {
			t.Errorf("the edition after %s: %v", column, err)
		}
		if name, _ := days.station(9); name != "POSTO DEPOIS DE "+column {
			t.Errorf("the edition after %s left %s", column, name)
		}
	}
}

// A person who accepts the city of ANP writes it in the station. The rest of its
// facts comes on the next day, also when ANP has nothing new.
func TestACityAcceptedByHandBringsTheRestOfTheStation(t *testing.T) {
	days := newRefreshDays(t)
	days.today = anpFile(";", nil)
	if err := days.run(); err != nil {
		t.Fatal(err)
	}
	days.correct("3509502", 7)
	days.today = anpFile(";", func(i int, station map[string]string) {
		if i == 7 {
			station["RAZAOSOCIAL"] = "POSTO SETE"
		}
	})
	if err := days.run(); err != nil || days.kept != 1 {
		t.Fatal(err, days.kept)
	}
	if name, city := days.station(7); name != "POSTO 7" || city != "3509502" {
		t.Fatalf("the station did not wait: %s, %s", name, city)
	}
	days.correct("3515004", 7)
	for day := range 2 {
		if err := days.run(); err != nil || days.kept != 0 || days.said("anp-registry") != "ok" {
			t.Fatalf("day %d after the decision: %v, %d, %s", day+1, err, days.kept, days.said("anp-registry"))
		}
		if name, city := days.station(7); name != "POSTO SETE" || city != "3515004" {
			t.Errorf("day %d after the decision: %s, %s", day+1, name, city)
		}
	}
}

// A quote that is never closed joins two stations in one line, and a database takes
// no zero byte. Such a line waits, and no other one does.
func TestABadlyWrittenCellTouchesNoOtherStation(t *testing.T) {
	days := newRefreshDays(t)
	file := func(name string, streets map[int]string) string {
		return anpFile(";", func(i int, station map[string]string) {
			if i == 9 {
				station["RAZAOSOCIAL"] = name
			}
			if i > 90 {
				station["MUNICIPIO"] = "SAO PAULO"
			}
			if street := streets[i]; street != "" {
				station["ENDERECO"] = street
			}
		})
	}
	days.today = file("POSTO 9", nil)
	if err := days.run(); err != nil {
		t.Fatal(err)
	}
	for name, streets := range map[string]map[int]string{
		"POSTO DAS ASPAS": {90: `"RUA UM 90`, 91: `RUA UM 91"`},
		"POSTO DO ZERO":   {90: "RUA\x00UM 90"},
		"POSTO DA VILA":   {90: `"VILA" UM 90`},
	} {
		days.today = file(name, streets)
		if err := days.run(); err != nil || days.said("anp-registry") != "ok" {
			t.Errorf("%s: %v, %s", name, err, days.said("anp-registry"))
		}
		if other, _ := days.station(9); other != name {
			t.Errorf("%s: another station still is %s", name, other)
		}
		if _, city := days.station(90); city != "3515004" {
			t.Errorf("%s: the station went to the city of the next line, %s", name, city)
		}
	}
}
