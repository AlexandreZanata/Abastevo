package site

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model numbers the names. Negative ones are the texts that are not an establishment.
func fis3Name(n int64) string {
	switch n {
	case 0:
		return ""
	case -1:
		return Company
	case -2:
		return Default
	case -3:
		return "malformed"
	}
	return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
}

func fis3Number(t *testing.T, name string) int64 {
	t.Helper()
	for n := int64(-3); n < 100; n++ {
		if fis3Name(n) == name {
			return n
		}
	}
	t.Fatal("unknown name", name)
	return 0
}

func fis3Refused(t *testing.T, err error) string {
	t.Helper()
	for name, want := range map[string]error{"required": ErrRequired, "undecided": ErrUndecided, "unknown": ErrUnknown,
		"closed": ErrClosed, "decided": ErrDecided, "whole": ErrWhole, "pair": ErrPair} {
		if errors.Is(err, want) {
			return name
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

func TestLeanContractDirectory(t *testing.T) {
	type in struct {
		Places []struct {
			ID, Entity     int64
			Declared, Used bool
		}
		Home         int64
		All, Default bool
		IDs, Names   []int64
		Lists        [][]int64
	}
	type out struct {
		Refused                                       string
		Identity, Visible                             []int64
		Decided                                       bool
		Pin                                           int64
		Whole                                         string
		Select, Record, Open, Choose, Exchange, Grant []string
	}
	named := func(numbers []int64) (names []string) {
		for _, n := range numbers {
			names = append(names, fis3Name(n))
		}
		return names
	}
	leancontract.Replay(t, "fis3/directory", func(c in) out {
		var places []Place
		for _, p := range c.Places {
			place := Place{ID: fis3Name(p.ID), Declared: p.Declared, Used: p.Used}
			if p.Entity != 0 {
				place.Entity = "entity-" + strconv.FormatInt(p.Entity, 10)
			}
			places = append(places, place)
		}
		d, err := New(places, fis3Name(c.Home), Reach{All: c.All, Default: c.Default, IDs: named(c.IDs)})
		if err != nil {
			return out{Refused: fis3Refused(t, err)}
		}
		names := named(c.Names)
		o := out{Decided: d.Decided(), Pin: fis3Number(t, d.Pin()), Whole: fis3Refused(t, d.Whole()), Visible: []int64{}}
		for _, p := range d.Visible() {
			o.Visible = append(o.Visible, fis3Number(t, p.ID))
		}
		for _, a := range names {
			o.Identity = append(o.Identity, fis3Number(t, d.Identity(a)))
			key, err := d.Select(a)
			answer := fis3Refused(t, err)
			if err == nil {
				answer = strconv.FormatInt(fis3Number(t, key), 10)
			}
			o.Select = append(o.Select, answer)
			o.Open = append(o.Open, fis3Refused(t, d.Open(a)))
			o.Choose = append(o.Choose, fis3Refused(t, d.Choose(a)))
			for _, b := range names {
				o.Record = append(o.Record, fis3Refused(t, d.Record(a, b)))
				o.Exchange = append(o.Exchange, fis3Refused(t, d.Exchange(a, b)))
			}
		}
		for _, list := range c.Lists {
			o.Grant = append(o.Grant, fis3Refused(t, d.Grant(named(list))))
		}
		return o
	})
}
