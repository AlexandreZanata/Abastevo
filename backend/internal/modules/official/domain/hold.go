package domain

import (
	"errors"
	"slices"
	"strings"
)

// Reasons that hold a survey week, or say that the source is not the known one.
// Each has one fixed code and one plain sentence, so an operator reads the same
// words in every place (B-BR-SOURCE-05). The shared list, for every reader of the
// survey, is contracts/testdata/anp-source/reasons-v1.json.
const (
	HoldUnknownAddress   = "unknown-address"
	HoldUnreadableFormat = "unreadable-format"
	HoldNoWeekLinks      = "no-week-links"
	HoldPeriodChanged    = "period-changed"
	HoldTwoStationFiles  = "two-station-files"
	HoldFileMissing      = "file-missing"
	HoldNotImported      = "listed-not-imported"
	HoldSurveyLate       = "survey-late"
	HoldSourceGone       = "source-gone"

	// The form of the file.
	HoldMissingColumn   = "missing-column"
	HoldAmbiguousColumn = "ambiguous-column"
	HoldSheetsDiffer    = "sheets-differ"
	HoldSummaryFile     = "summary-instead-of-stations"

	// The content of the file: the verdicts of ReviewWeek.
	HoldOtherWeek        = "other-week"
	HoldOtherTitle       = "title-other-week"
	HoldDateOrder        = "date-order"
	HoldUnitMismatch     = "unit-mismatch"
	HoldAmbiguousProduct = "ambiguous-product"
	HoldPriceRange       = "price-range"
	HoldEmpty            = "empty"
	HoldQuarantineShare  = "quarantine-share"
	HoldRowDrop          = "row-drop"
	HoldProductGone      = "product-gone"
	HoldPriceJump        = "price-jump"
	HoldStatesMissing    = "states-missing"
	HoldCitiesDrop       = "cities-drop"
	HoldCitiesUnknown    = "cities-unknown"
)

// SourceSurvey names the weekly survey in the record of accepted refusals.
const SourceSurvey = "anp-survey"

// Notices are worth telling and hold nothing.
const (
	NoticeNewProduct    = "new-product"
	NoticeLessCoverage  = "less-coverage"
	NoticeSecondAddress = "known-second-address"
)

var notices = map[string]string{
	NoticeNewProduct:    "the week was published without the rows of a fuel that is in no list",
	NoticeLessCoverage:  "the week was published with no prices in a small state or few prices of a small fuel",
	NoticeSecondAddress: "ANP uses the second known address",
}

// Hold explains one reason. Acceptable reasons may be accepted by command: the
// week is then published with the rows that could be used. The others mean that
// the file is wrong or that its meaning is not certain (B-BR-SOURCE-12).
type Hold struct {
	Sentence   string
	Acceptable bool
}

