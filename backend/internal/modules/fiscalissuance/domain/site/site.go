// Package site decides which establishment of a company a Fiscal request may
// use (B-BR-FIS-200 through 209). It knows identifiers only, never a CNPJ.
package site

import (
	"errors"
	"slices"
)

// Default is the storage key of the default establishment. Postings recorded
// before the company had a choice carry it, and they are never rewritten.
const Default = "00000000-0000-0000-0000-000000000000"

// Company selects the sum of every establishment in the reads that allow it.
const Company = "ALL"

var (
	// ErrRequired refuses an omitted establishment once there is a choice.
	ErrRequired = errors.New("fiscal: establishment required")
	// ErrUndecided means that nobody chose the default establishment yet.
	ErrUndecided = errors.New("fiscal: default establishment not chosen")
	// ErrUnknown also covers an establishment outside the reach of the caller.
	ErrUnknown = errors.New("fiscal: establishment not found")
	ErrClosed  = errors.New("fiscal: establishment declaration withdrawn")
	ErrDecided = errors.New("fiscal: default establishment already chosen")
	ErrWhole   = errors.New("fiscal: authority over the whole company required")
	ErrPair    = errors.New("fiscal: establishments cannot exchange stock")
)

// Place is one declared establishment. Entity is an opaque key of its parent
// legal entity, equal for two declarations of the same one.
type Place struct {
	ID, Entity string
	Declared   bool
	// Used marks a withdrawn establishment that still has postings.
	Used bool
}

// Reach is what the caller may touch, proved in the same transaction.
type Reach struct {
	All bool
	// Default reaches the default establishment whichever it is. Only a client
	// grant without a list has it.
	Default bool
	IDs     []string
}

type Directory struct {
	places []Place
	home   string
	reach  Reach
}

func New(places []Place, home string, reach Reach) (Directory, error) {
	d := Directory{home: home, reach: reach}
	for _, p := range places {
		if p.ID == "" || p.ID == Default || p.Entity == "" || slices.ContainsFunc(d.places, func(q Place) bool { return q.ID == p.ID }) {
			return Directory{}, ErrUnknown
		}
		if p.Declared || p.Used || p.ID == home {
			d.places = append(d.places, p)
		}
	}
	if _, ok := d.place(home); home != "" && !ok {
		return Directory{}, ErrUnknown
	}
	return d, nil
}

func (d Directory) place(id string) (Place, bool) {
	i := slices.IndexFunc(d.places, func(p Place) bool { return p.ID == id })
	if i < 0 {
		return Place{}, false
	}
	return d.places[i], true
}

// Identity names the establishment behind a storage key. It is empty for the
// default key of a company that declared none or has not chosen yet.
func (d Directory) Identity(key string) string {
	if key != Default {
		return key
	}
	if d.home == "" && len(d.places) == 1 {
		return d.places[0].ID
	}
	return d.home
}

func (d Directory) covers(key string) bool {
	id := d.Identity(key)
	return d.reach.All || d.reach.Default && key == Default || id != "" && slices.Contains(d.reach.IDs, id)
}

// Select turns the requested establishment into its storage key.
func (d Directory) Select(requested string) (string, error) {
	key := Default
	if requested == "" {
		if len(d.places) > 1 {
			return "", ErrRequired
		}
	} else {
		if _, ok := d.place(requested); !ok {
			return "", ErrUnknown
		}
		if requested != d.Identity(Default) {
			key = requested
		}
	}
	if !d.covers(key) {
		return "", ErrUnknown
	}
	if requested != "" && !d.Decided() {
		return "", ErrUndecided
	}
	return key, nil
}

// Grant checks the establishments of a client. An omitted list means only the
// default one, so it is refused as soon as there is a choice.
func (d Directory) Grant(ids []string) error {
	if len(ids) == 0 {
		_, err := d.Select("")
		return err
	}
	for _, id := range ids {
		if _, err := d.Select(id); err != nil {
			return err
		}
	}
	return nil
}

// Record admits a command that names an earlier record. The requested
// establishment is optional and must then be the one of that record.
func (d Directory) Record(key, requested string) error {
	if key == "" || !d.covers(key) {
		return ErrUnknown
	}
	if requested == "" || requested == d.Identity(key) {
		return nil
	}
	if key == Default && !d.Decided() {
		return ErrUndecided
	}
	return ErrUnknown
}

// Whole admits the sum of every establishment.
func (d Directory) Whole() error {
	if !d.reach.All {
		return ErrWhole
	}
	return nil
}

// Open refuses new business in an establishment that was withdrawn.
func (d Directory) Open(key string) error {
	if id := d.Identity(key); id != "" {
		if p, ok := d.place(id); !ok || !p.Declared {
			return ErrClosed
		}
	}
	return nil
}

// Decided reports whether the default key has one meaning.
func (d Directory) Decided() bool { return d.home != "" || len(d.places) < 2 }

// Pin names the only declared establishment that no row records yet.
func (d Directory) Pin() string {
	if d.home != "" || len(d.places) != 1 || !d.places[0].Declared {
		return ""
	}
	return d.places[0].ID
}

// Choose checks the one-time choice of the default establishment.
func (d Directory) Choose(id string) error {
	if err := d.Whole(); err != nil {
		return err
	}
	p, ok := d.place(id)
	switch {
	case !ok:
		return ErrUnknown
	case d.home != "":
		return ErrDecided
	case !p.Declared:
		return ErrClosed
	}
	return nil
}

// Exchange admits a transfer. A move between two legal entities is a supply.
func (d Directory) Exchange(from, to string) error {
	a, known := d.place(d.Identity(from))
	b, other := d.place(d.Identity(to))
	if !known || !other || a.ID == b.ID || a.Entity != b.Entity {
		return ErrPair
	}
	return d.Open(to)
}

// Visible lists the establishments inside the reach, in the given order.
func (d Directory) Visible() []Place {
	var out []Place
	for _, p := range d.places {
		key := p.ID
		if key == d.Identity(Default) {
			key = Default
		}
		if d.covers(key) {
			out = append(out, p)
		}
	}
	return out
}
