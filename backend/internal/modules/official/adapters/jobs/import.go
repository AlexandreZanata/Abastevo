package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// ParserVersion names the reader of the survey: its code, which has to get another
// number when it reads or judges a file in another way, and the edition of the
// shared tables. Refused bytes are read again by a reader with another name.
var ParserVersion = "anp-v3-" + anpsource.Edition()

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
	// DB is where the later weeks that wait for this one are queued.
	DB platform.DBTX
	// Warn tells the operator about a week that was published with a notice.
	Warn func(ctx context.Context, code, message string, args ...any)
}

// Kind implements jobs.Handler.
func (Import) Kind() string { return importKind }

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
	key := odomain.ImportKey{SourceURL: payload.SourceURL, SourceChecksum: payload.Checksum, ParserVersion: ParserVersion}
	if payload.Checksum != "" {
		if attempt, err := im.Import.NextAttempt(ctx, key, surveyStart, surveyEnd, false); err != nil {
			return err
		} else if attempt.Refused {
			return refusedWeek("import", surveyStart, attempt.Findings)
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
	key.SourceChecksum = res.SHA256
	attempt, err := im.Import.NextAttempt(ctx, key, surveyStart, surveyEnd, false)
	if err != nil {
		return err
	}
	if attempt.Refused {
		return refusedWeek("import", surveyStart, attempt.Findings)
	}
	week := readSheet(im.Parser, raw)
	week.keepWindow(surveyStart, surveyEnd)
	begun := adapters.BeginResult{NoOp: attempt.Published}
	if !attempt.Published {
		key.ParserVersion = attempt.ParserVersion
		if begun, err = im.Import.BeginRun(ctx, key, surveyStart, surveyEnd); err != nil {
			return err
		}
	}
	if begun.Held {
		return refusedWeek("import", surveyStart, begun.Findings)
	}
	if begun.NoOp {
		if err := week.describe(ctx, im.Import, im.Describe, surveyStart, surveyEnd, res.SHA256); err != nil {
			return err
		}
		if err := im.requeueHeld(ctx, surveyStart); err != nil {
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
		return refusedWeek("import", surveyStart, fin.Verdict.Findings)
	}
	if im.Warn != nil {
		for _, notice := range fin.Verdict.Notices {
			im.Warn(ctx, "official."+notice.Code, "the week of "+payload.SurveyStart+" was published: "+notice.Detail)
		}
	}
	if err := week.describe(ctx, im.Import, im.Describe, surveyStart, surveyEnd, res.SHA256); err != nil {
		return err
	}
	if err := im.requeueHeld(ctx, surveyStart); err != nil {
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
	// MonthFirst is the other reading of a date written as text, with the month
	// before the day. It only tells why a date is outside its week.
	MonthFirst time.Time
}

// normalizeRow maps one parsed row through the names of the contract and the
// kernel values. Anything unproven tallies with a reason code; only exact values
// stage (B-BR-SOURCE-08 and 09).
func normalizeRow(row anp.Row, tally *odomain.QuarantineTally) (normalizedRow, bool) {
	var out normalizedRow
	refuse := func(reason string) (normalizedRow, bool) {
		tally.Add(reason, row.Cells[anpsource.CNPJ])
		return out, false
	}
	label := row.Cells[anpsource.Product]
	name, known, ambiguous := anpsource.ProductOf(anpsource.Station, label)
	switch {
	case ambiguous:
		return refuse(odomain.RowAmbiguousProduct)
	case !known && (strings.TrimSpace(label) == "" || strings.HasPrefix(label, anp.ErrorMark)):
		return refuse(odomain.RowUnknownProduct)
	case !known:
		tally.AddNewFuel(anpsource.Fold(label))
		return out, false
	}
	product := kernel.Product(name)
	unit, err := product.Unit()
	if err != nil {
		return refuse(kernel.QuarantineCode(err))
	}
	if written, ok := anpsource.UnitOf(row.Cells[anpsource.Unit]); !ok || written != string(unit) {
		return refuse(odomain.RowUnitMismatch)
	}
	rawPrice := row.Cells[anpsource.Price]
	priceText := sourcePriceText(plainPrice(rawPrice))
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
		return refuse(kernel.QuarantineCode(err))
	}
	if possible, ok := anpsource.PlausiblePrice(name); !ok || price.Milli < possible.Min || price.Milli > possible.Max {
		return refuse(odomain.RowImplausiblePrice)
	}
	written := row.Cells[anpsource.CNPJ]
	padded := padSourceCNPJ(written)
	cnpj, err := kernel.ParseCNPJ(padded)
	if err != nil {
		return refuse("cnpj-checksum-invalid")
	}
	collected, monthFirst, reason := parseCollected(row.Cells[anpsource.CollectedOn])
	if reason != "" {
		return refuse(reason)
	}
	if padded != written {
		tally.Admit("cnpj-padded")
	}
	out = normalizedRow{
		Row: odomain.PriceRow{
			Product: string(product), Unit: string(unit),
			AmountMilli: price.Milli, RawText: rawPrice,
			CollectedOn: collected, SourceRow: row.Number,
		},
		CNPJ:       cnpj.Normalized(),
		Legal:      cellText(row.Cells[anpsource.LegalName]),
		Trade:      cellText(row.Cells[anpsource.TradeName]),
		MonthFirst: monthFirst,
	}
	out.City, _ = municipalities.Code(row.Cells[anpsource.State], row.Cells[anpsource.City])
	return out, true
}

var thousands = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{3})+,[0-9]+$`)

// plainPrice takes away the sign of the currency, and the dots of a number that
// also has a comma: only then are they certainly between thousands. A number with
// one dot, such as 1.234, stays a decimal and has to be possible for the fuel.
func plainPrice(text string) string {
	plain := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "R$"))
	if thousands.MatchString(plain) {
		return strings.ReplaceAll(plain, ".", "")
	}
	return plain
}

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

// padSourceCNPJ restores one or two leading zeros that a numeric CNPJ column
// lost, and only when the check digits prove the result. Formatting is left to the
// strict kernel parser; every other text passes through unchanged.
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
	if len(value) != 12 && len(value) != 13 {
		return text
	}
	padded := strings.Repeat("0", 14-len(value)) + value
	if _, err := kernel.ParseCNPJ(padded); err != nil {
		return text
	}
	return padded
}

// cellText is the text of an optional cell. One with a spreadsheet error is empty.
func cellText(text string) string {
	if text = strings.TrimSpace(text); strings.HasPrefix(text, anp.ErrorMark) {
		return ""
	}
	return text
}

var (
	serialDay = regexp.MustCompile(`^([0-9]{1,7})(\.[0-9]+)?$`)
	isoDay    = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})([T ].*)?$`)
	textDay   = regexp.MustCompile(`^([0-9]{1,2}/[0-9]{1,2}/[0-9]{4})( .*)?$`)
)

// parseCollected reads an Excel day, with or without its hour, an ISO day or a
// Brazilian day/month/year. A text date also gives its other reading, with the
// month first, which is never used as the date. Anything else has a reason
// instead of a guess.
func parseCollected(text string) (day, monthFirst time.Time, reason string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return day, monthFirst, "missing-date"
	}
	if m := serialDay.FindStringSubmatch(text); m != nil {
		serial, _ := strconv.Atoi(m[1])
		iso, err := anp.ExcelSerialToDate(serial)
		if err != nil {
			return day, monthFirst, "invalid-date"
		}
		text = iso
	}
	if m := isoDay.FindStringSubmatch(text); m != nil {
		if day, err := time.Parse(time.DateOnly, m[1]); err == nil {
			return day, monthFirst, ""
		}
	}
	if m := textDay.FindStringSubmatch(text); m != nil {
		day, dayErr := time.Parse("2/1/2006", m[1])
		monthFirst, monthErr := time.Parse("1/2/2006", m[1])
		if dayErr == nil || monthErr == nil {
			return day, monthFirst, ""
		}
	}
	return time.Time{}, time.Time{}, "invalid-date"
}
