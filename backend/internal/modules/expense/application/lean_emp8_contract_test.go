package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	orgvalue "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgvalue/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are contracts/lean/Abastevo/Rules/Emp8Split.lean, Emp8Category.lean and Emp8Payable.lean.

// emp8ID is the identifier of a number. Zero stands for a text that is none.
func emp8ID(n int64) string {
	if n == 0 {
		return "none"
	}
	return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
}

func emp8Number(id string) int64 {
	n, _ := strconv.ParseInt(id[strings.LastIndex(id, "-")+1:], 10, 64)
	return n
}

// emp8Refusal names an answer. The two refusals of a day are also invalid, so they come first.
func emp8Refusal(t *testing.T, err error) string {
	t.Helper()
	for _, known := range []struct {
		err  error
		name string
	}{
		{ErrDayAfterToday, "AFTER_TODAY"}, {ErrDayTooEarly, "TOO_EARLY"}, {review.ErrInvalid, "INVALID"},
		{review.ErrConflict, "CONFLICT"}, {ErrNotFound, "NOT_FOUND"},
	} {
		if errors.Is(err, known.err) {
			return known.name
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

type emp8Head struct {
	Sequence int64
	State    review.State
	Company  int64
	Approved *int64
}

func (h emp8Head) entry() ReviewEntry {
	e := ReviewEntry{ReviewStatus: ReviewStatus{Sequence: h.Sequence, State: h.State},
		Amounts: Amounts{Company: strconv.FormatInt(h.Company, 10)}}
	if h.Approved != nil {
		e.Approved = strconv.FormatInt(*h.Approved, 10)
	}
	return e
}

type emp8Version struct {
	Sequence  int64
	Dimension string
}

func emp8View(h emp8Head, versions []emp8Version) SplitView {
	var stored []SplitVersion
	for i, v := range versions {
		stored = append(stored, NewSplitVersion(v.Sequence, SplitVersion{
			Version: int64(i + 1), Dimension: v.Dimension}))
	}
	return ViewSplit(emp8ID(1), h.entry(), stored)
}

func TestLeanEmp8SplitView(t *testing.T) {
	type in struct {
		Head     emp8Head
		Versions []emp8Version
	}
	type out struct {
		Amount   string `json:"amount"`
		Version  int64  `json:"version"`
		InEffect []bool `json:"in_effect"`
	}
	leancontract.Replay(t, "emp8/split-view", func(c in) out {
		view := emp8View(c.Head, c.Versions)
		got := out{Amount: view.Amount, Version: view.Version, InEffect: []bool{}}
		for _, v := range view.Versions {
			got.InEffect = append(got.InEffect, v.InEffect)
		}
		return got
	})
}

func TestLeanEmp8SplitAdmit(t *testing.T) {
	type in struct {
		Head     emp8Head
		Versions []emp8Version
		Command  struct {
			Sequence, Version int64
			Dimension         string
			Reason            int
			Parts             [][2]int64
		}
	}
	type out struct {
		Refused  string  `json:"refused"`
		Total    int64   `json:"total"`
		Parts    []int64 `json:"parts"`
		InEffect bool    `json:"in_effect"`
	}
	leancontract.Replay(t, "emp8/split-admit", func(c in) out {
		view := emp8View(c.Head, c.Versions)
		input := SplitInput{ExpectedSequence: c.Command.Sequence, ExpectedVersion: c.Command.Version,
			Dimension: c.Command.Dimension, Reason: strings.Repeat("é", c.Command.Reason)}
		for _, part := range c.Command.Parts {
			input.Parts = append(input.Parts, SplitPart{TargetID: emp8ID(part[0]),
				Amount: strconv.FormatInt(part[1], 10)})
		}
		total, parts, err := view.Admit(input)
		got := out{Refused: emp8Refusal(t, err), Total: total, Parts: append([]int64{}, parts...)}
		versions := c.Versions
		if err == nil {
			versions = append(slices.Clone(versions), emp8Version{c.Head.Sequence, input.Dimension})
		}
		got.InEffect = emp8View(c.Head, versions).inEffect()
		return got
	})
}

// The panel offers equal parts; TestEqualPartsFollowTheAllocator ties it to the same allocator.
func TestLeanEmp8SplitEqual(t *testing.T) {
	type in struct{ Total, Places int64 }
	leancontract.Replay(t, "emp8/split-equal", func(c in) []int64 {
		lines, weight := make([]orgvalue.Line, c.Places), int64(1)
		for i := range lines {
			lines[i] = orgvalue.Line{Order: int64(i), Weight: &weight}
		}
		got, err := orgvalue.Allocate(&c.Total, lines)
		if err != nil {
			t.Fatal(err)
		}
		parts := make([]int64, 0, c.Places)
		for _, p := range got.Parts {
			parts = append(parts, p.Centavos)
		}
		return parts
	})
}

func TestLeanEmp8CategoryName(t *testing.T) {
	type in struct{ Raw string }
	type out struct{ Refused, Name string }
	leancontract.Replay(t, "emp8/category-name", func(c in) out {
		name, err := CategoryName(c.Raw)
		return out{emp8Refusal(t, err), name}
	})
}

type emp8Category struct {
	Version        int64
	Category, Name string
	Active         bool
}

func TestLeanEmp8CategoryOrder(t *testing.T) {
	type in struct {
		Last  emp8Category
		Order struct {
			Action         string
			Named          bool
			Seen           int64
			Category, Name string
		}
	}
	type out struct {
		Refused string
		Next    emp8Category
	}
	leancontract.Replay(t, "emp8/category-order", func(c in) out {
		last := CompanyCategory{ID: washing, Version: c.Last.Version, Category: c.Last.Category, Name: c.Last.Name,
			State: CategoryActive}
		if !c.Last.Active {
			last.State = CategoryRetired
		}
		order := CategoryInput{Command: c.Order.Action, ExpectedVersion: c.Order.Seen, Category: c.Order.Category,
			Name: c.Order.Name}
		if c.Order.Named {
			order.ID = washing
		}
		next, err := order.Next(last)
		if err != nil && next != (CompanyCategory{}) {
			t.Errorf("%+v: a refusal answers a category %+v", c, next)
		}
		return out{emp8Refusal(t, err), emp8Category{next.Version, next.Category, next.Name,
			next.State == CategoryActive}}
	})
}

type emp8Choice struct {
	Sequence int64
	Category string
	Chosen   *[2]int64
}

type emp8Situation struct {
	History []string
	Choices []emp8Choice
}

func (s emp8Situation) view() CategoryView {
	var history []ReviewEntry
	for i, c := range s.History {
		history = append(history, ReviewEntry{ReviewStatus: ReviewStatus{Sequence: int64(i + 1)},
			Amounts: Amounts{Category: c}})
	}
	var choices []CategoryChoice
	for i, c := range s.Choices {
		choice := CategoryChoice{Revision: int64(i + 1), Category: c.Category}
		if c.Chosen != nil {
			choice.ID, choice.Version, choice.Name = emp8ID(c.Chosen[0]), c.Chosen[1], "Lavagem"
		}
		choices = append(choices, NewCategoryChoice(c.Sequence, choice))
	}
	return ViewCategory(emp8ID(9), history, choices)
}

func TestLeanEmp8CategoryView(t *testing.T) {
	type out struct {
		Revision int64  `json:"revision"`
		InEffect []bool `json:"in_effect"`
	}
	leancontract.Replay(t, "emp8/category-view", func(c emp8Situation) out {
		view := c.view()
		got := out{Revision: view.Revision, InEffect: []bool{}}
		for _, choice := range view.Choices {
			got.InEffect = append(got.InEffect, choice.InEffect)
		}
		return got
	})
}

func TestLeanEmp8CategoryChoice(t *testing.T) {
	type in struct {
		emp8Situation
		Pick struct {
			Sequence, Revision, Version int64
			Category                    *int64
		}
		Wanted *struct {
			ID, Version int64
			Category    string
			Active      bool
		}
	}
	type out struct {
		Refused  string
		Revision int64
		Category string
		Chosen   *[2]int64
	}
	leancontract.Replay(t, "emp8/category-choice", func(c in) out {
		pick := ChoiceInput{ExpectedSequence: c.Pick.Sequence, ExpectedRevision: c.Pick.Revision,
			CategoryID: NoCategory, CategoryVersion: c.Pick.Version}
		if c.Pick.Category != nil {
			pick.CategoryID = emp8ID(*c.Pick.Category)
		}
		var wanted CompanyCategory
		if w := c.Wanted; w != nil {
			wanted = CompanyCategory{ID: emp8ID(w.ID), Version: w.Version, Category: w.Category,
				Name: "Lavagem completa", State: CategoryActive}
			if !w.Active {
				wanted.State = CategoryRetired
			}
		}
		next, err := c.view().Admit(pick, wanted)
		got := out{Refused: emp8Refusal(t, err), Revision: next.Revision, Category: next.Category}
		if next.ID != "" {
			got.Chosen = &[2]int64{emp8Number(next.ID), next.Version}
			if next.Name != wanted.Name {
				t.Errorf("%+v stores another name: %q", c, next.Name)
			}
		}
		return got
	})
}

// emp8Day writes the day with this number; day 1 is 2000-01-01. Nothing is a text that is no day.
func emp8Day(n *int64) string {
	if n == nil {
		return "2026-02-30"
	}
	return time.Date(2000, 1, int(*n), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func TestLeanEmp8DayLimits(t *testing.T) {
	type in struct {
		First, Today int64
		Day          *int64
	}
	leancontract.Replay(t, "emp8/day-limits", func(c in) string {
		return emp8Refusal(t, admitDay(emp8Day(&c.First), emp8Day(c.Day), emp8Day(&c.Today)))
	})
}

func TestLeanEmp8PayableState(t *testing.T) {
	type in struct {
		Owed, Paid int64
		Cancelled  bool
	}
	leancontract.Replay(t, "emp8/payable-state", func(c in) string {
		return string(StateOfPayable(c.Owed, c.Paid, c.Cancelled))
	})
}

// emp8Book gives the facts of the view org_payables: what is paid is payments less reversals, a cancelled payable owes
// zero.
type emp8Book []PayableEntry

func (b emp8Book) facts(cost, first, today int64) PayableFacts {
	f := PayableFacts{Owed: cost, Revision: int64(len(b)), FirstDay: emp8Day(&first), Today: emp8Day(&today),
		Entries: b}
	for _, e := range b {
		amount, _ := strconv.ParseInt(e.Amount, 10, 64)
		switch e.Kind {
		case PayablePayment:
			f.Paid += amount
		case PayableReversal:
			f.Paid -= amount
		case PayableCancellation:
			f.Cancelled, f.Owed = true, 0
		}
	}
	return f
}

func TestLeanEmp8PayableLife(t *testing.T) {
	type command struct {
		Cost, First, Today, Seen, Amount, Undoes int64
		Kind                                     PayableKind
		Day                                      *int64
		Method                                   string
		Note                                     int
	}
	type after struct {
		Owed, Paid int64
		State      string
	}
	type answer struct {
		Refused string
		Amount  int64
		After   after
	}
	type in struct{ Commands []command }
	leancontract.Replay(t, "emp8/payable-life", func(c in) []answer {
		book, told := emp8Book{{ID: emp8ID(1), Kind: PayableRecorded}}, []answer{}
		for _, w := range c.Commands {
			input := PayableInput{Kind: w.Kind, Revision: w.Seen, Amount: strconv.FormatInt(w.Amount, 10),
				PaidOn: emp8Day(w.Day), Method: w.Method,
				Note: strings.Repeat("a", w.Note), ReversedID: emp8ID(w.Undoes)}
			amount, err := book.facts(w.Cost, w.First, w.Today).Admit(input)
			if err == nil {
				entry := PayableEntry{ID: emp8ID(int64(len(book) + 1)), Kind: w.Kind,
					Amount: strconv.FormatInt(amount, 10)}
				if w.Kind == PayableReversal {
					entry.ReversedID = input.ReversedID
				}
				book = append(book, entry)
			}
			now := book.facts(w.Cost, w.First, w.Today)
			told = append(told, answer{emp8Refusal(t, err), amount, after{now.Owed, now.Paid,
				string(StateOfPayable(now.Owed, now.Paid, now.Cancelled))}})
		}
		return told
	})
}

func TestLeanEmp8PayableRecord(t *testing.T) {
	type in struct {
		Supplier          bool
		Found, Taken, Sum int64
		Expenses          []int64
		Amount            int64
		Document          int
		Due               json.RawMessage
	}
	type out struct {
		Refused string
		Amount  int64
	}
	leancontract.Replay(t, "emp8/payable-record", func(c in) out {
		input := PayableInput{Kind: PayableRecorded, SupplierID: emp8ID(1), Document: strings.Repeat("9", c.Document),
			Amount: strconv.FormatInt(c.Amount, 10)}
		for _, n := range c.Expenses {
			input.ExpenseIDs = append(input.ExpenseIDs, emp8ID(n))
		}
		var day int64
		if json.Unmarshal(c.Due, &day) == nil {
			input.DueOn = emp8Day(&day)
		} else if err := json.Unmarshal(c.Due, &input.DueOn); err != nil {
			t.Fatal(err)
		}
		amount, err := PayableFacts{Supplier: c.Supplier, Found: c.Found, Taken: c.Taken, Sum: c.Sum}.Admit(input)
		return out{emp8Refusal(t, err), amount}
	})
}
