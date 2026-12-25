package domain

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

// The codes, the sentences and what a command may accept are the shared list.
func TestExplainHoldHasASentenceForEveryReason(t *testing.T) {
	raw, err := os.ReadFile("../../../../../contracts/testdata/anp-source/reasons-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Holds []struct {
			Code       string `json:"code"`
			Acceptable bool   `json:"acceptable"`
			Sentence   string `json:"sentence"`
		} `json:"holds"`
		Notices []struct {
			Code     string `json:"code"`
			Sentence string `json:"sentence"`
		} `json:"notices"`
	}
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Holds) != len(holds) {
		t.Errorf("%d reasons in the contract and %d here", len(contract.Holds), len(holds))
	}
	for _, want := range contract.Holds {
		if got := holds[want.Code]; got.Sentence != want.Sentence || got.Acceptable != want.Acceptable {
			t.Errorf("%s = %+v, contract %+v", want.Code, got, want)
		}
		if got := ExplainHold(want.Code); !strings.HasPrefix(got, want.Code+": ") || len(got) < len(want.Code)+20 {
			t.Errorf("ExplainHold(%q) = %q", want.Code, got)
		}
	}
	if len(contract.Notices) != len(notices) {
		t.Errorf("%d notices in the contract and %d here", len(contract.Notices), len(notices))
	}
	for _, want := range contract.Notices {
		if got := ExplainHold(want.Code); got != want.Code+": "+want.Sentence {
			t.Errorf("notice %s = %q, contract %q", want.Code, got, want.Sentence)
		}
		if _, both := holds[want.Code]; both {
			t.Errorf("%s is a reason and a notice", want.Code)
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
		if verdict.Publish || holds[verdict.Reason].Sentence == "" {
			t.Errorf("verdict = %+v", verdict)
		}
	}
}

// B-BR-SOURCE-12: a command accepts exactly the reasons that were shown, and
// never one that means that the file is wrong.
func TestCheckAcceptance(t *testing.T) {
	jump := []Finding{{Code: HoldPriceJump, Detail: "ETHANOL: +30%"}, {Code: HoldRowDrop}}
	for name, tc := range map[string]struct {
		findings []Finding
		reasons  []string
		want     error
	}{
		"the shown reasons":      {jump, []string{HoldRowDrop, HoldPriceJump}, nil},
		"only one of them":       {jump, []string{HoldPriceJump}, ErrOtherReasons},
		"another reason":         {jump[:1], []string{HoldRowDrop}, ErrOtherReasons},
		"one more":               {jump[:1], []string{HoldRowDrop, HoldPriceJump}, ErrOtherReasons},
		"nothing recorded":       {nil, nil, ErrOtherReasons},
		"another week":           {[]Finding{{Code: HoldOtherWeek}}, []string{HoldOtherWeek}, ErrNeverAcceptable},
		"together with another":  {append(jump[:1:1], Finding{Code: HoldUnitMismatch}), []string{HoldPriceJump, HoldUnitMismatch}, ErrNeverAcceptable},
		"a code of another time": {[]Finding{{Code: "later-code"}}, []string{"later-code"}, ErrNeverAcceptable},
	} {
		if err := CheckAcceptance(tc.findings, tc.reasons); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	for _, code := range []string{
		HoldOtherWeek, HoldUnitMismatch, HoldMissingColumn, HoldAmbiguousColumn, HoldEmpty, HoldUnreadableFormat, HoldSheetsDiffer, HoldSummaryFile, HoldDateOrder,
	} {
		if holds[code].Acceptable {
			t.Errorf("%s can be accepted", code)
		}
	}
}

func TestCoversOnlyWhatWasAccepted(t *testing.T) {
	jump := []Finding{{Code: HoldPriceJump}}
	if !Covers([]string{HoldPriceJump, HoldRowDrop}, jump) {
		t.Error("an accepted reason still holds the week")
	}
	if Covers([]string{HoldPriceJump}, append(jump, Finding{Code: HoldStatesMissing})) || Covers([]string{HoldEmpty}, []Finding{{Code: HoldEmpty}}) || Covers(nil, jump) || Covers([]string{HoldPriceJump}, nil) {
		t.Error("a reason that nobody accepted passed")
	}
}
