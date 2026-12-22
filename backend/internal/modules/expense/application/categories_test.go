package application

import (
	"errors"
	"strings"
	"testing"

	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	washing = "7b0e2a54-0000-4000-8000-000000003301"
	tyres   = "7b0e2a54-0000-4000-8000-000000003302"
)

func TestCategoryName(t *testing.T) {
	for raw, want := range map[string]string{
		"Lavagem": "Lavagem", "  Lavagem \u00a0 completa ": "Lavagem completa", "Água": "Água", strings.Repeat("é", 60): strings.Repeat("é", 60),
	} {
		if got, err := CategoryName(raw); err != nil || got != want {
			t.Errorf("%q: %q %v", raw, got, err)
		}
	}
	for name, raw := range map[string]string{
		"empty": "", "spaces": " \u00a0 ", "61 characters": strings.Repeat("é", 61), "control": "Lava\x00gem", "new line": "Lava\ngem", "invisible": "Lava\u200bgem",
		"direction": "Lava\u202egem", "decomposed": "A\u0301gua", "invalid text": "Lava\xffgem",
	} {
		if got, err := CategoryName(raw); !errors.Is(err, review.ErrInvalid) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

// B-BR-EMP-810, 811.
func TestCategoryVersions(t *testing.T) {
	first, err := CategoryInput{Command: CategoryCreate, Category: "OTHER", Name: " Lavagem "}.Next(CompanyCategory{})
	if err != nil || first != (CompanyCategory{Version: 1, Category: "OTHER", Name: "Lavagem", State: CategoryActive}) {
		t.Fatal(first, err)
	}
	first.ID = washing
	second, err := CategoryInput{Command: CategoryRename, ID: washing, ExpectedVersion: 1, Name: "Lavagem completa"}.Next(first)
	if err != nil || second.Version != 2 || second.Name != "Lavagem completa" || second.Category != "OTHER" || second.State != CategoryActive {
		t.Fatal(second, err)
	}
	retired, err := CategoryInput{Command: CategoryRetire, ID: washing, ExpectedVersion: 2}.Next(second)
	if err != nil || retired.Version != 3 || retired.Name != "Lavagem completa" || retired.State != CategoryRetired {
		t.Fatal(retired, err)
	}
	for name, c := range map[string]struct {
		last CompanyCategory
		in   CategoryInput
		want error
	}{
		"unknown fixed category": {CompanyCategory{}, CategoryInput{Command: CategoryCreate, Category: "WASH", Name: "Lavagem"}, review.ErrInvalid},
		"fuel is not one":        {CompanyCategory{}, CategoryInput{Command: CategoryCreate, Category: FuelCategory, Name: "Aditivo"}, review.ErrInvalid},
		"no fixed category":      {CompanyCategory{}, CategoryInput{Command: CategoryCreate, Name: "Lavagem"}, review.ErrInvalid},
		"new with a version":     {CompanyCategory{}, CategoryInput{Command: CategoryCreate, Category: "OTHER", Name: "Lavagem", ExpectedVersion: 1}, review.ErrInvalid},
		"new with an identifier": {CompanyCategory{}, CategoryInput{Command: CategoryCreate, Category: "OTHER", Name: "Lavagem", ID: washing}, review.ErrInvalid},
		"other fixed category":   {first, CategoryInput{Command: CategoryRename, ID: washing, ExpectedVersion: 1, Name: "Lava", Category: "TOLL"}, review.ErrInvalid},
		"same name":              {first, CategoryInput{Command: CategoryRename, ID: washing, ExpectedVersion: 1, Name: "Lavagem "}, review.ErrInvalid},
		"retire with a name":     {first, CategoryInput{Command: CategoryRetire, ID: washing, ExpectedVersion: 1, Name: "Lava"}, review.ErrInvalid},
		"stale":                  {second, CategoryInput{Command: CategoryRename, ID: washing, ExpectedVersion: 1, Name: "Lava"}, review.ErrConflict},
		"stale after the end":    {retired, CategoryInput{Command: CategoryRename, ID: washing, ExpectedVersion: 2, Name: "Lava"}, review.ErrConflict},
		"rename a retired one":   {retired, CategoryInput{Command: CategoryRename, ID: washing, ExpectedVersion: 3, Name: "Lava"}, review.ErrInvalid},
		"retire a retired one":   {retired, CategoryInput{Command: CategoryRetire, ID: washing, ExpectedVersion: 3}, review.ErrInvalid},
		"unknown command":        {first, CategoryInput{Command: "RESTORE", ID: washing, ExpectedVersion: 1}, review.ErrInvalid},
		"no version":             {first, CategoryInput{Command: CategoryRetire, ID: washing}, review.ErrInvalid},
	} {
		if got, err := c.in.Next(c.last); !errors.Is(err, c.want) || got != (CompanyCategory{}) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func entries(categories ...string) (history []ReviewEntry) {
	for i, c := range categories {
		history = append(history, ReviewEntry{ReviewStatus: ReviewStatus{Sequence: int64(i + 1)}, Amounts: Amounts{Category: c}})
	}
	return history
}

// B-BR-EMP-813: another fixed category ends the choice for good.
func TestCategoryInEffect(t *testing.T) {
	chosen := NewCategoryChoice(2, CategoryChoice{Revision: 1, Category: "OTHER", ID: washing, Version: 1, Name: "Lavagem"})
	for name, c := range map[string]struct {
		history []string
		want    bool
	}{
		"same entry":            {[]string{"OTHER", "OTHER"}, true},
		"approved later":        {[]string{"OTHER", "OTHER", "OTHER"}, true},
		"other before":          {[]string{"TOLL", "OTHER"}, true},
		"sent again as another": {[]string{"OTHER", "OTHER", "TOLL"}, false},
		"and back":              {[]string{"OTHER", "OTHER", "TOLL", "OTHER"}, false},
	} {
		view := ViewCategory(tyres, entries(c.history...), []CategoryChoice{chosen})
		if view.Choices[0].InEffect != c.want || view.Revision != 1 || view.Category != c.history[len(c.history)-1] || view.Sequence != int64(len(c.history)) {
			t.Errorf("%s: %+v", name, view)
		}
	}
	removed := ViewCategory(tyres, entries("OTHER", "OTHER"), []CategoryChoice{chosen, NewCategoryChoice(2, CategoryChoice{Revision: 2, Category: "OTHER"})})
	if removed.Choices[0].InEffect || removed.Choices[1].InEffect || removed.Revision != 2 {
		t.Error("removed", removed)
	}
}

// B-BR-EMP-812.
func TestCategoryChoiceAdmission(t *testing.T) {
	active := CompanyCategory{ID: washing, Version: 2, Category: "OTHER", Name: "Lavagem", State: CategoryActive}
	empty := ViewCategory(tyres, entries("OTHER", "OTHER"), nil)
	chosen := ViewCategory(tyres, entries("OTHER", "OTHER"), []CategoryChoice{NewCategoryChoice(2, CategoryChoice{Revision: 1, Category: "OTHER", ID: washing, Version: 1, Name: "Lava"})})
	ended := ViewCategory(tyres, entries("OTHER", "OTHER", "TOLL"), []CategoryChoice{NewCategoryChoice(2, CategoryChoice{Revision: 1, Category: "OTHER", ID: washing, Version: 2, Name: "Lavagem"})})
	if got, err := empty.Admit(ChoiceInput{2, 0, washing, 2}, active); err != nil || got.Revision != 1 || got.ID != washing || got.Version != 2 || got.Name != "Lavagem" || got.Category != "OTHER" {
		t.Fatal("first", got, err)
	}
	if got, err := chosen.Admit(ChoiceInput{2, 1, washing, 2}, active); err != nil || got.Revision != 2 || got.Name != "Lavagem" {
		t.Fatal("the new name of the same category", got, err)
	}
	if got, err := chosen.Admit(ChoiceInput{2, 1, NoCategory, 0}, CompanyCategory{}); err != nil || got.Revision != 2 || got.ID != "" || got.Category != "OTHER" {
		t.Fatal("remove", got, err)
	}
	retired, foreign, newest := active, active, active
	retired.State, foreign.Category = CategoryRetired, "TOLL"
	newest.Version = 1
	for name, c := range map[string]struct {
		view   CategoryView
		in     ChoiceInput
		wanted CompanyCategory
		want   error
	}{
		"stale review":              {empty, ChoiceInput{1, 0, washing, 2}, active, review.ErrConflict},
		"stale choice":              {chosen, ChoiceInput{2, 0, washing, 2}, active, review.ErrConflict},
		"renamed in between":        {empty, ChoiceInput{2, 0, washing, 1}, active, review.ErrConflict},
		"retired":                   {empty, ChoiceInput{2, 0, washing, 2}, retired, review.ErrInvalid},
		"other fixed category":      {empty, ChoiceInput{2, 0, washing, 2}, foreign, review.ErrInvalid},
		"not of the company":        {empty, ChoiceInput{2, 0, tyres, 1}, CompanyCategory{}, review.ErrInvalid},
		"the same again":            {chosen, ChoiceInput{2, 1, washing, 1}, newest, review.ErrInvalid},
		"nothing to remove":         {empty, ChoiceInput{2, 0, NoCategory, 0}, CompanyCategory{}, review.ErrConflict},
		"remove what already ended": {ended, ChoiceInput{3, 1, NoCategory, 0}, CompanyCategory{}, review.ErrConflict},
		"remove with a version":     {chosen, ChoiceInput{2, 1, NoCategory, 1}, CompanyCategory{}, review.ErrInvalid},
		"without a version":         {empty, ChoiceInput{2, 0, washing, 0}, active, review.ErrInvalid},
		"not an identifier":         {empty, ChoiceInput{2, 0, "Lavagem", 1}, active, review.ErrInvalid},
	} {
		if got, err := c.view.Admit(c.in, c.wanted); !errors.Is(err, c.want) || got != (CategoryChoice{}) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}
