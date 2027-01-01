package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
)

func TestNationalPricesRequireOneCompleteWeek(t *testing.T) {
	start := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	week := source.WeekLinks{Start: start, End: start.AddDate(0, 0, 6)}
	var rows []anp.Row
	for _, name := range []string{"GASOLINA COMUM", "ETANOL HIDRATADO", "OLEO DIESEL B S10", "OLEO DIESEL", "GASOLINA ADITIVADA"} {
		rows = append(rows, anp.Row{Cells: map[string]string{"product": name, "country": "BRASIL", "first_day": "27/12/2026", "last_day": "2027-01-02", "unit": "R$/L", "average": "10.125", "stations": "12"}})
	}
	if got, err := readNationalRetailPrices(week, rows); err != nil || got["DIESEL_S10"] != 10125 || len(got) != 3 {
		t.Fatal(got, err)
	}
	for _, bad := range [][]anp.Row{rows[:2], append(rows, rows[1])} {
		if _, err := readNationalRetailPrices(week, bad); err == nil {
			t.Fatal("incomplete or duplicate")
		}
	}
	for k, v := range map[string]string{"average": "0", "first_day": "2026-12-28", "last_day": "2027-01-03", "country": "NORDESTE", "product": "GASOLINA ADITIVADA", "unit": "R$/m³", "stations": "0"} {
		cell := rows[0].Cells
		old := cell[k]
		cell[k] = v
		if _, err := readNationalRetailPrices(week, rows); err == nil {
			t.Fatal(k)
		}
		cell[k] = old
	}
}

func TestNationalPublicationRejectsPartialAndOlder(t *testing.T) {
	raw, err := os.ReadFile("../../../../../../data/samples/resumo_semanal_lpc_2026-06-07_2026-06-13.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	const path = "/arquivos-lpc/2026/resumo_semanal_lpc_revisado.xlsx"
	page := `<p>14/06/2026 a 20/06/2026</p><a href="/arquivos-lpc/new.xlsx">Preços médios</a><p>07/06/2026 a 13/06/2026</p><a href="` + path + `">Resumo</a>`
	mock, srv := newDiscoveryServer(t, map[string]string{path: string(raw), "/arquivos-lpc/new.xlsx": "partial"}, nil)
	defer srv.Close()
	f := discoveryFetcher(t, srv.URL)
	weeks, err := source.Weeks(f.Allow, srv.URL, []byte(page))
	if err != nil || len(weeks) != 2 || weeks[1].HasFiles() {
		t.Fatal(weeks, err)
	}
	root := t.TempDir()
	now := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
	update := func() error { return publishNational(context.Background(), root, f, weeks, now) }
	if err := update(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "national", "weekly.json")
	read := func() nationalEdition {
		var n nationalEdition
		raw, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(raw, &n) != nil {
			t.Fatal(err)
		}
		return n
	}
	prior := read()
	if prior.Start != "2026-06-07" || len(prior.Prices) != 3 || prior.Source != srv.URL+path {
		t.Fatal(prior)
	}
	now = now.AddDate(0, 0, 1)
	weeks = weeks[1:]
	mock.set(path, "broken")
	if update() == nil || read().Digest != prior.Digest {
		t.Fatal("replaced valid prices")
	}
	now = now.AddDate(0, 0, 1)
	mock.set(path, string(raw))
	revised := prior
	revised.Digest = "old"
	if err := storeNational(root, revised); err != nil {
		t.Fatal(err)
	}
	if err := update(); err != nil || read().Digest != prior.Digest {
		t.Fatal("same week correction", err)
	}
	var group sync.WaitGroup
	for i := range 12 {
		group.Go(func() {
			n := prior
			n.Start = time.Date(2026, 6, 28-7*i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
			if err := storeNational(root, n); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if read().Start != "2026-06-28" {
		t.Fatal("older week won")
	}
}

// A failing server must not turn station retries into extra XLSX requests.
func TestNationalDiscoveryLimitsRequestsAcrossWorkers(t *testing.T) {
	const address = "/arquivos-lpc/resumo_semanal_lpc_current.xlsx"
	mock, srv := newDiscoveryServer(t, nil, map[string]int{address: 429})
	fetch := discoveryFetcher(t, srv.URL)
	now := time.Date(2026, 6, 26, 0, 0, 0, 0, time.UTC)
	root := t.TempDir()
	week := func(day int, path string) source.WeekLinks {
		start := time.Date(2026, 6, day, 0, 0, 0, 0, time.UTC)
		return source.WeekLinks{Start: start, End: start.AddDate(0, 0, 6), Summaries: []string{srv.URL + path}}
	}
	weeks := []source.WeekLinks{week(7, "/arquivos-lpc/old.xlsx"), week(14, address), week(21, "/arquivos-lpc/future.xlsx")}
	attempt := func() { _ = publishNational(t.Context(), root, fetch, weeks, now) }
	var group sync.WaitGroup
	for range 12 {
		group.Go(attempt)
	}
	group.Wait()
	now = now.Add(8 * time.Hour)
	attempt()
	if len(mock.requests) != 1 || mock.requests[0] != address {
		t.Fatal(mock.requests)
	}
	now = now.Add(16 * time.Hour)
	attempt()
	if len(mock.requests) != 2 {
		t.Fatal(mock.requests)
	}
}
