package domain

// Reasons that hold a survey week, or say that the source is not the known one.
// Each has one fixed code and one plain sentence, so an operator reads the same
// words in every place (B-BR-SOURCE-05).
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

	// The verdicts of ReviewSheet.
	HoldEmpty           = "empty"
	HoldQuarantineShare = "quarantine-share"
	HoldRowDrop         = "row-drop"
)

var holdSentences = map[string]string{
	HoldUnknownAddress:   "ANP points to an address that is not in the contract, and nothing was downloaded",
	HoldUnreadableFormat: "the page links a file that is not an XLSX workbook",
	HoldNoWeekLinks:      "the ANP page answers without the files of any week",
	HoldPeriodChanged:    "the page shows a period that is not Sunday to Saturday",
	HoldTwoStationFiles:  "the page links different station files for one week",
	HoldFileMissing:      "the page links a file that does not exist",
	HoldNotImported:      "this file was read before and gave the week no prices, so it is of another week or an earlier release held it",
	HoldSurveyLate:       "ANP has published no newer week for too long",
	HoldSourceGone:       "the ANP page cannot be read and the week is not under its usual names",
	HoldEmpty:            "no row of the file could be used",
	HoldQuarantineShare:  "more than 1% of the rows could not be used",
	HoldRowDrop:          "the file has over 20% fewer rows than the published one it was compared with",
}

// ExplainHold returns the code with its sentence. An unknown code stays as it is.
func ExplainHold(code string) string {
	if code == "" {
		return "the reason was not recorded"
	}
	if sentence, ok := holdSentences[code]; ok {
		return code + ": " + sentence
	}
	return code
}
