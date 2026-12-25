package domain

import (
	"strings"
	"testing"
)

func TestExplainHoldHasASentenceForEveryReason(t *testing.T) {
	codes := []string{
		HoldUnknownAddress, HoldUnreadableFormat, HoldNoWeekLinks, HoldPeriodChanged, HoldTwoStationFiles,
		HoldFileMissing, HoldNotImported, HoldSurveyLate, HoldSourceGone, HoldEmpty, HoldQuarantineShare, HoldRowDrop,
	}
	if len(codes) != len(holdSentences) {
		t.Errorf("%d codes and %d sentences", len(codes), len(holdSentences))
	}
	for _, code := range codes {
		if got := ExplainHold(code); !strings.HasPrefix(got, code+": ") || len(got) < len(code)+20 {
			t.Errorf("ExplainHold(%q) = %q", code, got)
		}
	}
	if got := ExplainHold(""); got != "the reason was not recorded" {
		t.Errorf("no code = %q", got)
	}
	if got := ExplainHold("later-code"); got != "later-code" {
		t.Errorf("unknown code = %q", got)
	}
}

// The reasons of the review are the codes that have a sentence.
func TestReviewSheetUsesTheKnownReasons(t *testing.T) {
	for _, verdict := range []Verdict{
		ReviewSheet(0, 0, 0, 0, false),
		ReviewSheet(100, 0, 50, 0, false),
		ReviewSheet(50, 0, 0, 100, true),
	} {
		if verdict.Publish || holdSentences[verdict.Reason] == "" {
			t.Errorf("verdict = %+v", verdict)
		}
	}
}