var holds = map[string]Hold{
	HoldUnknownAddress:   {"ANP points to an address that is not in the contract, and nothing was downloaded", false},
	HoldUnreadableFormat: {"the file is not an XLSX workbook", false},
	HoldNoWeekLinks:      {"the ANP page answers without the files of any week", false},
	HoldPeriodChanged:    {"the period is not Sunday to Saturday", true},
	HoldTwoStationFiles:  {"the page links different station files for one week", false},
	HoldFileMissing:      {"the page links a file that does not exist", false},
	HoldNotImported:      {"this file was read before and gave the week no prices, so it is of another week or an earlier release held it", false},
	HoldSurveyLate:       {"ANP has published no newer week for too long", false},
	HoldSourceGone:       {"the ANP page cannot be read and the week is not under its usual names", false},

	HoldMissingColumn:   {"a needed column is not under any of its known names", false},
	HoldAmbiguousColumn: {"two columns carry a name of the same needed column", false},
	HoldSheetsDiffer:    {"the file has more than one station sheet and their columns differ", false},
	HoldSummaryFile:     {"the file is the weekly summary, not the station file", false},

	HoldOtherWeek:        {"the file is of another week", false},
	HoldOtherTitle:       {"the title names another week, although the rows are of this one", true},
	HoldDateOrder:        {"the dates fit the week only when the month is read before the day", false},
	HoldUnitMismatch:     {"prices came in a unit that is not the one of the fuel", false},
	HoldAmbiguousProduct: {"more than 1% of the rows name a fuel that may be one of several", true},
	HoldPriceRange:       {"more than 1% of the prices are not possible for the fuel or have no certain meaning", true},
	HoldEmpty:            {"no row of the file could be used", false},
	HoldQuarantineShare:  {"more than 1% of the rows could not be used", true},
	HoldRowDrop:          {"the file has over 20% fewer rows than the published one it was compared with", true},
	HoldProductGone:      {"a fuel disappeared or lost more than 60% of its rows, or 90% when it has few", true},
	HoldPriceJump:        {"the price of a fuel moved more than 25% in the same stations", true},
	HoldStatesMissing:    {"states with over 1% of the prices have none", true},
	HoldCitiesDrop:       {"the file has over 30% fewer cities", true},
	HoldCitiesUnknown:    {"more than 2% of the rows name a city that is not known", true},
}

// Holds lists every reason. Callers must not change it.
func Holds() map[string]Hold { return holds }

// ExplainHold returns the code with its sentence. An unknown code stays as it is.
func ExplainHold(code string) string {
	if code == "" {
		return "the reason was not recorded"
	}
	if hold, ok := holds[code]; ok {
		return code + ": " + hold.Sentence
	}
	if sentence, ok := notices[code]; ok {
		return code + ": " + sentence
	}
	return code
}

// Finding is one reason with what was measured. The detail holds counts and the
// names of columns, fuels and states; never a row, a CNPJ or the name of a seller.
type Finding struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

func (f Finding) String() string {
	if f.Detail == "" {
		return ExplainHold(f.Code)
	}
	return ExplainHold(f.Code) + " (" + f.Detail + ")"
}

// ExplainFindings writes every reason of a refusal in one line.
func ExplainFindings(findings []Finding) string {
	if len(findings) == 0 {
		return ExplainHold("")
	}
	parts := make([]string, 0, len(findings))
	for _, finding := range findings {
		parts = append(parts, finding.String())
	}
	return strings.Join(parts, "; ")
}

// Codes lists the reasons of a refusal once each, in alphabetical order.
func Codes(findings []Finding) []string {
	codes := make([]string, 0, len(findings))
	for _, finding := range findings {
		codes = append(codes, finding.Code)
	}
	slices.Sort(codes)
	return slices.Compact(codes)
}

var (
	// ErrNeverAcceptable marks a reason that no command can accept.
	ErrNeverAcceptable = errors.New("official: this reason can never be accepted")
	// ErrOtherReasons marks a command that does not name the reasons of the refusal.
	ErrOtherReasons = errors.New("official: the file was held for other reasons")
)

// CheckAcceptance tells whether a refusal may be accepted by naming these
// reasons: all of them, no other one, and none that can never be accepted.
func CheckAcceptance(findings []Finding, reasons []string) error {
	codes := Codes(findings)
	if len(codes) == 0 {
		return ErrOtherReasons
	}
	for _, code := range codes {
		if !holds[code].Acceptable {
			return ErrNeverAcceptable
		}
	}
	named := slices.Clone(reasons)
	slices.Sort(named)
	if !slices.Equal(codes, slices.Compact(named)) {
		return ErrOtherReasons
	}
	return nil
}

// Covers tells whether accepted reasons let a refusal pass. A reason that nobody
// saw still holds the file.
func Covers(accepted []string, findings []Finding) bool {
	for _, code := range Codes(findings) {
		if !holds[code].Acceptable || !slices.Contains(accepted, code) {
			return false
		}
	}
	return len(findings) > 0
}
