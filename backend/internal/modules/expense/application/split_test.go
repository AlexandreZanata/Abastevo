package application

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	orgvalue "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgvalue/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	north = "7b0e2a54-0000-4000-8000-000000000001"
	south = "7b0e2a54-0000-4000-8000-000000000002"
)

func approvedHead(sequence int64, amount string) ReviewEntry {
	return ReviewEntry{Sequence: sequence, State: review.Approved, Company: "6010", Approved: amount}
}

// B-BR-EMP-803: only the last version, over the last entry, reaches a figure.
func TestASplitIsInEffectOverItsOwnApprovalOnly(t *testing.T) {
	versions := func() []SplitVersion {
		return []SplitVersion{NewSplitVersion(3, SplitVersion{Version: 1, Dimension: SplitAsset}), NewSplitVersion(3, SplitVersion{Version: 2, Dimension: SplitCostCentre})}
	}
	for name, tc := range map[string]struct {
		head     ReviewEntry
		versions []SplitVersion
		want     bool
		amount   string
	}{
		"approved in part": {approvedHead(3, "5001"), versions(), true, "5001"},
		"approved in full": {approvedHead(3, ""), versions(), true, "6010"},
		"later approval":   {approvedHead(5, ""), versions(), false, "6010"},
		"returned":         {ReviewEntry{Sequence: 4, State: review.Returned, Company: "6010"}, versions(), false, ""},
		"ended":            {approvedHead(3, ""), append(versions(), NewSplitVersion(3, SplitVersion{Version: 3, Dimension: SplitEnd})), false, "6010"},
		"never divided":    {approvedHead(3, ""), nil, false, "6010"},
	} {
		view := ViewSplit(north, tc.head, tc.versions)
		if view.inEffect() != tc.want || view.Amount != tc.amount || view.Version != int64(len(tc.versions)) {
			t.Errorf("%s: %+v", name, view)
		}
		for i, v := range view.Versions {
			if v.InEffect && i != len(view.Versions)-1 {
				t.Errorf("%s: an earlier version counts", name)
			}
		}
	}
}

func TestASplitIsExactAndNamesTheScreen(t *testing.T) {
	view := ViewSplit(north, approvedHead(3, "5001"), []SplitVersion{NewSplitVersion(3, SplitVersion{Version: 1, Dimension: SplitAsset})})
	valid := func() SplitInput {
		return SplitInput{ExpectedSequence: 3, ExpectedVersion: 1, Dimension: SplitAsset, Reason: "Two trucks", Parts: []SplitPart{{north, "2501"}, {south, "2500"}}}
	}
	if total, parts, err := view.Admit(valid()); err != nil || total != 5001 || len(parts) != 2 || parts[0] != 2501 || parts[1] != 2500 {
		t.Fatal(total, parts, err)
	}
	many := make([]SplitPart, 51)
	for i := range many {
		many[i] = SplitPart{"7b0e2a54-0000-4000-8000-0000000001" + strconv.Itoa(10+i), "1"}
	}
	for name, tc := range map[string]struct {
		edit func(*SplitInput)
		want error
	}{
		"end":               {func(in *SplitInput) { in.Dimension, in.Parts = SplitEnd, nil }, nil},
		"end with a part":   {func(in *SplitInput) { in.Dimension = SplitEnd }, review.ErrInvalid},
		"unknown dimension": {func(in *SplitInput) { in.Dimension = "UNIT" }, review.ErrInvalid},
		"no reason":         {func(in *SplitInput) { in.Reason = "" }, review.ErrInvalid},
		"long reason":       {func(in *SplitInput) { in.Reason = strings.Repeat("a", 281) }, review.ErrInvalid},
		"one part":          {func(in *SplitInput) { in.Parts = in.Parts[:1] }, review.ErrInvalid},
		"too many parts":    {func(in *SplitInput) { in.Parts = many }, review.ErrInvalid},
		"repeated place":    {func(in *SplitInput) { in.Parts[1].TargetID = north }, review.ErrInvalid},
		"zero":              {func(in *SplitInput) { in.Parts = []SplitPart{{north, "5001"}, {south, "0"}} }, review.ErrInvalid},
		"leading zero":      {func(in *SplitInput) { in.Parts[0].Amount = "02501" }, review.ErrInvalid},
		"another sum":       {func(in *SplitInput) { in.Parts[0].Amount = "2502" }, review.ErrInvalid},
		"above any amount":  {func(in *SplitInput) { in.Parts[0].Amount = "9223372036854775807" }, review.ErrInvalid},
		"stale review":      {func(in *SplitInput) { in.ExpectedSequence = 2 }, review.ErrConflict},
		"stale split":       {func(in *SplitInput) { in.ExpectedVersion = 0 }, review.ErrConflict},
	} {
		in := valid()
		tc.edit(&in)
		if _, _, err := view.Admit(in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	open := ViewSplit(north, ReviewEntry{Sequence: 3, State: review.InReview, Company: "5001"}, nil)
	in := valid()
	in.ExpectedVersion = 0
	if _, _, err := open.Admit(in); !errors.Is(err, review.ErrConflict) {
		t.Error("an amount that nobody approved was divided", err)
	}
	fresh := ViewSplit(north, approvedHead(3, "5001"), nil)
	if _, _, err := fresh.Admit(SplitInput{ExpectedSequence: 3, Dimension: SplitEnd, Reason: "Nothing to end"}); !errors.Is(err, review.ErrConflict) {
		t.Error("a split that does not exist was ended", err)
	}
}

// B-BR-EMP-801: the panel offers equal parts. Both sides read these vectors, so
// the allocator of BR-MONEY-007 and the screen give each centavo to one place.
func TestEqualPartsFollowTheAllocator(t *testing.T) {
	raw, err := os.ReadFile("../../../../../contracts/testdata/enterprise/expense/split-equal-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Amount string   `json:"amount_centavos"`
		Parts  []string `json:"parts"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil || len(vectors) < 5 {
		t.Fatal("vectors", len(vectors), err)
	}
	for _, v := range vectors {
		total, err := strconv.ParseInt(v.Amount, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		lines := make([]orgvalue.Line, len(v.Parts))
		weight := int64(1)
		for i := range lines {
			lines[i] = orgvalue.Line{Order: int64(i), Weight: &weight}
		}
		got, err := orgvalue.Allocate(&total, lines)
		if err != nil {
			t.Fatal(v.Amount, err)
		}
		for _, part := range got.Parts {
			if strconv.FormatInt(part.Centavos, 10) != v.Parts[part.Order] {
				t.Errorf("%s in %d: part %d is %d, want %s", v.Amount, len(v.Parts), part.Order, part.Centavos, v.Parts[part.Order])
			}
		}
	}
}
