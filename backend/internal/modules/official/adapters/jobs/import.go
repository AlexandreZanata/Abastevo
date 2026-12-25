package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// ParserVersion versions the parse-normalize pipeline: same bytes under a
// new version reprocess traceably instead of no-op.
const ParserVersion = "anp-v2"

// Import fetches one discovered file and publishes it through the existing
// pipeline: fetch, parse, kernel normalization, station resolution, staged
// batching and atomic publication. A week that the review holds, like an empty
// or broken source, fails toward DEAD with its reason at every attempt, and the
// published prices stay (B-BR-SOURCE-06).
type Import struct {
	Fetch  *source.Fetcher
	Parser anp.Parser
	Import *adapters.Importer
	// Known finds the stations of many CNPJs at once. Resolve is asked only for
	// the others, and creates them. Without Known every CNPJ goes to Resolve.
	Known   func(ctx context.Context, cnpjs []string) (map[string]string, error)
	Resolve func(ctx context.Context, cnpjNormalized, displayName string, address map[string]string) (string, error)
	// Describe tells who the sellers of a published sheet are.
	Describe Describe
	// AfterPublish is the optional durable export intent. It runs after the
	// publication commit; a failure is visible to the job and recovered by the
	// periodic export reconciliation, never by rolling back published data.
	AfterPublish func(ctx context.Context, revisionID string) error
	// Compare asks for the comparisons of a published week. A retry that finds the
	// week already imported asks again, because nothing else would (B-BR-HIST-07),
	// so it must accept the same revision twice.
	Compare func(ctx context.Context, revisionID string) error
}

// Kind implements jobs.Handler.
func (Import) Kind() string { return "anp-import" }

// Version implements jobs.Handler.
func (Import) Version() int { return 1 }

func (im Import) Handle(ctx context.Context, job jobs.Job) error {
	var payload ImportPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("import: bad payload: %w", err)
	}
	if payload.Version != 1 || payload.SourceURL == "" {
		return fmt.Errorf("import: bad payload")
	}
	surveyStart, err := time.Parse("2006-01-02", payload.SurveyStart)
	if err != nil {
		return fmt.Errorf("import: bad survey window: %w", err)
	}
	surveyEnd, err := time.Parse("2006-01-02", payload.SurveyEnd)
	if err != nil {
		return fmt.Errorf("import: bad survey window: %w", err)
	}
	if payload.Checksum != "" {
		reason, held, err := im.Import.Refusal(ctx, odomain.ImportKey{
			SourceURL: payload.SourceURL, SourceChecksum: payload.Checksum, ParserVersion: ParserVersion,
		})
		if err != nil {
			return err
		}
		if held {
			return refusedWeek("import", surveyStart, reason)
		}
	}
	res, err := im.Fetch.Fetch(ctx, payload.SourceURL, payload.ETag, "")
	if err != nil {
		return err
	}
	defer func() { _ = res.Close() }()
	if res.NotModified {
		return nil
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		return err
	}
	week, err := readSheet(im.Parser, raw)
	if err != nil {
		return err
	}
	week.keepWindow(surveyStart, surveyEnd)
	begun, err := im.Import.BeginRun(ctx, odomain.ImportKey{
		SourceURL: payload.SourceURL, SourceChecksum: res.SHA256, ParserVersion: ParserVersion,
	}, surveyStart, surveyEnd)
	if err != nil {
		return err
	}
	if begun.Held {
		return refusedWeek("import", surveyStart, begun.Refused)
	}
	if begun.NoOp {
		if err := week.describe(ctx, im.Import, im.Describe, surveyStart, surveyEnd, res.SHA256); err != nil {
			return err
		}
		return im.compareCurrent(ctx, surveyStart, surveyEnd)
	}
	known := map[string]string{}
	if im.Known != nil {
		if known, err = im.Known(ctx, week.cnpjs()); err != nil {
			return err
		}
	}
	unresolved := map[string]bool{}
	prices := week.place(known, func(row normalizedRow) string {
		if unresolved[row.CNPJ] {
			week.tally.Add("unresolved-station", row.CNPJ)
			return ""
		}
		station, err := im.Resolve(ctx, row.CNPJ, "Posto "+row.CNPJ, map[string]string{})
		if err != nil {
			unresolved[row.CNPJ] = true
			week.tally.Add("unresolved-station", row.CNPJ)
			return ""
		}
		return station
	})
	if _, err := im.Import.StageBatch(ctx, begun.RevisionID, prices, &week.tally); err != nil {
		return err
	}
	cities := week.cities(res.SHA256, known)
	fin, err := im.Import.FinishWeek(ctx, begun.RunID, begun.RevisionID, &week.tally, &cities)
	if err != nil {
		return err
	}
	if !fin.Published {
		switch fin.Verdict.Reason {
		case "superseded", "not-current":
			return nil // A newer sheet of the week was published.
		}
		return refusedWeek("import", surveyStart, fin.Verdict.Reason)
	}
	if err := week.describe(ctx, im.Import, im.Describe, surveyStart, surveyEnd, res.SHA256); err != nil {
		return err
	}
	if im.Compare != nil {
		if err := im.Compare(ctx, fin.RevisionID); err != nil {
			return err
		}
	}
	if im.AfterPublish != nil {
		return im.AfterPublish(ctx, fin.RevisionID)
	}
	return nil
}

func (im Import) compareCurrent(ctx context.Context, surveyStart, surveyEnd time.Time) error {
	if im.Compare == nil {
		return nil
	}
	current, err := im.Import.CurrentRevision(ctx, surveyStart, surveyEnd)
	if errors.Is(err, odomain.ErrUnknownRevision) {
		return nil
	}
	if err != nil {
		return err
	}
	return im.Compare(ctx, current)
}

