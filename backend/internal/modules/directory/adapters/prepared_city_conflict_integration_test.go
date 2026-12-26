//go:build integration

package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"

	dbprofile "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/stationprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	profile "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/adapters"
)

// syntheticCNPJ is an invented number with valid check digits.
func syntheticCNPJ(i int) string {
	digits := fmt.Sprintf("9%07d0001", i)
	for range 2 {
		sum, weight := 0, 2
		for at := len(digits) - 1; at >= 0; at-- {
			sum += int(digits[at]-'0') * weight
			if weight++; weight > 9 {
				weight = 2
			}
		}
		digit := 11 - sum%11
		if digit > 9 {
			digit = 0
		}
		digits += fmt.Sprint(digit)
	}
	return digits
}

// cityEdition is one prepared edition of n stations of São Paulo. name gives the
// name of each one, so that an edition can change a few of them.
func cityEdition(t *testing.T, run string, n int, name func(i int) string) ([]byte, registry.OpenPreparedStream) {
	t.Helper()
	var rows bytes.Buffer
	for i := range n {
		cnpj, street := syntheticCNPJ(i), "STREET OF "+name(i)
		sum := sha256.Sum256([]byte(cnpj + name(i)))
		line, err := json.Marshal(registry.BatchAssertion{
			SchemaVersion: registry.SchemaAssertionV2, Source: "registry-13col", SourceKey: cnpj, Checksum: hex.EncodeToString(sum[:]),
			BusinessNameNormalized: name(i), AddressRaw: street + " 100", AddressNormalized: map[string]string{"street": street, "number": "100"},
			MunicipalityIBGE: "3550308", UF: "SP", AuthState: "unknown", Eligibility: "pending", LocationQuality: "unknown",
		})
		if err != nil {
			t.Fatal(err)
		}
		rows.Write(append(line, '\n'))
	}
	streams := map[string][]byte{registry.PrepAssertionsFile: rows.Bytes(), registry.PrepCandidatesFile: nil, registry.PrepQuarantineFile: nil}
	source := sha256.Sum256(rows.Bytes())
	manifest := registry.BatchManifest{FormatVersion: registry.FormatBatch, RunID: run, ParserVersion: "station-prep-v0.3.1", PolicyVersion: "station-policy-v2",
		Inputs: []registry.BatchInput{{Key: "registry-13col", Reference: "synthetic-cities.csv", Edition: run, SHA256: hex.EncodeToString(source[:]), Rows: n}},
		Counts: map[string]registry.BatchCounts{"registry-13col": {Input: n, Accepted: n}}}
	manifest.Completeness.EOFValidated, manifest.Completeness.ExpectedManifest = true, true
	for _, stream := range []string{registry.PrepAssertionsFile, registry.PrepCandidatesFile, registry.PrepQuarantineFile} {
		sum := sha256.Sum256(streams[stream])
		manifest.Outputs = append(manifest.Outputs, registry.BatchOutput{Path: stream, SHA256: hex.EncodeToString(sum[:]), Bytes: uint64(len(streams[stream])), Rows: bytes.Count(streams[stream], []byte("\n"))})
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return raw, func(stream string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(streams[stream])), nil }
}

