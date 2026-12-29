// Package event decides whether a restricted NF-e or NFC-e event, or the
// disposal of unused numbers, may be prepared (B-BR-FIS-160 to 164). It
// holds no default rule, performs no I/O and registers nothing. An unknown
// rule, term or fact is refused.
package event

import (
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind is the national code of an event on an authorized document.
type Kind string

const (
	Correct Kind = "110110" // Correction letter, model 55.
	Cancel  Kind = "110111" // Ordinary cancellation, models 55 and 65.
	Replace Kind = "110112" // Cancellation by substitution, model 65.
)

// Refusal is a fixed reason without private data.
type Refusal string

func (r Refusal) Error() string { return "fiscal event refused: " + string(r) }

const (
	Unreviewed      Refusal = "NO_REVIEWED_RULE"
	BadKey          Refusal = "IDENTITY"
	BadState        Refusal = "STATE_NOT_CONFIRMED"
	BadTime         Refusal = "TIME"
	Late            Refusal = "TERM_EXPIRED"
	BadSequence     Refusal = "SEQUENCE"
	BadText         Refusal = "TEXT"
	ForbiddenField  Refusal = "FORBIDDEN_FIELD"
	UnreviewedField Refusal = "FIELD_NOT_REVIEWED"
	LostCorrection  Refusal = "EARLIER_CORRECTION_MISSING"
	BadSubstitute   Refusal = "SUBSTITUTE"
	BadRange        Refusal = "NUMBER_RANGE"
)

type private struct{}

func (private) String() string               { return "[private fiscal event]" }
func (p private) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, p.String()) }
func (p private) LogValue() slog.Value       { return slog.StringValue(p.String()) }
func (private) MarshalJSON() ([]byte, error) { return []byte(`"[private fiscal event]"`), nil }

// Fact is a confirmed answer. The zero value is unknown.
type Fact uint8

const (
	Unknown Fact = iota
	Yes
	No
)

// Review identifies the human decision behind a rule. The interval is
// half-open, so a rule never survives its declared end.
type Review struct {
	Reference               string
	ReviewedAt, From, Until time.Time
}

func (r Review) active(now time.Time) bool {
	return strings.TrimSpace(r.Reference) != "" && !r.ReviewedAt.IsZero() && !r.From.IsZero() && !now.IsZero() &&
		!r.ReviewedAt.After(now) && !now.Before(r.From) && now.Before(r.Until)
}

// Rule holds the reviewed parameters of one event on one model.
type Rule struct {
	Kind        Kind
	Model       string
	Window      time.Duration
	MaxSequence int
	Fields      []string // Layout paths open to a correction letter.
	Review
}

type ceiling struct {
	window   time.Duration
	sequence int
}

// Ajuste SINIEF 07/05 clause 12 and 19/16 clauses 15 and 15-A, with the
// sequences of the MOC, read on 2026-12-29. A state may shorten a term. The
// 720 hours of a letter are a local bound that no reviewed source confirms.
func limit(kind Kind, model string) ceiling {
	switch {
	case kind == Cancel && model == "55":
		return ceiling{24 * time.Hour, 1}
	case kind == Cancel && model == "65":
		return ceiling{30 * time.Minute, 1}
	case kind == Replace && model == "65":
		return ceiling{168 * time.Hour, 1}
	case kind == Correct && model == "55":
		return ceiling{720 * time.Hour, 20}
	}
	return ceiling{}
}

func (r Rule) valid(kind Kind, model string, now time.Time) bool {
	max := limit(kind, model)
	return r.Kind == kind && r.Model == model && r.Window > 0 && r.Window <= max.window &&
		r.MaxSequence > 0 && r.MaxSequence <= max.sequence && r.active(now)
}

// Item and Substance are the values that a substitute must repeat.
type Item struct {
	SKU, GTIN, Description, NCM, CFOP, Unit string
	QuantityMilli                           int64
	UnitPrice                               string
	AmountCentavos                          int64
	InTotal                                 bool
}

type Substance struct {
	TotalCentavos, ICMSCentavos int64
	Recipient                   string // "NONE" states an absent consumer.
	Items                       []Item
}

func (s Substance) same(o Substance) bool {
	return s.TotalCentavos > 0 && s.ICMSCentavos >= 0 && s.Recipient != "" && len(s.Items) > 0 && s.TotalCentavos == o.TotalCentavos &&
		s.ICMSCentavos == o.ICMSCentavos && s.Recipient == o.Recipient && slices.Equal(s.Items, o.Items)
}

// Original is the last confirmed state of the authorized document.
type Original struct {
	private
	AccessKey, Protocol    string
	IssuedAt, AuthorizedAt time.Time
	// Authorized means in force, neither cancelled nor denied.
	Authorized, Circulated, Receivable, Blocked Fact
	// Unanswered means that contingency began without a reply to this
	// document and another one covered the same operation.
	Unanswered Fact
	// LastSequence is the highest sequence of the requested kind that was
	// registered or is still unresolved.
	LastSequence int
	Corrected    []string
	Substance    Substance
}

type Correction struct{ Path, Text string }

type Request struct {
	private
	Kind        Kind
	Sequence    int
	At          time.Time
	Reason      string
	Corrections []Correction
	Substitute  *Original
}

