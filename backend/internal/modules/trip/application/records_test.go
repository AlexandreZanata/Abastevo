package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
)

// B-BR-EMP-703: every filter is optional, exact and bounded.
func TestTripFilterValidation(t *testing.T) {
	for name, f := range map[string]app.TripFilter{
		"only the size": {Limit: 1},
		"every filter": {Limit: 100, AfterID: id(1), Operational: trip.Paused, Review: trip.ReviewState("DRAFT"), FromDay: "2026-11-01", ToDay: "2026-11-01",
			Search: strings.Repeat("ã", 80)},
		"an open period": {Limit: 20, ToDay: "2026-11-30"},
	} {
		if err := f.Validate(); err != nil {
			t.Error(name, err)
		}
	}
	for name, f := range map[string]app.TripFilter{
		"no size":            {},
		"oversized":          {Limit: 101},
		"cursor":             {Limit: 1, AfterID: "x"},
		"planned":            {Limit: 1, Operational: "PLANNED"},
		"review as a state":  {Limit: 1, Operational: "APPROVED"},
		"state as a review":  {Limit: 1, Review: "COMPLETED"},
		"impossible day":     {Limit: 1, FromDay: "2026-02-30"},
		"instant as a day":   {Limit: 1, ToDay: "2026-11-01T00:00:00Z"},
		"inverted period":    {Limit: 1, FromDay: "2026-11-02", ToDay: "2026-11-01"},
		"long search":        {Limit: 1, Search: strings.Repeat("a", 81)},
		"control characters": {Limit: 1, Search: "a\tb"},
		"broken text":        {Limit: 1, Search: "\xff"},
	} {
		if err := f.Validate(); !errors.Is(err, review.ErrInvalid) {
			t.Error(name, err)
		}
	}
	if text, key := (app.TripFilter{Search: " ABC-1d23 "}).SearchTerms(); text != "abc-1d23" || key != "ABC1D23" {
		t.Error("search terms", text, key)
	}
}

// B-BR-EMP-706: a note, a stop and a pause keep their kind and instants and
// lose their text; the ground of a cancellation, a closure and a handover stays.
func TestTripFactsDropTypedText(t *testing.T) {
	record := closureRecord(t)
	at := record.Declared.OccurredAt
	text := "Doca 7 do Posto Sintético"
	entry := func(kind string, minutes int) app.TimelineEntry {
		when := at.Add(time.Duration(minutes) * time.Minute)
		return app.TimelineEntry{Item: trip.TimelineItem{At: when}, FactType: kind, ReceivedAt: when.Add(time.Hour), Text: &text}
	}
	record.Handovers = []app.HandoverRecord{{HandedOverAt: at.Add(25 * time.Minute), Reason: "Troca de turno"}}
	record.Closure = &app.ClosureRecord{ClosedAt: at.Add(50 * time.Minute), Reason: "Celular quebrado"}
	facts, truncated := app.TripFacts([]app.TimelineEntry{entry("START", 0), entry("STOP", 10), entry("NOTE", 20), entry("PAUSE", 30), entry("INCIDENT", 40), entry("CANCEL", 45)}, record)
	got := []string{}
	for _, f := range facts {
		got = append(got, f.Type+":"+f.Reason)
		if f.At.IsZero() || f.ReceivedAt.IsZero() {
			t.Error("a fact without instants", f.Type)
		}
	}
	if want := []string{"START:", "STOP:", "NOTE:", "HANDOVER:Troca de turno", "PAUSE:", "INCIDENT:", "CANCEL:" + text, "CLOSURE:Celular quebrado"}; truncated || !slices.Equal(got, want) {
		t.Fatal(got, truncated)
	}
	if !facts[1].ReceivedAt.Equal(at.Add(70 * time.Minute)) {
		t.Error("the receipt became the declared instant")
	}
	many := make([]app.TimelineEntry, 0, app.TimelineLimit+1)
	for i := range app.TimelineLimit + 1 {
		many = append(many, entry("NOTE", i))
	}
	plain := closureRecord(t)
	if facts, truncated := app.TripFacts(many, plain); len(facts) != app.TimelineLimit || !truncated || !facts[0].At.Equal(at) {
		t.Error("oversized timeline", len(facts), truncated)
	}
	if facts, truncated := app.TripFacts(many[1:], plain); len(facts) != app.TimelineLimit || truncated {
		t.Error("full timeline", len(facts), truncated)
	}
}