// B-BR-SYNC05: a city that somebody corrected by hand is kept and the rest of the
// edition is published, up to 1% of the stations.
func TestACorrectedCityIsKeptAndTheRestIsPublished(t *testing.T) {
	pool, store, canon := freshRegistryDB(t)
	ctx := context.Background()
	profiles := profile.Store{Q: dbprofile.New(pool)}
	ports := registry.PreparedPublicationPorts{Canonical: canon, Locality: canon.SetInitialLocality, EnsureProfile: profiles.EnsureUnclaimed}
	load := func(run string, name func(int) string) []byte {
		t.Helper()
		manifest, open := cityEdition(t, run, 1000, name)
		if _, err := registry.LoadPreparedBatch(ctx, pool, manifest, open); err != nil {
			t.Fatal(err)
		}
		return manifest
	}
	first := func(i int) string { return fmt.Sprintf("STATION %d", i) }
	changed := func(i int) string {
		if i < 20 {
			return fmt.Sprintf("CHANGED %d", i)
		}
		return first(i)
	}
	// correct moves these stations by hand to Campinas, or back.
	correct := func(from, to int, city string) {
		t.Helper()
		for i := from; i < to; i++ {
			tag, err := pool.Exec(ctx, `UPDATE directory_stations SET municipality_code=$2 WHERE id=(SELECT station_id FROM directory_identifiers WHERE normalized_value=$1)`, syntheticCNPJ(i), city)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatal(tag, err)
			}
		}
	}
	station := func(i int) (city, name, street string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT s.municipality_code, s.display_name, s.address->>'street' FROM directory_stations s JOIN directory_identifiers i ON i.station_id=s.id WHERE i.normalized_value=$1`,
			syntheticCNPJ(i)).Scan(&city, &name, &street); err != nil {
			t.Fatal(err)
		}
		return city, name, street
	}
	if report, err := registry.PublishPreparedRegistry(ctx, store, ports, load("11111111-5555-4333-8444-555555555555", first)); err != nil || report.Reconciled != 1000 || report.KeptCities != 0 {
		t.Fatalf("first edition: %+v %v", report, err)
	}

	correct(0, 1, "3509502")
	second := load("22222222-5555-4333-8444-555555555555", changed)
	report, err := registry.PublishPreparedRegistry(ctx, store, ports, second)
	if err != nil || report.Reconciled != 1000 || report.KeptCities != 1 {
		t.Fatalf("one city corrected by hand stops the edition: %+v %v", report, err)
	}
	if city, name, street := station(0); city != "3509502" || name != "STATION 0" || street != "STREET OF STATION 0" {
		t.Errorf("the address of another city came in: %s %s %s", city, name, street)
	}
	if city, name, _ := station(1); city != "3550308" || name != "CHANGED 1" {
		t.Errorf("the rest was not published: %s %s", city, name)
	}
	// A day without changes only verifies, and a repeated publication is the same.
	if report, err := registry.VerifyPreparedPublication(ctx, store, second); err != nil || report.KeptCities != 1 {
		t.Fatalf("unchanged day: %+v %v", report, err)
	}
	if report, err := registry.PublishPreparedRegistry(ctx, store, ports, second); err != nil || report.KeptCities != 1 {
		t.Fatalf("repeated: %+v %v", report, err)
	}

	// Neither does an operator who publishes the latest facts of every station again.
	for i, want := range []string{"STREET OF STATION 0", "STREET OF CHANGED 1"} {
		var id string
		if err := pool.QueryRow(ctx, "SELECT station_id::text FROM directory_identifiers WHERE normalized_value=$1", syntheticCNPJ(i)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if err := canon.ProjectLatestSourceFacts(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, name, street := station(i); street != want {
			t.Errorf("station %d got the facts of another city: %s, %s", i, name, street)
		}
	}

	// More than 1% is no longer a few corrections. Nothing of the edition enters.
	correct(1, 11, "3509502")
	third := load("33333333-5555-4333-8444-555555555555", first)
	if _, err := registry.PublishPreparedRegistry(ctx, store, ports, third); !errors.Is(err, registry.ErrCityConflicts) {
		t.Fatalf("eleven conflicts in a thousand: %v", err)
	}
	if _, name, _ := station(15); name != "CHANGED 15" {
		t.Errorf("a held edition published %s", name)
	}
	// Somebody corrects one of them, and the same edition enters.
	correct(10, 11, "3550308")
	if report, err := registry.PublishPreparedRegistry(ctx, store, ports, third); err != nil || report.KeptCities != 10 {
		t.Fatalf("ten conflicts in a thousand: %+v %v", report, err)
	}
	if _, name, _ := station(15); name != "STATION 15" {
		t.Errorf("the edition was not published: %s", name)
	}
	// The row that the city does not explain is still missing evidence.
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET facts_source_clock=facts_source_clock - interval '1 day' WHERE id=(SELECT station_id FROM directory_identifiers WHERE normalized_value=$1)", syntheticCNPJ(500)); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.VerifyPreparedPublication(ctx, store, third); err == nil {
		t.Error("a row that was not published is verified")
	}
}
