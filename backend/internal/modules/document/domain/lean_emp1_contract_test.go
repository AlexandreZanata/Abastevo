package domain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	doc "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Document.lean. A target is
// its organization, its kind and its number; an instant is in seconds.

type leanTarget struct {
	Org  int
	Kind string
	ID   *int
}

func (x leanTarget) target(t *testing.T) (doc.Target, error) {
	id := "not-an-identifier"
	if x.ID != nil {
		id = uuid(*x.ID)
	}
	return doc.NewTarget(scope(t, x.Org), doc.TargetKind(x.Kind), id)
}

type leanStep struct {
	Do                  string
	Dimension, From, To string
	At                  *int64
	Value               int64
	Org                 int
	Kind                string
	ID                  *int
	Targets             []leanTarget
	Centavos            []int64
}

func (s leanStep) run(t *testing.T, d doc.Document) (doc.Document, error) {
	t.Helper()
	targets := make([]doc.Target, len(s.Targets))
	for i, x := range s.Targets {
		target, err := x.target(t)
		if err != nil {
			t.Fatal(err)
		}
		targets[i] = target
	}
	switch s.Do {
	case "MOVE":
		command := doc.Transition{Dimension: doc.Dimension(s.Dimension), From: doc.State(s.From), To: doc.State(s.To)}
		if s.At != nil {
			at := time.Unix(*s.At, 0)
			command.ConsultedAt = &at
		}
		return d.Apply(command)
	case "AMOUNT":
		return d.WithAmount(s.Value)
	case "LINK":
		target, err := leanTarget{Org: s.Org, Kind: s.Kind, ID: s.ID}.target(t)
		if err != nil {
			return d, err
		}
		return d.Link(target)
	case "ALLOCATE":
		lines := make([]doc.AllocationLine, len(targets))
		for i, target := range targets {
			lines[i] = doc.AllocationLine{Target: target, Centavos: s.Centavos[i]}
		}
		return d.Allocate(lines)
	case "SPLIT":
		return d.SplitEvenly(targets)
	}
	t.Fatalf("unknown step %q", s.Do)
	return d, nil
}

func leanNumber(id string) string { return strings.TrimLeft(id[strings.LastIndex(id, "-")+1:], "0") }

func leanStates(d doc.Document) string {
	s, left := d.Statuses(), "-"
	if n := d.Remaining(); n != nil {
		left = fmt.Sprint(*n)
	}
	return fmt.Sprintf("%s %s %s %s %s %s %d %s", s.Storage, s.Extraction, s.Structure, s.Conference, s.Reconciliation,
		s.Fiscal, d.Allocated(), left)
}

func leanLife(t *testing.T, d doc.Document, steps []leanStep) (doc.Document, []string) {
	t.Helper()
	answers := []string{}
	for _, s := range steps {
		next, err := s.run(t, d)
		code := "OK"
		if err != nil {
			code = errorCode(err)
		}
		if next.ID() != d.ID() || next.Digest() != d.Digest() || next.OrganizationID() != d.OrganizationID() {
			t.Errorf("%+v changed the original", s)
		}
		if err != nil && (leanStates(next) != leanStates(d) || len(next.Links()) != len(d.Links())) {
			t.Errorf("%+v was refused and changed the document", s)
		}
		d = next
		answers = append(answers, code+" "+leanStates(d))
	}
	return d, answers
}

func TestLeanEmp1DocumentLife(t *testing.T) {
	type in struct{ Steps []leanStep }
	type out struct{ Answers, Links, Lines []string }
	leancontract.Replay(t, "emp1/document-life", func(c in) out {
		d, answers := leanLife(t, newDoc(t, 1, 1), c.Steps)
		got := out{Answers: answers, Links: []string{}, Lines: []string{}}
		for _, x := range d.Links() {
			got.Links = append(got.Links, fmt.Sprintf("%s %s", x.Kind(), leanNumber(x.ID())))
		}
		for _, x := range d.Allocations() {
			got.Lines = append(got.Lines, fmt.Sprintf("%s %s %d", x.Target.Kind(), leanNumber(x.Target.ID()), x.Centavos))
		}
		return got
	})
}

