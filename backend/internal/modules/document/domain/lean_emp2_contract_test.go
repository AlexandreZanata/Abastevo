package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp2Document.lean.
func TestLeanEmp2DocumentStatus(t *testing.T) {
	type in struct {
		Dimension       domain.Dimension
		Path            []domain.State
		From, To        domain.State
		Last, Consulted *int64
	}
	type out struct {
		Error    string
		Statuses []domain.State
	}
	const id = "7b0e2a54-0000-4000-8000-000000000001"
	org, err := kernel.ParseOrgID(id)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(org)
	if err != nil {
		t.Fatal(err)
	}
	at := func(seconds *int64) *time.Time {
		if seconds == nil {
			return nil
		}
		instant := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC).Add(time.Duration(*seconds) * time.Second)
		return &instant
	}
	refusals := map[error]string{domain.ErrInvalid: "INVALID", domain.ErrDerived: "DERIVED", domain.ErrConflict: "CONFLICT", domain.ErrTransition: "TRANSITION"}
	leancontract.Replay(t, "emp2/document-status", func(c in) out {
		document, err := domain.New(scope, id, strings.Repeat("a", 64))
		if err != nil {
			t.Fatal(err)
		}
		current, err := domain.Initial(c.Dimension)
		if err != nil {
			t.Fatal(err)
		}
		for _, next := range c.Path {
			if document, err = document.Apply(domain.Transition{Dimension: c.Dimension, From: current, To: next, ConsultedAt: at(c.Last)}); err != nil {
				t.Fatalf("%+v: the way to the state: %v", c, err)
			}
			current = next
		}
		before := document.Statuses()
		after, err := document.Apply(domain.Transition{Dimension: c.Dimension, From: c.From, To: c.To, ConsultedAt: at(c.Consulted)})
		if err != nil {
			if after.Statuses() != before {
				t.Errorf("%+v: a refused command changed the document", c)
			}
			for refusal, code := range refusals {
				if errors.Is(err, refusal) {
					return out{Error: code}
				}
			}
			t.Fatal(err)
		}
		s := after.Statuses()
		if s.Reconciliation != before.Reconciliation {
			t.Errorf("%+v: a command changed the reconciliation", c)
		}
		return out{Statuses: []domain.State{s.Storage, s.Extraction, s.Structure, s.Conference, s.Fiscal}}
	})
}
