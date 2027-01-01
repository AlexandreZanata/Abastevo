package site

import (
	"errors"
	"testing"
)

const (
	a = "11111111-1111-4111-8111-111111111111"
	b = "22222222-2222-4222-8222-222222222222"
	c = "33333333-3333-4333-8333-333333333333"
	x = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	y = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

var (
	all  = Reach{All: true}
	old  = Reach{Default: true}
	open = func(id string) Place { return Place{ID: id, Entity: x, Declared: true} }
)

func directory(t *testing.T, home string, reach Reach, places ...Place) Directory {
	t.Helper()
	d, err := New(places, home, reach)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSelect(t *testing.T) {
	gone, kept := Place{ID: c, Entity: x}, Place{ID: c, Entity: x, Used: true}
	for name, v := range map[string]struct {
		d         Directory
		requested string
		key       string
		err       error
	}{
		"nothing declared":                 {directory(t, "", all), "", Default, nil},
		"nothing declared, old client":     {directory(t, "", old), "", Default, nil},
		"nothing declared, scoped member":  {directory(t, "", Reach{IDs: []string{a}}), "", "", ErrUnknown},
		"nothing declared, unknown":        {directory(t, "", all), a, "", ErrUnknown},
		"one, omitted":                     {directory(t, "", all, open(a)), "", Default, nil},
		"one, named":                       {directory(t, "", all, open(a)), a, Default, nil},
		"one, scoped to it":                {directory(t, "", Reach{IDs: []string{a}}, open(a)), "", Default, nil},
		"one, scoped elsewhere":            {directory(t, "", Reach{IDs: []string{b}}, open(a)), "", "", ErrUnknown},
		"withdrawn without postings":       {directory(t, a, all, open(a), gone), "", Default, nil},
		"withdrawn with postings":          {directory(t, a, all, open(a), kept), "", "", ErrRequired},
		"two, omitted":                     {directory(t, a, all, open(a), open(b)), "", "", ErrRequired},
		"two, omitted by an old client":    {directory(t, a, old, open(a), open(b)), "", "", ErrRequired},
		"two, default":                     {directory(t, a, all, open(a), open(b)), a, Default, nil},
		"two, other":                       {directory(t, a, all, open(a), open(b)), b, b, nil},
		"two, undecided":                   {directory(t, "", all, open(a), open(b)), b, "", ErrUndecided},
		"undecided hides the other one":    {directory(t, "", Reach{IDs: []string{a}}, open(a), open(b)), b, "", ErrUnknown},
		"scoped to the other one":          {directory(t, a, Reach{IDs: []string{b}}, open(a), open(b)), a, "", ErrUnknown},
		"scoped, own":                      {directory(t, a, Reach{IDs: []string{b}}, open(a), open(b)), b, b, nil},
		"old client names the default":     {directory(t, a, old, open(a), open(b)), a, Default, nil},
		"old client names a later one":     {directory(t, a, old, open(a), open(b)), b, "", ErrUnknown},
		"the storage key is not a request": {directory(t, a, all, open(a), open(b)), Default, "", ErrUnknown},
		"the sum is not an establishment":  {directory(t, a, all, open(a), open(b)), Company, "", ErrUnknown},
	} {
		if key, err := v.d.Select(v.requested); key != v.key || !errors.Is(err, v.err) {
			t.Errorf("%s: %q %v", name, key, err)
		}
	}
}

func TestRecordsFollowTheirEstablishment(t *testing.T) {
	d := directory(t, a, Reach{IDs: []string{b}}, open(a), open(b))
	for _, v := range []struct {
		key, requested string
		want           error
	}{{b, "", nil}, {b, b, nil}, {b, a, ErrUnknown}, {Default, "", ErrUnknown}, {Default, a, ErrUnknown}, {c, "", ErrUnknown}, {"", "", ErrUnknown}} {
		if err := d.Record(v.key, v.requested); !errors.Is(err, v.want) {
			t.Error(v, err)
		}
	}
	// A record is never ambiguous for a person who sees the whole company.
	undecided := directory(t, "", all, open(a), open(b))
	if err := undecided.Record(Default, ""); err != nil {
		t.Error(err)
	}
	if err := undecided.Record(Default, a); !errors.Is(err, ErrUndecided) {
		t.Error("guessed the default establishment", err)
	}
	if errors.Is(d.Whole(), nil) || undecided.Whole() != nil || directory(t, a, old, open(a)).Whole() == nil {
		t.Error("company total")
	}
}

func TestDefaultIsNamedOnce(t *testing.T) {
	if got := directory(t, "", all, open(a)).Pin(); got != a {
		t.Error(got)
	}
	for _, d := range []Directory{directory(t, "", all), directory(t, a, all, open(a)), directory(t, "", all, open(a), open(b)),
		directory(t, "", all, Place{ID: a, Entity: x, Used: true})} {
		if d.Pin() != "" {
			t.Error("pinned", d)
		}
	}
	two := directory(t, "", all, open(a), open(b))
	if two.Choose(b) != nil || !errors.Is(two.Choose(c), ErrUnknown) || !errors.Is(directory(t, a, all, open(a), open(b)).Choose(b), ErrDecided) ||
		!errors.Is(directory(t, "", Reach{IDs: []string{a, b}}, open(a), open(b)).Choose(a), ErrWhole) {
		t.Error("choice")
	}
}

// B-BR-FIS-208. A new branch never widens an old grant.
func TestGrantNamesItsEstablishments(t *testing.T) {
	one, two := directory(t, "", all, open(a)), directory(t, a, all, open(a), open(b))
	for name, v := range map[string]struct {
		d    Directory
		ids  []string
		want error
	}{
		"nothing declared": {directory(t, "", all), nil, nil}, "one, omitted": {one, nil, nil}, "one, named": {one, []string{a}, nil},
		"two, omitted": {two, nil, ErrRequired}, "two, named": {two, []string{b, a}, nil}, "two, one unknown": {two, []string{a, c}, ErrUnknown},
		"undecided": {directory(t, "", all, open(a), open(b)), []string{a}, ErrUndecided}, "the sum": {two, []string{Company}, ErrUnknown},
	} {
		if err := v.d.Grant(v.ids); !errors.Is(err, v.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestExchangeAndWithdrawal(t *testing.T) {
	closed, foreign := Place{ID: c, Entity: x, Used: true}, Place{ID: c, Entity: y, Declared: true}
	d := directory(t, a, all, open(a), open(b), closed)
	if d.Exchange(Default, b) != nil || d.Exchange(b, Default) != nil || d.Exchange(c, b) != nil {
		t.Error("transfer refused")
	}
	if !errors.Is(d.Exchange(b, c), ErrClosed) || !errors.Is(d.Exchange(b, b), ErrPair) || !errors.Is(d.Exchange(Default, a), ErrPair) ||
		!errors.Is(directory(t, a, all, open(a), foreign).Exchange(Default, c), ErrPair) || !errors.Is(directory(t, "", all).Exchange(Default, b), ErrPair) {
		t.Error("transfer accepted")
	}
	if d.Open(Default) != nil || !errors.Is(d.Open(c), ErrClosed) || directory(t, "", all).Open(Default) != nil {
		t.Error("open")
	}
	if got := directory(t, a, Reach{IDs: []string{a}}, open(a), open(b)).Visible(); len(got) != 1 || got[0].ID != a {
		t.Error(got)
	}
	if len(d.Visible()) != 3 || len(directory(t, a, old, open(a), open(b)).Visible()) != 1 {
		t.Error("visible")
	}
}

func TestDirectoryRejectsCorruptFacts(t *testing.T) {
	for _, places := range [][]Place{{open(a), open(a)}, {open(Default)}, {{ID: a, Declared: true}}} {
		if _, err := New(places, "", all); err == nil {
			t.Error(places)
		}
	}
	if _, err := New([]Place{open(a)}, b, all); err == nil {
		t.Error("lost the default establishment")
	}
}