type normalizedRow struct {
	Row   odomain.PriceRow
	CNPJ  string
	Legal string
	Trade string
	City  string // IBGE code, empty when the sheet names no known city
}

// normalizeRow maps one parsed row through kernel values. Anything unproven
// tallies with the fixture reason codes; only exact values stage.
func normalizeRow(row anp.Row, tally *odomain.QuarantineTally) (normalizedRow, bool) {
	var out normalizedRow
	label := row.Cells["PRODUTO"]
	product, err := kernel.ParseProduct(label)
	if err != nil {
		tally.Add(kernel.QuarantineCode(err), row.Cells["CNPJ"])
		return out, false
	}
	unit, err := product.Unit()
	if err != nil {
		tally.Add(kernel.QuarantineCode(err), row.Cells["CNPJ"])
		return out, false
	}
	rawPrice := row.Cells["PRECO"]
	priceText := sourcePriceText(rawPrice)
	price, err := kernel.ParsePrice(product, unit, priceText)
	if errors.Is(err, kernel.ErrOverPrecision) {
		if exact, ok := admitFloatNoise(priceText); ok {
			price, err = kernel.ParsePrice(product, unit, exact)
			if err == nil {
				tally.Admit("float-noise")
			}
		}
	}
	if err != nil {
		tally.Add(kernel.QuarantineCode(err), row.Cells["CNPJ"])
		return out, false
	}
	cnpj, err := kernel.ParseCNPJ(padSourceCNPJ(row.Cells["CNPJ"]))
	if err != nil {
		tally.Add("cnpj-checksum-invalid", row.Cells["CNPJ"])
		return out, false
	}
	collected, ok := parseCollected(row.Cells["DATA"], tally)
	if !ok {
		return out, false
	}
	out = normalizedRow{
		Row: odomain.PriceRow{
			Product: string(product), Unit: string(unit),
			AmountMilli: price.Milli, RawText: rawPrice,
			CollectedOn: collected, SourceRow: row.Number,
		},
		CNPJ:  cnpj.Normalized(),
		Legal: firstPresent(row.Cells, "RAZAO", "RAZAO SOCIAL", "POSTO", "REVENDEDOR"),
		Trade: firstPresent(row.Cells, "FANTASIA", "NOME FANTASIA"),
	}
	out.City, _ = municipalities.Code(row.Cells["ESTADO"], row.Cells["MUNICIPIO"])
	return out, true
}

// padSourceCNPJ restores leading zeros lost by the ANP spreadsheet's numeric
// CNPJ column. Formatting is left to the strict kernel parser; non-numeric
// values (including alphanumeric CNPJs) pass through unchanged.
// sourcePriceText accepts the ANP workbook's dot decimal while the kernel
// keeps its strict comma contract. The original text remains the raw evidence.
func sourcePriceText(text string) string {
	if strings.Contains(text, ",") {
		return text
	}
	if strings.Count(text, ".") == 1 {
		return strings.Replace(text, ".", ",", 1)
	}
	return text
}

// admitFloatNoise implements B-BR-002a for comma-decimal workbook text with
// more than three fraction digits: it returns the exact three-decimal text
// only when the value is the float64 nearest a three-decimal amount, i.e.
// IEEE-754 storage noise rather than a real sub-milli price. Text longer than
// a float64 serialization (17 significant digits) is a real decimal and is
// never admitted.
func admitFloatNoise(text string) (string, bool) {
	intPart, fracPart, found := strings.Cut(text, ",")
	if !found || len(fracPart) <= 3 || !digitsOnly(intPart) || !digitsOnly(fracPart) {
		return "", false
	}
	if len(strings.TrimLeft(intPart+fracPart, "0")) > 17 {
		return "", false
	}
	v, err := strconv.ParseFloat(intPart+"."+fracPart, 64)
	if err != nil || v <= 0 || v > float64(kernel.MaxMilliBRL)/1000 {
		return "", false
	}
	m := int64(math.Round(v * 1000))
	if float64(m)/1000 != v {
		return "", false
	}
	return fmt.Sprintf("%d,%03d", m/1000, m%1000), true
}

func digitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func padSourceCNPJ(text string) string {
	var digits strings.Builder
	for _, r := range text {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '.' || r == '/' || r == '-' || r == ' ':
		default:
			return text
		}
	}
	value := digits.String()
	if value == "" || len(value) >= 14 {
		return text
	}
	return strings.Repeat("0", 14-len(value)) + value
}

func firstPresent(cells map[string]string, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(cells[n]); v != "" && !strings.HasPrefix(v, anp.ErrorMark) {
			return v
		}
	}
	return ""
}

// parseCollected accepts Excel serials and ISO dates; anything else
// quarantines with cause instead of guessing.
func parseCollected(text string, tally *odomain.QuarantineTally) (t time.Time, ok bool) {
	if text = strings.TrimSpace(text); text == "" {
		tally.Add("missing-date", "")
		return time.Time{}, false
	} else if serial, err := strconv.Atoi(text); err == nil {
		iso, err := anp.ExcelSerialToDate(serial)
		if err != nil {
			tally.Add("invalid-date", text)
			return time.Time{}, false
		}
		day, _ := time.Parse("2006-01-02", iso)
		return day, true
	} else if day, err := time.Parse("2006-01-02", text); err == nil {
		return day, true
	} else {
		tally.Add("invalid-date", text)
		return time.Time{}, false
	}
}