func TestLeanEmp1DocumentLines(t *testing.T) {
	type in struct {
		Lines  int
		Amount int64
	}
	leancontract.Replay(t, "emp1/document-lines", func(c in) []string {
		d := newDoc(t, 1, 1)
		targets, lines := make([]doc.Target, c.Lines), make([]doc.AllocationLine, c.Lines)
		for i := range targets {
			targets[i] = expense(t, 1, 1000+i)
			lines[i] = doc.AllocationLine{Target: targets[i], Centavos: 1}
			d = ok(d.Link(targets[i]))(t)
		}
		d = ok(d.WithAmount(c.Amount))(t)
		answer := func(d doc.Document, err error) string {
			if err != nil {
				return errorCode(err)
			}
			first := []string{}
			for _, x := range d.Allocations()[:3] {
				first = append(first, fmt.Sprint(x.Centavos))
			}
			return fmt.Sprintf("OK [%s] %d", strings.Join(first, ", "), len(d.Allocations()))
		}
		return []string{answer(d.Allocate(lines)), answer(d.SplitEvenly(targets))}
	})
}

func TestLeanEmp1DocumentReplace(t *testing.T) {
	type side struct {
		Org, ID int
		Steps   []leanStep
	}
	type in struct {
		Old, New side
		Again    bool
		// Later is what happens to the old document after its replacement.
		Later []leanStep
	}
	type out struct {
		Answer, Old, New string
		Later            []string
	}
	leancontract.Replay(t, "emp1/document-replace", func(c in) out {
		build := func(x side) doc.Document {
			d := ok(doc.New(scope(t, x.Org), uuid(x.ID), digest(x.ID)))(t)
			d, _ = leanLife(t, d, x.Steps)
			return d
		}
		before, after := build(c.Old), build(c.New)
		if c.Again {
			other := ok(doc.New(scope(t, c.New.Org), uuid(77), digest(77)))(t)
			other = step(t, step(t, other, doc.Storage, doc.Uploading, doc.Received), doc.Storage, doc.Received, doc.Stored)
			var err error
			if _, after, err = doc.Replace(other, after); err != nil {
				t.Fatal(err)
			}
		}
		o, n, err := doc.Replace(before, after)
		if o.Digest() != before.Digest() || n.Digest() != after.Digest() || len(o.Links()) != len(before.Links()) ||
			len(n.Links()) != len(after.Links()) || o.ID() != before.ID() || n.ID() != after.ID() {
			t.Errorf("%+v: a replacement lost part of a document", c)
		}
		name := func(d doc.Document, other string) string {
			if other == "" {
				return leanStates(d) + " -"
			}
			return leanStates(d) + " " + leanNumber(other)
		}
		got := out{Answer: "OK", Old: name(o, o.ReplacedBy()), New: name(n, n.Replaces()), Later: []string{}}
		if err != nil {
			got.Answer = errorCode(err)
		}
		if c.Later != nil {
			last, answers := leanLife(t, o, c.Later)
			third := ok(doc.New(scope(t, 1), uuid(3), digest(3)))(t)
			third = step(t, step(t, third, doc.Storage, doc.Uploading, doc.Received), doc.Storage, doc.Received, doc.Stored)
			code := "OK"
			if _, _, err := doc.Replace(last, third); err != nil {
				code = errorCode(err)
			}
			got.Later = append(answers, code)
		}
		return got
	})
}

func TestLeanEmp1DocumentDigest(t *testing.T) {
	type in struct{ Digest, Supplied string }
	leancontract.Replay(t, "emp1/document-digest", func(c in) string {
		d, err := doc.New(scope(t, 1), uuid(1), c.Digest)
		if err != nil {
			return errorCode(err)
		}
		same, err := d.MatchesOriginal(c.Supplied)
		if err != nil {
			return "MATCH " + errorCode(err)
		}
		return fmt.Sprintf("MATCH %t", same)
	})
}