// Event is an admitted decision. Only Admit creates a usable value.
type Event struct {
	private
	kind       Kind
	key        Key
	protocol   string
	sequence   int
	at         time.Time
	text       string
	fields     []string
	substitute string
}

func (e Event) Valid() bool        { return e.kind != "" }
func (e Event) Kind() Kind         { return e.kind }
func (e Event) Key() Key           { return e.key }
func (e Event) Protocol() string   { return e.protocol }
func (e Event) Sequence() int      { return e.sequence }
func (e Event) At() time.Time      { return e.at }
func (e Event) Text() string       { return e.text }
func (e Event) Fields() []string   { return slices.Clone(e.fields) }
func (e Event) Substitute() string { return e.substitute }
func (e Event) ID() string         { return EventID(e.kind, e.key.Text, e.sequence) }

// EventID composes the signed identifier (MOC rule P07-10).
func EventID(kind Kind, key string, sequence int) string {
	return fmt.Sprintf("ID%s%s%02d", kind, key, sequence)
}

var protocolPattern = regexp.MustCompile(`^[0-9]{15}([0-9]{2})?$`)

const mtOffset = -4 * 3600

var mt = time.FixedZone("", mtOffset)

// Local reports a whole second in the civil time of the issuer.
func Local(t time.Time) bool {
	_, offset := t.Zone()
	return !t.IsZero() && t.Nanosecond() == 0 && offset == mtOffset
}

// Text accepts the printable subset of the official TString type.
func Text(s string, min, max int) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if r > 0xff || !unicode.IsPrint(r) {
			return false
		}
	}
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max
}

// authorityClock is the tolerance of MOC rule B09-10 between the issuer and
// authority clocks (B-BR-FIS-103).
const authorityClock = 5 * time.Minute

// Admit applies one reviewed rule to confirmed facts at the server instant.
func Admit(o Original, r Request, rule Rule, now time.Time) (Event, error) {
	key, err := ParseKey(o.AccessKey)
	if limit(r.Kind, rule.Model) == (ceiling{}) || !rule.valid(r.Kind, rule.Model, now) || err == nil && key.Model != rule.Model {
		return Event{}, Unreviewed
	}
	if err != nil || o.IssuedAt.IsZero() || o.IssuedAt.In(mt).Format("0601") != key.YearMonth {
		return Event{}, BadKey
	}
	if !o.ready(r.Kind, key.Model) {
		return Event{}, BadState
	}
	if !Local(r.At) || o.AuthorizedAt.Before(o.IssuedAt.Add(-authorityClock)) || r.At.Before(o.IssuedAt) || r.At.Before(o.AuthorizedAt) || r.At.After(now) {
		return Event{}, BadTime
	}
	if now.Sub(o.AuthorizedAt) > rule.Window {
		return Event{}, Late
	}
	if o.LastSequence < 0 || r.Sequence != o.LastSequence+1 || r.Sequence > rule.MaxSequence {
		return Event{}, BadSequence
	}
	e := Event{kind: r.Kind, key: key, protocol: o.Protocol, sequence: r.Sequence, at: r.At, text: r.Reason}
	if r.Kind == Correct {
		e.text, e.fields, err = letter(o, r, rule)
		if err != nil {
			return Event{}, err
		}
		return e, nil
	}
	if !Text(r.Reason, 15, 255) || len(r.Corrections) != 0 || r.Kind == Cancel && r.Substitute != nil {
		return Event{}, BadText
	}
	if r.Kind == Replace {
		if !covers(o, key, r) {
			return Event{}, BadSubstitute
		}
		e.substitute = r.Substitute.AccessKey
	}
	return e, nil
}

func (o Original) ready(kind Kind, model string) bool {
	if o.Authorized != Yes || !protocolPattern.MatchString(o.Protocol) {
		return false
	}
	switch kind {
	case Cancel:
		return o.Circulated == No && o.Blocked == No && (model == "65" || o.Receivable == No)
	case Replace:
		return o.Unanswered == Yes && o.Blocked == No
	}
	return kind == Correct
}

// covers applies MOC rules P12-48, P31-38 to P31-52 and 5P31-10 to 5P31-44.
func covers(o Original, key Key, r Request) bool {
	s := r.Substitute
	if s == nil {
		return false
	}
	other, err := ParseKey(s.AccessKey)
	if err != nil || s.IssuedAt.IsZero() || s.IssuedAt.In(mt).Format("0601") != other.YearMonth {
		return false
	}
	gap := s.IssuedAt.Sub(o.IssuedAt).Abs()
	original := o.IssuedAt.In(mt)
	previous := time.Date(original.Year(), original.Month()-1, 1, 0, 0, 0, 0, mt).Format("0601")
	return key.Emission == "1" && other.Emission != "1" && other.Text != key.Text && other.Issuer == key.Issuer && other.Model == key.Model &&
		(other.YearMonth == key.YearMonth || other.YearMonth == previous) && gap <= 2*time.Hour &&
		s.Authorized == Yes && protocolPattern.MatchString(s.Protocol) && !s.AuthorizedAt.Before(s.IssuedAt.Add(-authorityClock)) && !s.AuthorizedAt.After(r.At) &&
		o.Substance.same(s.Substance)
}
