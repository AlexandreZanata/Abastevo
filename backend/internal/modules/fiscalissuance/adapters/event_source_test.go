package adapters

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

const (
	eventDocument = "7b0e2a54-0000-4000-8000-000000000061"
	eventOne      = "7b0e2a54-0000-4000-8000-000000000062"
	eventTwo      = "7b0e2a54-0000-4000-8000-000000000063"
	eventThree    = "7b0e2a54-0000-4000-8000-000000000064"
)

func chainRow(id, slot, stage string, sequence, attempt int) db.FiscalDocumentEventsRow {
	return db.FiscalDocumentEventsRow{OperationID: id, Slot: slot, Stage: stage, Sequence: int32(sequence), Attempt: int32(attempt)}
}

// B-BR-FIS-215 and 218.
func TestEventChain(t *testing.T) {
	end := func(id, stage string, attempt int) db.FiscalDocumentEventsRow {
		return chainRow(id, "END", stage, 1, attempt)
	}
	letter := func(id, stage string, sequence, attempt int) db.FiscalDocumentEventsRow {
		return chainRow(id, "LETTER", stage, sequence, attempt)
	}
	rows := func(r ...db.FiscalDocumentEventsRow) []db.FiscalDocumentEventsRow { return r }
	for name, c := range map[string]struct {
		rows       []db.FiscalDocumentEventsRow
		own        string
		kind       event.Kind
		sequence   int
		supersedes string
		want       eventChain
		refused    bool
	}{
		"first cancellation":            {kind: event.Cancel, sequence: 1, want: eventChain{attempt: 1}},
		"first letter":                  {kind: event.Correct, sequence: 1, want: eventChain{attempt: 1}},
		"own attempt":                   {rows: rows(end(eventOne, "SIGNED", 1)), own: eventOne, kind: event.Cancel, sequence: 1, want: eventChain{attempt: 1}},
		"another open end":              {rows: rows(end(eventOne, "RESERVED", 1)), kind: event.Replace, sequence: 1, refused: true},
		"end under review":              {rows: rows(end(eventOne, "REVIEW", 1)), kind: event.Cancel, sequence: 1, supersedes: eventOne, refused: true},
		"registered end":                {rows: rows(end(eventOne, "MATCHED", 1)), kind: event.Cancel, sequence: 1, refused: true},
		"letter after the end":          {rows: rows(end(eventOne, "MATCHED", 1)), kind: event.Correct, sequence: 1, refused: true},
		"letter beside an open end":     {rows: rows(end(eventOne, "UNCERTAIN", 1)), kind: event.Correct, sequence: 1, refused: true},
		"end beside an open letter":     {rows: rows(letter(eventOne, "UNCERTAIN", 1, 1)), kind: event.Cancel, sequence: 1, want: eventChain{attempt: 1}},
		"letter beside an open letter":  {rows: rows(letter(eventOne, "SENDING", 1, 1)), kind: event.Correct, sequence: 2, refused: true},
		"after a refusal":               {rows: rows(end(eventOne, "REJECTED", 1)), kind: event.Cancel, sequence: 1, supersedes: eventOne, want: eventChain{prior: eventOne, attempt: 2}},
		"refusal not named":             {rows: rows(end(eventOne, "REJECTED", 1)), kind: event.Cancel, sequence: 1, refused: true},
		"an older refusal named":        {rows: rows(end(eventOne, "REJECTED", 1), end(eventTwo, "ABANDONED", 2)), kind: event.Cancel, sequence: 1, supersedes: eventOne, refused: true},
		"after two attempts":            {rows: rows(end(eventOne, "REJECTED", 1), end(eventTwo, "ABANDONED", 2)), kind: event.Cancel, sequence: 1, supersedes: eventTwo, want: eventChain{prior: eventTwo, attempt: 3}},
		"named without a refusal":       {kind: event.Cancel, sequence: 1, supersedes: eventOne, refused: true},
		"second letter":                 {rows: rows(letter(eventOne, "MATCHED", 1, 1)), kind: event.Correct, sequence: 2, want: eventChain{last: eventOne, lastSequence: 1, prior: eventOne, attempt: 1}},
		"repeated letter":               {rows: rows(letter(eventOne, "MATCHED", 1, 1)), kind: event.Correct, sequence: 1, refused: true},
		"skipped letter":                {rows: rows(letter(eventOne, "MATCHED", 1, 1)), kind: event.Correct, sequence: 3, refused: true},
		"refused second letter":         {rows: rows(letter(eventOne, "MATCHED", 1, 1), letter(eventTwo, "REJECTED", 2, 1)), kind: event.Correct, sequence: 2, supersedes: eventTwo, want: eventChain{last: eventOne, lastSequence: 1, prior: eventTwo, attempt: 2}},
		"letter after a refused end":    {rows: rows(end(eventOne, "REJECTED", 1)), kind: event.Correct, sequence: 1, want: eventChain{attempt: 1}},
		"own letter after a later end":  {rows: rows(end(eventTwo, "MATCHED", 1), letter(eventOne, "SIGNED", 1, 1)), own: eventOne, kind: event.Correct, sequence: 1, refused: true},
		"end with registered letters":   {rows: rows(letter(eventOne, "MATCHED", 1, 1), letter(eventTwo, "MATCHED", 2, 1)), kind: event.Cancel, sequence: 1, want: eventChain{attempt: 1}},
		"unknown stage is not terminal": {rows: rows(end(eventOne, "NEW", 1)), kind: event.Cancel, sequence: 1, supersedes: eventOne, refused: true},
	} {
		got, err := chainOf(c.rows, c.own, EventRequest{Kind: c.kind, Sequence: c.sequence}, c.supersedes)
		if c.refused != errors.Is(err, app.ErrConflict) || got != c.want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func syntheticEventSource(t *testing.T) eventSource {
	t.Helper()
	snapshot := goods.Snapshot{Scenario: "SIMPLES_RESALE_CASH_2026", Model: "65", Series: 1, Number: 7, NumericCode: "48261537",
		IssuedAt: time.Date(2026, 12, 22, 11, 0, 0, 0, time.FixedZone("MT", -4*3600)), IssuerName: "Teste & Cia", IssuerCNPJ: "ZZTEST00000101", IssuerIE: "000000001",
		IssuerAddress: goods.Address{Street: "Rua A", Number: "01", District: "Teste", PostalCode: "78890000"}, SKU: "MESA-01", Unit: "UN", QuantityMilli: 2500, AmountCentavos: 12345,
		Profile: product.Profile{Description: "Mesa sintética", NCM: "94033000", Origin: "0", GTIN: "SEM GTIN"}}
	at := snapshot.IssuedAt.Add(time.Minute)
	s := eventSource{Approval: EventApproval{OperationID: eventOne, DocumentID: eventDocument, ReviewerID: eventTwo, LeafHash: strings.Repeat("a", 64), Expires: at.Add(time.Hour).Unix()},
		Request: EventRequest{Kind: event.Cancel, Sequence: 1, At: at, Reason: `Venda <sintética> & "desfeita"`},
		Rule:    event.Rule{Kind: event.Cancel, Model: "65", Window: 10 * time.Minute, MaxSequence: 1, Review: event.Review{Reference: "Synthetic", ReviewedAt: at, From: at, Until: at.AddDate(0, 0, 1)}},
		Original: event.Original{AccessKey: snapshot.AccessKey(), Protocol: "151260000000001", IssuedAt: snapshot.IssuedAt, AuthorizedAt: snapshot.IssuedAt,
			Authorized: event.Yes, Circulated: event.No, Blocked: event.No, Substance: substance(snapshot)},
		Admitted: at.Add(time.Second).UTC(), Lot: 1, Digest: "synthetic digest"}
	var err error
	if _, s.XML, err = s.admit(s.Admitted); err != nil {
		t.Fatal(err)
	}
	s.Approval.PreviewHash = nfeHash(s.XML)
	return s
}

// B-BR-FIS-216. One changed fact, instant or byte closes the record.
func TestEventSource(t *testing.T) {
	s := syntheticEventSource(t)
	raw, err := s.privateBytes()
	if err != nil {
		t.Fatal(err)
	}
	got, err := openEventSource(raw)
	if err != nil {
		t.Fatal(err)
	}
	if e, err := got.frozen(); err != nil || e.Key().Text != s.Original.AccessKey || !got.closes().Equal(s.Original.AuthorizedAt.Add(10*time.Minute)) {
		t.Fatal("the sealed decision did not open", err)
	}
	for name, change := range map[string][2]string{
		"version": {`"Version":1`, `"Version":2`}, "unknown field": {`"Version":1`, `"Version":1,"Extra":1`}, "space": {`"Version":1`, `"Version": 1`}, "syntax": {"{", "["},
	} {
		changed := bytes.Replace(raw, []byte(change[0]), []byte(change[1]), 1)
		if _, err := openEventSource(changed); !errors.Is(err, app.ErrUnavailable) || bytes.Equal(changed, raw) {
			t.Errorf("%s: changed record accepted", name)
		}
	}
	for name, change := range map[string]func(*eventSource){
		"fact": func(s *eventSource) { s.Original.Circulated = event.Unknown }, "term": func(s *eventSource) { s.Rule.Window = 30 * time.Second },
		"reason": func(s *eventSource) { s.Request.Reason += "x" }, "protocol": func(s *eventSource) { s.Original.Protocol = "151260000000002" },
		"document": func(s *eventSource) { s.XML = append(bytes.Clone(s.XML), ' ') }, "hash": func(s *eventSource) { s.Approval.PreviewHash = strings.Repeat("0", 64) },
		"instant":       func(s *eventSource) { s.Admitted = s.Admitted.Add(time.Hour) },
		"substitute":    func(s *eventSource) { s.Substitute = &event.Original{} },
		"no substitute": func(s *eventSource) { s.Request.Substitute = s.Original.AccessKey },
	} {
		changed := s
		change(&changed)
		if _, err := changed.frozen(); !errors.Is(err, app.ErrUnavailable) {
			t.Errorf("%s: changed decision accepted", name)
		}
	}
}

func TestEventApprovalAndBinding(t *testing.T) {
	s := syntheticEventSource(t)
	now := s.Admitted
	if !s.Approval.valid(eventThree, now) {
		t.Fatal("good approval refused")
	}
	for name, change := range map[string]func(*EventApproval){
		"operation": func(a *EventApproval) { a.OperationID = "x" }, "document": func(a *EventApproval) { a.DocumentID = a.OperationID }, "reviewer": func(a *EventApproval) { a.ReviewerID = eventThree },
		"preview": func(a *EventApproval) { a.PreviewHash = strings.ToUpper(strings.Repeat("a", 64)) }, "leaf": func(a *EventApproval) { a.LeafHash = "" },
		"own predecessor": func(a *EventApproval) { a.Supersedes = a.OperationID }, "expiry": func(a *EventApproval) { a.Expires = now.Unix() },
	} {
		a := s.Approval
		change(&a)
		if a.valid(eventThree, now) {
			t.Errorf("%s accepted", name)
		}
	}
	base := eventBinding("o", "m", "a", s.Approval, s.Request)
	seen := map[string]bool{base: true}
	a, r := s.Approval, s.Request
	a.Supersedes = eventThree
	r.Sequence = 2
	for _, hash := range []string{eventBinding("x", "m", "a", s.Approval, s.Request), eventBinding("o", "x", "a", s.Approval, s.Request), eventBinding("o", "m", "x", s.Approval, s.Request),
		eventBinding("o", "m", "a", a, s.Request), eventBinding("o", "m", "a", s.Approval, r)} {
		if len(hash) != 64 || seen[hash] {
			t.Error("the audit hash does not cover the command")
		}
		seen[hash] = true
	}
	for _, v := range []any{s, s.Approval, s.Request, EventFacts{Rule: s.Rule}, eventJob{source: s}, EventWorker{}} {
		doc, err := json.Marshal(v)
		if out := string(doc) + fmt.Sprintf("%v %+v %#v", v, v, v); err != nil || strings.Contains(out, "ZZTEST") || strings.Contains(out, "desfeita") || strings.Contains(out, "Synthetic") {
			t.Errorf("private value exposed by %T", v)
		}
	}
}

// B-BR-FIS-220. This build has no test tag, as a released binary.
func TestEventWorkerIsClosed(t *testing.T) {
	var w EventWorker
	a := EventApproval{OperationID: eventOne, DocumentID: eventDocument}
	command := JournalCommand{CommandID: eventTwo, OperationID: eventOne, Reason: "operator_request", Revision: 1}
	reopen := command
	reopen.Reason = "authority_recovered"
	for name, call := range map[string]func() error{
		"preview": func() error { _, err := w.Preview(t.Context(), app.Principal{}, a, EventRequest{}); return err },
		"reserve": func() error { _, err := w.Reserve(t.Context(), app.Principal{}, a, EventRequest{}); return err },
		"advance": func() error { _, err := w.Advance(t.Context(), app.Principal{}, eventOne); return err },
		"abandon": func() error { _, err := w.Abandon(t.Context(), app.Principal{}, command); return err },
		"open":    func() error { _, _, err := w.Open(t.Context(), app.Principal{}); return err },
		"replies": func() error { _, err := w.Replies(t.Context(), app.Principal{}, eventOne); return err },
		"link": func() error {
			_, err := w.LinkReturn(t.Context(), app.Principal{}, EventReturn{CommandID: eventTwo, OperationID: eventOne, EntryID: eventThree})
			return err
		},
	} {
		if err := call(); !errors.Is(err, app.ErrLegalDenied) {
			t.Errorf("%s ran without official schemas: %v", name, err)
		}
	}
}
