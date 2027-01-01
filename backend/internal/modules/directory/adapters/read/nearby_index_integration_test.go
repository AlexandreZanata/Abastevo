//go:build integration

package read

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// seedDirectory fills the directory with what a nearby answer may meet: dense
// cities, more stations on one spot than a page holds, every optional field
// missing, every status, text that JSON escapes, names with a CPF, retired
// identifiers, official runs of every state, stations beside the date line and
// the poles, and stations without a position.
func seedDirectory(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for _, statement := range []string{`
		INSERT INTO directory_stations (id, display_name, legal_name, address_source, address, municipality_code, state, status, current_quality, current_point)
		SELECT gen_random_uuid(),
			CASE WHEN n % 17 = 0 THEN 'JOAO SILVA 12345678909' WHEN n % 13 = 0 THEN 'Posto "A&B" <' || n || '>' ELSE 'Posto São ' || n END,
			CASE WHEN n % 5 = 0 THEN NULL WHEN n % 19 = 0 THEN '123.456.789-09' ELSE 'Razão ' || n || E'\u2028' END,
			CASE WHEN n % 3 = 0 THEN 'rfb' END,
			CASE n % 4 WHEN 0 THEN '{}'::jsonb WHEN 1 THEN jsonb_build_object('raw', 'Rua ' || n, 'uf', 'SP', 'number', n, 'nested', jsonb_build_object('b', 1.50, 'a', NULL)) ELSE jsonb_build_object('street', 'R. "X" & Y', 'number', n::text) END,
			CASE WHEN n % 7 <> 0 THEN '3550308' END, CASE WHEN n % 11 <> 0 THEN 'SP' END, CASE WHEN n % 23 = 0 THEN 'inactive' WHEN n % 29 = 0 THEN 'suspended' WHEN n % 31 = 0 THEN 'revoked' ELSE 'active' END,
			CASE WHEN n % 2 = 0 THEN 'reviewed' ELSE 'address-point' END,
			CASE WHEN n > 2400 THEN NULL
				WHEN n > 2370 THEN ST_SetSRID(ST_MakePoint(CASE WHEN n % 2 = 0 THEN 179.95 ELSE -179.95 END + (n % 9) * 0.004, (n % 5) * 0.01), 4326)::geography
				WHEN n > 2340 THEN ST_SetSRID(ST_MakePoint(n * 37 % 360 - 180, (89.95 + (n % 5) * 0.01) * (CASE WHEN n % 2 = 0 THEN 1 ELSE -1 END)), 4326)::geography
				WHEN n > 2200 THEN ST_SetSRID(ST_MakePoint(-46.6333333333333, -23.5500000000001), 4326)::geography
				ELSE ST_SetSRID(ST_MakePoint((ARRAY[-46.63,-49.27,-60.02])[1 + n % 3] + ((n * 7919) % 401 - 200) / 1700.0, (ARRAY[-23.55,-16.68,2.82])[1 + n % 3] + ((n * 104729) % 397 - 198) / 1700.0), 4326)::geography
			END
		FROM generate_series(1, 2600) AS n`, `
		WITH revision AS (
			INSERT INTO directory_location_revisions (id, station_id, point, quality, provider, source_reference)
			SELECT gen_random_uuid(), id, COALESCE(current_point, 'SRID=4326;POINT(0 0)'), current_quality, 'synthetic', 'test'
			FROM directory_stations WHERE get_byte(uuid_send(id), 2) % 3 <> 0
			RETURNING id, station_id)
		UPDATE directory_stations AS s SET current_revision_id = revision.id FROM revision WHERE s.id = revision.station_id`, `
		INSERT INTO directory_identifiers (id, station_id, kind, normalized_value, valid_to)
		SELECT gen_random_uuid(), id, 'CNPJ', (11222333000000 + row_number() OVER (ORDER BY id))::text, CASE WHEN get_byte(uuid_send(id), 0) % 9 = 0 THEN now() END
		FROM directory_stations WHERE get_byte(uuid_send(id), 1) % 6 <> 0`, `
		INSERT INTO registry_source_runs (id, source, snapshot_identity, checksum, parser_version, state, finished_at)
		VALUES ('00000000-0000-4000-8000-000000000001', 'registry-csv', 'a', 'x', '1', 'complete', '2026-01-02 03:04:05.123456+00'),
			('00000000-0000-4000-8000-000000000002', 'registry-api', 'b', 'x', '1', 'complete', '2026-02-02 00:00:00+00'),
			('00000000-0000-4000-8000-000000000003', 'registry-api', 'c', 'x', '1', 'running', NULL),
			('00000000-0000-4000-8000-000000000004', 'station-prep', 'd', 'x', '1', 'complete', '2026-03-02 00:00:00+00')`, `
		INSERT INTO registry_assertions (id, run_id, source, source_key, checksum, display_name, source_display_name, municipality_code, state)
		SELECT gen_random_uuid(), r.id, r.source, i.normalized_value, r.id::text, 'Oficial ' || r.snapshot_identity,
			CASE WHEN get_byte(uuid_send(i.id), 0) % 2 = 0 THEN 'MARIA 98765432100' END, CASE WHEN get_byte(uuid_send(i.id), 0) % 3 = 0 THEN '3550308' END, 'SP'
		FROM registry_source_runs AS r JOIN directory_identifiers AS i ON get_byte(uuid_send(i.id), 1) % 4 < get_byte(uuid_send(r.id), 15)`,
		`ANALYZE`,
	} {
		if _, err := pool.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
}

func readyIndex(t *testing.T, pool *pgxpool.Pool) *NearbyIndex {
	t.Helper()
	index := NewNearbyIndex(pool)
	if err := index.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return index
}

// The index is a second way to the same answer, so it must give the bytes the
// database path gives: every field, distance, order and page.
func TestNearbyIndexGivesTheBytesOfTheDatabase(t *testing.T) {
	pool := freshPool(t)
	seedDirectory(t, pool)
	index, reader := readyIndex(t, pool), NewReader(pool)
	rng := rand.New(rand.NewPCG(11, 13))
	centres := [][2]float64{{-23.55, -46.63}, {-16.68, -49.27}, {2.82, -60.02}, {0.02, 179.99}, {0.01, -179.98}, {89.97, 10}, {-89.96, -120}, {-10, -30}}
	stations, pages, empty, tied := 0, 0, 0, 0
	for i := range 240 {
		centre := centres[i%len(centres)]
		lat, lon := centre[0]+rng.Float64()*0.24-0.12, centre[1]+rng.Float64()*0.24-0.12
		switch {
		case i < len(centres):
			lat, lon = centre[0], centre[1]
		case i%10 == 1:
			lat, lon = -23.5500000000001, -46.6333333333333 // on the crowded spot
		}
		lat, lon = max(-90, min(90, lat)), max(-180, min(180, lon))
		radius := []int{100, 700, 3000, 9000, 15000}[rng.IntN(5)]
		limit := []int{1, 5, 20, 60, 100}[rng.IntN(5)]
		for key := ""; ; {
			filter, err := application.ValidateNearby(lat, lon, radius, limit, key)
			if err != nil {
				t.Fatal(err)
			}
			want, wantNext, err := reader.Nearby(t.Context(), filter)
			if err != nil {
				t.Fatal(err)
			}
			wantBytes, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			got, gotNext, ok := index.NearbyPage(filter)
			if !ok {
				t.Fatal("a fresh index did not answer")
			}
			if !bytes.Equal(got, wantBytes) || gotNext != wantNext {
				t.Fatalf("position %d radius %d limit %d after %q\ndatabase %s next %q\nindex    %s next %q", i, radius, limit, key, wantBytes, wantNext, got, gotNext)
			}
			if cap(got) > len(got)+len(want)*40+8 {
				t.Fatalf("a page of %d bytes holds %d", len(got), cap(got))
			}
			for n := 1; n < len(want); n++ {
				if want[n].DistanceM == want[n-1].DistanceM {
					tied++
				}
			}
			stations, pages = stations+len(want), pages+1
			if len(want) == 0 {
				empty++
			}
			if wantNext == "" {
				break
			}
			key = wantNext
		}
	}
	t.Logf("%d pages, %d stations, %d ties, %d empty pages", pages, stations, tied, empty)
	if pages < 1000 || tied < 1000 || empty < 10 {
		t.Fatal("the comparison did not reach the cases it is for")
	}
}

// Whatever changes an answer changes the version, and nothing else loads the
// directory again.
func TestNearbyIndexFollowsTheDirectory(t *testing.T) {
	pool := freshPool(t)
	seedDirectory(t, pool)
	index := readyIndex(t, pool)
	filter, err := application.ValidateNearby(-23.55, -46.63, 15000, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	first := func() string {
		t.Helper()
		items, _, ok := index.NearbyPage(filter)
		if !ok {
			t.Fatal("the index did not answer")
		}
		return string(items)
	}
	grid := index.snapshot.Load().stations
	if err := index.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if index.snapshot.Load().stations != grid {
		t.Fatal("an unchanged directory was loaded again")
	}
	const id = "00000000-0000-4000-8000-0000000000aa"
	for _, step := range []struct{ change, want string }{
		{`INSERT INTO directory_stations (id, display_name, current_quality, current_point) VALUES ('` + id + `', 'Novo', 'reviewed', ST_SetSRID(ST_MakePoint(-46.63, -23.55), 4326)::geography)`, `"display_name":"Novo"`},
		{`UPDATE directory_stations SET display_name = 'Renomeado' WHERE id = '` + id + `'`, `"display_name":"Renomeado"`},
		{`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value) VALUES (gen_random_uuid(), '` + id + `', 'CNPJ', '99999999000191')`, `"cnpj_normalized":"99999999000191"`},
		{`INSERT INTO registry_assertions (id, run_id, source, source_key, checksum, display_name) VALUES (gen_random_uuid(), '00000000-0000-4000-8000-000000000003', 'registry-api', '99999999000191', 'z', 'Fonte oficial')`, `"official":null`},
		{`UPDATE registry_source_runs SET state = 'complete', finished_at = now() WHERE id = '00000000-0000-4000-8000-000000000003'`, `"display_name":"Fonte oficial"`},
		{`UPDATE directory_identifiers SET valid_to = now() WHERE normalized_value = '99999999000191'`, `"cnpj_normalized":null`},
		{`UPDATE directory_stations SET current_point = ST_SetSRID(ST_MakePoint(-46.63, -23.56), 4326)::geography WHERE id = '` + id + `'`, `"distance_m":`},
	} {
		if _, err := pool.Exec(t.Context(), step.change); err != nil {
			t.Fatal(err)
		}
		if err := index.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := first(); !strings.Contains(got, step.want) {
			t.Fatalf("after %s\nthe index says %s", step.change, got)
		}
		want, _, err := NewReader(pool).Nearby(t.Context(), filter)
		if err != nil {
			t.Fatal(err)
		}
		if whole, _ := json.Marshal(want); string(whole) != first() {
			t.Fatalf("after %s\ndatabase %s\nindex    %s", step.change, whole, first())
		}
	}
	if strings.Contains(first(), id) {
		t.Fatal("a station that moved away is still the closest")
	}
}

func TestNearbyIndexStepsAsideWhenItIsNotSure(t *testing.T) {
	pool := freshPool(t)
	filter, err := application.ValidateNearby(-23.55, -46.63, 3000, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	answers := func(index *NearbyIndex) bool {
		_, _, ok := index.NearbyPage(filter)
		return ok
	}
	if answers(NewNearbyIndex(pool)) {
		t.Fatal("an index that never loaded answered")
	}
	if answers(readyIndex(t, pool)) {
		t.Fatal("an empty directory answered from memory")
	}
	seedDirectory(t, pool)
	index := readyIndex(t, pool)
	now := time.Now()
	index.now = func() time.Time { return now }
	if err := index.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	now = now.Add(nearbyMaxAge)
	if !answers(index) {
		t.Fatal("a copy inside its time did not answer")
	}
	// The database goes away: the copy lasts to its end and no longer.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := index.Refresh(gone); err == nil {
		t.Fatal("a refresh without a database succeeded")
	}
	if !answers(index) {
		t.Fatal("a failed check dropped a copy that may still be used")
	}
	now = now.Add(time.Millisecond)
	if answers(index) {
		t.Fatal("a copy that is too old answered")
	}
	if err := index.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !answers(index) {
		t.Fatal("a confirmed copy did not answer again")
	}
}

func TestNearbyIndexAnswersWhileItIsReplaced(t *testing.T) {
	pool := freshPool(t)
	seedDirectory(t, pool)
	index := readyIndex(t, pool)
	filter, err := application.ValidateNearby(-23.55, -46.63, 15000, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				items, _, ok := index.NearbyPage(filter)
				if !ok || !json.Valid(items) {
					t.Error("a reader met a half-built index")
					return
				}
			}
		})
	}
	for range 5 {
		if _, err := pool.Exec(t.Context(), `UPDATE directory_stations SET display_name = display_name || '.' WHERE current_point IS NOT NULL`); err != nil {
			t.Fatal(err)
		}
		if err := index.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
}