// B-BR-EMP-704, B-BR-EMP-705: an open trip has no end and no final reading; a
// closed one says the final reading is missing, and the review state stays its
// own fact.
func TestTripViewOfAnOpenAndAClosedTrip(t *testing.T) {
	record := closureRecord(t)
	item := app.TripItem{AssetLabel: "Caminhão 12", HeldRecords: 2}
	view, err := app.NewTripView(closureScope(t), item, record, nil, nil, nil, map[string]string{id(3): "Bruno Sintético"})
	if err != nil {
		t.Fatal(err)
	}
	if view.Operational != trip.InProgress || view.Review != "DRAFT" || view.HeldRecords != 2 || view.EndedAt != nil || view.EndedBy != "" || view.Final != nil || view.EffectiveRevision != 0 ||
		view.ResponsibleMembershipID != id(3) || view.ResponsibleName != "Bruno Sintético" || view.Start.Value == nil || *view.Start.Value != 184_320_000 || view.Start.Corrected || view.Usage.Status != trip.NotMeasured {
		t.Errorf("open trip: %+v", view)
	}
	closed := record
	closed.State = trip.Completed
	closed.Closure = &app.ClosureRecord{OperationID: id(20), CloserMembershipID: id(7), CloserEmployeeID: id(70), Reason: "Celular quebrado", MissingReason: "Leitura final não registrada", ClosedAt: record.Declared.OccurredAt.Add(time.Hour)}
	view, err = app.NewTripView(closureScope(t), item, closed, nil, nil, nil, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if view.Operational != trip.Completed || view.Review != "DRAFT" || view.EndedBy != app.EndClosure || view.EndedAt == nil || view.Final != nil || view.Closure == nil ||
		view.Usage.Status != trip.NotMeasured || view.ResponsibleName != "" {
		t.Errorf("closed trip: %+v", view)
	}
}

type untouchedRecords struct{ app.RecordsRepository }

// Both reads refuse before the store is asked when the feature is off, the
// filter or identifier is wrong or no live company decision covers them.
func TestTripRecordsServiceRefusals(t *testing.T) {
	scope, actor := closureScope(t), app.ReviewActor{AccountID: id(1), SessionID: id(2)}
	ctx := context.Background()
	on := app.RecordsService{Enabled: true, Repository: untouchedRecords{}}
	if _, err := (app.RecordsService{Repository: untouchedRecords{}}).List(ctx, scope, actor, access.Decision{}, app.TripFilter{Limit: 1}); !errors.Is(err, app.ErrReviewDisabled) {
		t.Error("disabled list", err)
	}
	if _, err := (app.RecordsService{Repository: untouchedRecords{}}).Read(ctx, scope, actor, access.Decision{}, id(40)); !errors.Is(err, app.ErrReviewDisabled) {
		t.Error("disabled read", err)
	}
	if _, err := on.List(ctx, scope, actor, access.Decision{}, app.TripFilter{}); !errors.Is(err, review.ErrInvalid) {
		t.Error("list without a size", err)
	}
	if _, err := on.Read(ctx, scope, actor, access.Decision{}, "x"); !errors.Is(err, app.ErrNotFound) {
		t.Error("read of a malformed trip", err)
	}
	if _, err := on.List(ctx, scope, actor, access.Decision{}, app.TripFilter{Limit: 1}); !errors.Is(err, app.ErrReviewUnauthorized) {
		t.Error("list without a decision", err)
	}
	if _, err := on.Read(ctx, scope, actor, access.Decision{}, id(40)); !errors.Is(err, app.ErrReviewUnauthorized) {
		t.Error("read without a decision", err)
	}
	if p := app.ReadPolicy(); p.Permission != "trip.trip.read" || p.Fresh || p.Effect.Write() || p.Validate() != nil {
		t.Error("read policy drift", p)
	}
}
