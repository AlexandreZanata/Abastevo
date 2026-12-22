package application

import (
	"errors"
	"strings"
	"testing"

	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

func TestKeepBothNeedsAnIndependentReviewerAndTheComparedVersions(t *testing.T) {
	const opened, similar = "756cf02c-c953-4d3b-bef0-477c69aaef9b", "09696a3b-57eb-4a4f-ba16-750f2bc0ea6d"
	person := func(id string) review.Identity { return review.Identity{Employees: []string{id}} }
	reviewer, author, driver := "7f086807-79c0-412a-8b54-4f0fa4983500", "7f086807-79c0-412a-8b54-4f0fa4983501", "7f086807-79c0-412a-8b54-4f0fa4983502"
	facts := func(by, benefits string) review.Facts {
		beneficiary := person(benefits)
		return review.Facts{Actor: person(reviewer), Author: person(by), Beneficiary: &beneficiary, Permitted: true}
	}
	view := ReviewView{ReviewItem: ReviewItem{ReviewStatus: ReviewStatus{Sequence: 2}, FuelingID: opened},
		Duplicates: []ReviewDuplicate{{FuelingID: similar, Revision: 3}}}
	decided := view
	decided.Duplicates = []ReviewDuplicate{{FuelingID: similar, Revision: 3, Decided: true, Reason: "Two trips"}}
	valid := DuplicateInput{ExpectedSequence: 2, OtherID: similar, OtherRevision: 3, Reason: "Two trips"}
	independent := facts(author, driver)
	for name, tc := range map[string]struct {
		view          ReviewView
		first, second review.Facts
		change        func(*DuplicateInput)
		want          error
	}{
		"accepted":            {view, independent, independent, func(*DuplicateInput) {}, nil},
		"no reason":           {view, independent, independent, func(i *DuplicateInput) { i.Reason = " " }, review.ErrReasonRequired},
		"long reason":         {view, independent, independent, func(i *DuplicateInput) { i.Reason = strings.Repeat("a", 281) }, review.ErrReasonRequired},
		"itself":              {view, independent, independent, func(i *DuplicateInput) { i.OtherID = opened }, review.ErrInvalid},
		"stale record":        {view, independent, independent, func(i *DuplicateInput) { i.ExpectedSequence = 1 }, review.ErrConflict},
		"stale pair":          {view, independent, independent, func(i *DuplicateInput) { i.OtherRevision = 2 }, review.ErrConflict},
		"unrelated":           {view, independent, independent, func(i *DuplicateInput) { i.OtherID = driver }, review.ErrConflict},
		"already decided":     {decided, independent, independent, func(*DuplicateInput) {}, review.ErrConflict},
		"wrote the record":    {view, facts(reviewer, driver), independent, func(*DuplicateInput) {}, review.ErrSelfApproval},
		"wrote the other":     {view, independent, facts(reviewer, driver), func(*DuplicateInput) {}, review.ErrSelfApproval},
		"drove the other one": {view, independent, facts(author, reviewer), func(*DuplicateInput) {}, review.ErrSelfApproval},
	} {
		t.Run(name, func(t *testing.T) {
			input := valid
			tc.change(&input)
			if err := CheckKeepBoth(tc.view, tc.first, tc.second, input); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}
