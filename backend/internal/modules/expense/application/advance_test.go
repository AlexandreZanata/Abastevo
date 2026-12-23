package application

import (
	"errors"
	"strings"
	"testing"

	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

func TestAdvanceStateIsDerived(t *testing.T) {
	for _, c := range []struct {
		given, open int64
		want        AdvanceState
	}{{50000, 50000, AdvancePaid}, {50000, 49999, AdvancePartiallyAccounted}, {50000, 1, AdvancePartiallyAccounted}, {50000, 0, AdvanceAccounted}, {0, 0, AdvanceCancelled}} {
		if got := StateOfAdvance(c.given, c.open); got != c.want {
			t.Errorf("given %d open %d: %s, want %s", c.given, c.open, got, c.want)
		}
	}
}

// B-BR-EMP-770..776: bounds of every entry of an advance.
func TestAdvanceAdmission(t *testing.T) {
	person := AdvanceFacts{Today: "2026-12-20", Active: true}
	// 500,00 given, 32,50 settled, 100,00 returned and that return undone.
	held := AdvanceFacts{Given: 50000, Open: 46750, Revision: 4, GivenOn: "2026-12-10", Today: "2026-12-20", Entries: []AdvanceEntry{
		{ID: "g", Kind: Given, Part: Given, Amount: "50000"}, {ID: "s", Kind: Settlement, Part: Settlement, Amount: "3250"},
		{ID: "r", Kind: Returned, Part: Returned, Amount: "10000"}, {ID: "u", Kind: AdvanceReversal, Part: Returned, Amount: "10000", ReversedID: "r"}}}
	unused := held
	unused.Open, unused.Entries = 50000, held.Entries[:1]
	of := func(f AdvanceFacts, change func(*AdvanceFacts)) AdvanceFacts { change(&f); return f }
	with := func(in AdvanceInput, change func(*AdvanceInput)) AdvanceInput { change(&in); return in }
	give := AdvanceInput{Kind: Given, Amount: "50000", Day: "2026-12-20", Method: "PIX", Note: "Trip to Santos"}
	settle := AdvanceInput{Kind: Settlement, Revision: 4, Amount: "46750", ExpenseID: "e", ExpenseRevision: 1}
	back := AdvanceInput{Kind: Returned, Revision: 4, Amount: "46750", Day: "2026-12-10", Method: "CASH"}
	undo := AdvanceInput{Kind: AdvanceReversal, Revision: 4, ReversedID: "s", Note: "Wrong toll"}
	for name, c := range map[string]struct {
		facts  AdvanceFacts
		in     AdvanceInput
		amount int64
		err    error
	}{
		"given today":                      {person, give, 50000, nil},
		"one centavo, long ago":            {person, with(give, func(i *AdvanceInput) { i.Amount, i.Day = "1", "2000-01-01" }), 1, nil},
		"given to oneself":                 {of(person, func(f *AdvanceFacts) { f.Own = true }), give, 0, review.ErrSelfApproval},
		"given to who left":                {of(person, func(f *AdvanceFacts) { f.Active = false }), give, 0, review.ErrInvalid},
		"given tomorrow":                   {person, with(give, func(i *AdvanceInput) { i.Day = "2026-12-21" }), 0, ErrDayAfterToday},
		"given in another century":         {person, with(give, func(i *AdvanceInput) { i.Day = "1999-12-31" }), 0, ErrDayTooEarly},
		"no such day":                      {person, with(give, func(i *AdvanceInput) { i.Day = "2026-11-31" }), 0, review.ErrInvalid},
		"no amount":                        {person, with(give, func(i *AdvanceInput) { i.Amount = "" }), 0, review.ErrInvalid},
		"zero":                             {person, with(give, func(i *AdvanceInput) { i.Amount = "0" }), 0, review.ErrInvalid},
		"negative":                         {person, with(give, func(i *AdvanceInput) { i.Amount = "-1" }), 0, review.ErrInvalid},
		"decimal":                          {person, with(give, func(i *AdvanceInput) { i.Amount = "10.5" }), 0, review.ErrInvalid},
		"unknown means":                    {person, with(give, func(i *AdvanceInput) { i.Method = "CHEQUE" }), 0, review.ErrInvalid},
		"no reason":                        {person, with(give, func(i *AdvanceInput) { i.Note = "" }), 0, review.ErrInvalid},
		"reason too long":                  {person, with(give, func(i *AdvanceInput) { i.Note = strings.Repeat("ç", 281) }), 0, review.ErrInvalid},
		"settles all":                      {held, settle, 46750, nil},
		"settles one centavo":              {held, with(settle, func(i *AdvanceInput) { i.Amount = "1" }), 1, nil},
		"settles one centavo more":         {held, with(settle, func(i *AdvanceInput) { i.Amount = "46751" }), 0, review.ErrInvalid},
		"settles nothing":                  {held, with(settle, func(i *AdvanceInput) { i.Amount = "0" }), 0, review.ErrInvalid},
		"settles no cost":                  {held, with(settle, func(i *AdvanceInput) { i.ExpenseID = "" }), 0, review.ErrInvalid},
		"stale":                            {held, with(settle, func(i *AdvanceInput) { i.Revision = 3 }), 0, review.ErrConflict},
		"own settlement":                   {of(held, func(f *AdvanceFacts) { f.Own = true }), settle, 0, review.ErrSelfApproval},
		"returns all on the first day":     {held, back, 46750, nil},
		"returns one centavo more":         {held, with(back, func(i *AdvanceInput) { i.Amount = "46751" }), 0, review.ErrInvalid},
		"returns before it was given":      {held, with(back, func(i *AdvanceInput) { i.Day = "2026-12-09" }), 0, ErrDayTooEarly},
		"returns tomorrow":                 {held, with(back, func(i *AdvanceInput) { i.Day = "2026-12-21" }), 0, ErrDayAfterToday},
		"returns by no means":              {held, with(back, func(i *AdvanceInput) { i.Method = "" }), 0, review.ErrInvalid},
		"who left still returns":           {held, with(back, func(i *AdvanceInput) { i.Amount = "5" }), 5, nil},
		"undoes a settlement":              {held, undo, 3250, nil},
		"undoes without a reason":          {held, with(undo, func(i *AdvanceInput) { i.Note = "" }), 0, review.ErrInvalid},
		"undoes twice":                     {held, with(undo, func(i *AdvanceInput) { i.ReversedID = "r" }), 0, review.ErrConflict},
		"undoes a reversal":                {held, with(undo, func(i *AdvanceInput) { i.ReversedID = "u" }), 0, ErrNotFound},
		"undoes nothing":                   {held, with(undo, func(i *AdvanceInput) { i.ReversedID = "z" }), 0, ErrNotFound},
		"undoes a giving in use":           {held, with(undo, func(i *AdvanceInput) { i.ReversedID = "g" }), 0, review.ErrConflict},
		"undoes a giving that is all open": {unused, with(undo, func(i *AdvanceInput) { i.ReversedID = "g" }), 50000, nil},
		"unknown kind":                     {held, AdvanceInput{Kind: "LOAN", Revision: 4}, 0, review.ErrInvalid},
	} {
		if amount, err := c.facts.Admit(c.in); amount != c.amount || !errors.Is(err, c.err) {
			t.Errorf("%s: %d %v, want %d %v", name, amount, err, c.amount, c.err)
		}
	}
}

// B-BR-EMP-846: only a real day outside its limits is named; every refusal is
// still an invalid entry for the callers that do not tell them apart.
func TestARefusedDayIsNamedAlone(t *testing.T) {
	for name, c := range map[string]struct {
		day  string
		want error
	}{
		"first day":      {"2026-12-10", nil},
		"today":          {"2026-12-20", nil},
		"tomorrow":       {"2026-12-21", ErrDayAfterToday},
		"the day before": {"2026-12-09", ErrDayTooEarly},
		"no such day":    {"2026-11-31", review.ErrInvalid},
		"empty":          {"", review.ErrInvalid},
		"not canonical":  {"2026-12-1", review.ErrInvalid},
	} {
		if err := admitDay("2026-12-10", c.day, "2026-12-20"); err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	for _, err := range []error{ErrDayAfterToday, ErrDayTooEarly} {
		if !errors.Is(err, review.ErrInvalid) {
			t.Error(err, "is not an invalid entry")
		}
	}
	facts := AdvanceFacts{Active: true, Today: "2026-12-20"}
	late := AdvanceInput{Kind: Given, Amount: "0", Day: "2026-12-21", Method: "PIX", Note: "Synthetic trip"}
	if _, err := facts.Admit(late); errors.Is(err, ErrDayAfterToday) || !errors.Is(err, review.ErrInvalid) {
		t.Error("a day was blamed for another mistake", err)
	}
}