// A new pod's first connections can be refused, and a database restart looks the
// same. The copy must come back with the database, not with the next check.
func TestNearbyIndexLoadsAsSoonAsTheDatabaseAnswers(t *testing.T) {
	pool := freshPool(t)
	seedDirectory(t, pool)
	// The proxy listens on loopback. Its upstream can be TCP or a local socket.
	upstream := pool.Config().ConnConfig
	network, target := pgconn.NetworkAddress(upstream.Host, upstream.Port)
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reserved.Addr().(*net.TCPAddr)
	reserved.Close() // from here on the address refuses connections
	cfg := pool.Config()
	cfg.ConnConfig.Host, cfg.ConnConfig.Port = "127.0.0.1", uint16(address.Port)
	late, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(late.Close)

	index := NewNearbyIndex(late)
	ctx, cancel := context.WithCancel(t.Context())
	failures, stopped := make(chan error, 100), make(chan struct{})
	go func() { defer close(stopped); index.Run(ctx, func(err error) { failures <- err }) }()
	t.Cleanup(func() { cancel(); <-stopped })
	<-failures
	if index.Ready() == nil {
		t.Fatal("ready for readers without a copy")
	}

	listener, err := net.Listen("tcp", address.String())
	if err != nil {
		t.Skipf("the reserved address was taken: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial(network, target)
			if err != nil {
				client.Close()
				continue
			}
			go func() { _, _ = io.Copy(server, client); server.Close() }()
			go func() { _, _ = io.Copy(client, server); client.Close() }()
		}
	}()
	for deadline := time.Now().Add(5 * time.Second); index.Ready() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no copy five seconds after the database came back")
		}
	}
	filter, err := application.ValidateNearby(-23.55, -46.63, 3000, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := index.NearbyPage(filter); !ok {
		t.Fatal("ready, but the database still answers")
	}
}
