package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

const reviewWorkbook = "revendas_lpc_2026-06-07_2026-06-13.xlsx"

// This is a local review of one pinned file, never a substitute for the
// official import or the directory. Synthetic IDs are local to the preview.
func reviewSnapshot(raw []byte, dir string) error {
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if hash != "aa5e295d07e9cb3cb2ec59fd26e6d91d7c0083b05c9c9b0300c2a4c7bcd6d236" {
		return fmt.Errorf("ANP preview requires the pinned June workbook")
	}
	const revisionID = "00000000-0000-4000-8000-000000000001"
	var snapshot enterpriseexport.Snapshot
	sellers := map[string]string{}
	parser := anp.Parser{Limits: anp.DefaultLimits()}
	sheet, err := parser.ParseSheet(raw, "", func(row anp.Row) error {
		cells := row.Cells
		city, known := municipalities.Code(cells[anpsource.State], cells[anpsource.City])
		if !known {
			return fmt.Errorf("row %d has no IBGE match: %s", row.Number, cells[anpsource.City])
		}
		entry, _ := municipalities.ByCode(city)
		// Only the local grouping uses the seller identifier.
		key := cells[anpsource.CNPJ]
		id := sellers[key]
		if id == "" {
			id = fmt.Sprintf("10000000-0000-4000-8000-%012d", row.Number)
			sellers[key] = id
			name := strings.TrimSpace(cells[anpsource.TradeName])
			if name == "" {
				name = cells[anpsource.LegalName]
			}
			snapshot.Stations = append(snapshot.Stations, enterpriseexport.Station{
				StationID: id, DisplayName: kernel.PublicStationName(name, ""), MunicipalityCode: city, State: entry.UF, LocationQuality: "unknown",
				OperationStatus: "Na pesquisa semanal",
			})
		}
		product, ok, ambiguous := anpsource.ProductOf(anpsource.Station, cells[anpsource.Product])
		unit, okUnit := anpsource.UnitOf(cells[anpsource.Unit])
		if !ok || ambiguous || !okUnit {
			return fmt.Errorf("unknown fuel or unit on row %d", row.Number)
		}
		// Excel serializes some exact prices in this workbook with binary
		// noise. Pass the shortest round-tripping decimal to the domain.
		amount, err := strconv.ParseFloat(cells[anpsource.Price], 64)
		if err != nil {
			return err
		}
		price, err := kernel.ParsePrice(kernel.Product(product), kernel.Unit(unit),
			strings.ReplaceAll(strconv.FormatFloat(amount, 'f', -1, 64), ".", ","))
		if err != nil {
			return fmt.Errorf("ANP row %d: %w", row.Number, err)
		}
		serial, err := strconv.Atoi(cells[anpsource.CollectedOn])
		if err != nil {
			return err
		}
		day, err := anp.ExcelSerialToDate(serial)
		if err != nil {
			return err
		}
		snapshot.Prices = append(snapshot.Prices, enterpriseexport.Price{
			PriceID: strconv.Itoa(row.Number), StationID: id, RevisionID: revisionID, FuelProduct: product,
			Unit: unit, AmountMilliBRL: price.Milli, Currency: "BRL", CollectedOn: day,
		})
		return nil
	})
	if err != nil {
		return err
	}
	start, end, err := sheet.Period()
	if err != nil {
		return err
	}
	snapshot.Revisions = []enterpriseexport.Revision{{
		RevisionID: revisionID, SurveyStart: start.Format(time.DateOnly), SurveyEnd: end.Format(time.DateOnly),
		SourceURL:      "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026/" + reviewWorkbook,
		SourceChecksum: "sha256:" + hash, ParserVersion: anpsource.Edition(),
		PublishedAt: "2026-06-12T16:29:52Z", // Last modification in the ANP workbook metadata.
	}}
	manifest := enterpriseexport.Manifest{
		SchemaVersion: enterpriseexport.SchemaVersion, ContentVersion: enterpriseexport.ContentVersion,
		PublicFieldPolicy: enterpriseexport.PublicFieldPolicy, BuiltAt: snapshot.Revisions[0].PublishedAt,
		ContentSHA256: "sha256:" + hash,
	}
	projection, err := analytics.Compute(analytics.Input{
		ContentSHA256: manifest.ContentSHA256, Stations: snapshot.Stations, Revisions: snapshot.Revisions, Prices: snapshot.Prices,
	}, analytics.Options{})
	if err != nil {
		return err
	}
	if err := writeRows(dir, "manifest.json", []enterpriseexport.Manifest{manifest}); err != nil {
		return err
	}
	if err := writeRows(dir, "analytics-v1.json", []analytics.Projection{projection}); err != nil {
		return err
	}
	if err := writeRows(dir, "stations.jsonl", snapshot.Stations); err != nil {
		return err
	}
	if err := writeRows(dir, "prices.jsonl", snapshot.Prices); err != nil {
		return err
	}
	return writeRows(dir, "revisions.jsonl", snapshot.Revisions)
}

func writeRows[T any](dir, name string, rows []T) error {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, row := range rows {
		if err := enc.Encode(row); err != nil {
			f.Close()
			return err
		}
	}
	return f.Close()
}
