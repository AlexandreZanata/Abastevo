package application_test

import (
	"errors"
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

const (
	leanAuthor      = "756cf02c-c953-4d3b-bef0-477c69aaef9b"
	leanResponsible = "09696a3b-57eb-4a4f-ba16-750f2bc0ea6d"
	leanOther       = "7f086807-79c0-412a-8b54-4f0fa4983500"
)

// leanFacts puts the reviewer of a case beside the author and the responsible employee.
func leanFacts(who string, permitted bool) review.Facts {
	person := func(id string) review.Identity { return review.Identity{Employees: []string{id}} }
	actor := map[string]string{"OTHER": leanOther, "AUTHOR": leanAuthor, "RESPONSIBLE": leanResponsible}[who]
	responsible := person(leanResponsible)
	return review.Facts{Actor: person(actor), Author: person(leanAuthor), Beneficiary: &responsible, Permitted: permitted}
}

func leanAnswer(t *testing.T, err error) string {
	for known, code := range map[error]string{
		review.ErrInvalid: "INVALID", app.ErrUnavailable: "UNAVAILABLE", review.ErrConflict: "CONFLICT",
		review.ErrReasonRequired: "REASON_REQUIRED", review.ErrForbidden: "FORBIDDEN", review.ErrSelfApproval: "SELF_APPROVAL",
		review.ErrInvalidTransition: "TRANSITION", app.ErrDuplicateUnresolved: "DUPLICATE", app.ErrWarningNotesRequired: "NOTES",
	} {
		if errors.Is(err, known) {
			return code
		}
	}
	t.Fatalf("unknown answer %v", err)
	return ""
}

// leanHistory is how a fueling reaches a state.
func leanHistory(state review.State, amended bool) []review.Entry {
	sent := []review.Entry{{Kind: review.Submit, Revision: 1, State: review.Submitted}}
	open := append(sent[:1:1], review.Entry{Kind: review.Open, Revision: 1, State: review.InReview})
	approved := append(open[:2:2], review.Entry{Kind: review.Approve, Revision: 1, State: review.Approved})
	if amended {
		return append(approved, review.Entry{Kind: app.Amend, Revision: 2, State: review.Approved})
	}
	return map[review.State][]review.Entry{
		review.Draft: nil, review.Submitted: sent, review.InReview: open, review.Approved: approved,
		review.Returned:  append(open[:2:2], review.Entry{Kind: review.Return, Revision: 1, State: review.Returned, Reason: "Synthetic"}),
		review.Rejected:  append(open[:2:2], review.Entry{Kind: review.Reject, Revision: 1, State: review.Rejected, Reason: "Synthetic"}),
		review.Cancelled: append(sent[:1:1], review.Entry{Kind: review.Cancel, Revision: 1, State: review.Cancelled}),
		app.Voided:       append(approved[:3:3], review.Entry{Kind: app.Void, Revision: 1, State: app.Voided, Reason: "Synthetic"}),
	}[state]
}

func TestLeanContractReviewDecision(t *testing.T) {
	type in struct {
		State                                             review.State
		Amended, Current, Permitted, Suspected, TankGiven bool
		Kind                                              review.Kind
		Reason, Who                                       string
		Warnings                                          []string
		Notes                                             map[string]string
	}
	leancontract.Replay(t, "fuelings/review-decision", func(c in) string {
		history := leanHistory(c.State, c.Amended)
		input := app.ReviewInput{Kind: c.Kind, ExpectedSequence: max(int64(len(history)), 1), Reason: c.Reason, WarningNotes: c.Notes}
		if !c.Current {
			input.ExpectedSequence++
		}
		if c.TankGiven {
			entered := false
			input.FuelEnteredTank = &entered
		}
		before := len(history)
		entry, err := app.ApplyReview(history, leanFacts(c.Who, c.Permitted), c.Warnings, c.Suspected, input)
		if len(history) != before {
			t.Errorf("the stored history changed")
		}
		if err != nil {
			return leanAnswer(t, err)
		}
		return string(entry.State)
	})
}

func TestLeanContractKeepBoth(t *testing.T) {
	type in struct {
		Current, Permitted              bool
		Other, Reason, Opened, Compared string
		OtherRevision                   int64
		Pairs                           []struct {
			Other    string
			Revision int64
			Decided  bool
		}
	}
	leancontract.Replay(t, "fuelings/keep-both", func(c in) string {
		view := app.ReviewView{ReviewItem: app.ReviewItem{ReviewStatus: app.ReviewStatus{Sequence: 2}, FuelingID: "this"}}
		for _, p := range c.Pairs {
			view.Duplicates = append(view.Duplicates, app.ReviewDuplicate{FuelingID: p.Other, Revision: p.Revision, Decided: p.Decided})
		}
		input := app.DuplicateInput{ExpectedSequence: 2, OtherID: c.Other, OtherRevision: c.OtherRevision, Reason: c.Reason}
		if !c.Current {
			input.ExpectedSequence = 1
		}
		if err := app.CheckKeepBoth(view, leanFacts(c.Opened, c.Permitted), leanFacts(c.Compared, c.Permitted), input); err != nil {
			return leanAnswer(t, err)
		}
		return "KEPT"
	})
}

func TestLeanContractHistory(t *testing.T) {
	type entry struct {
		Kind     review.Kind
		Revision int64
		State    review.State
	}
	type out struct {
		Broken   bool
		Revision int64
		State    review.State
	}
	leancontract.Replay(t, "fuelings/history", func(c []entry) out {
		var history []review.Entry
		for _, e := range c {
			stored := review.Entry{Kind: e.Kind, Revision: e.Revision, State: e.State}
			if e.Kind == review.Return || e.Kind == review.Reject {
				stored.Reason = "Synthetic"
			}
			history = append(history, stored)
		}
		revision, state, err := app.Standing(history)
		if err != nil {
			return out{Broken: true}
		}
		return out{Revision: revision, State: state}
	})
}

// leanValues has a value that can be read, and one that cannot, for each key of the form.
var leanValues = map[string][2]any{
	"asset_id": {id(10), strings.ToUpper(id(10))}, "responsible_employee_id": {id(30), "driver"},
	"product": {"DIESEL_S10", "LPG_P13"}, "unit": {"L", "M3"}, "quantity": {"150000", "0"}, "paid_total": {"97350", "097350"},
	"fill": {"FULL", "HALF"}, "payer": {"COMPANY", "SUPPLIER"}, "payment_method": {"FUEL_CARD", "BARTER"},
	"discount": {"500", "1000000000001"}, "unit_price": {"6490", "1000001"}, "unit_price_text": {"6,490", ""},
	"reading": {
		map[string]any{"meter_id": id(11), "segment_id": id(12), "reading_id": id(13), "kind": "ODOMETER", "value": "184190000"},
		map[string]any{"meter_id": id(11), "segment_id": id(12), "reading_id": id(13), "kind": "ODOMETER", "value": "-1"}},
	"missing_reading_reason": {"Odometer display broken", "  "}, "trip_id": {id(50), "trip"}, "contracted_supplier_id": {id(51), "supplier"},
}

func TestLeanContractSubmitForm(t *testing.T) {
	type in struct {
		Required, Optional map[string]string
		Place              string
	}
	places := map[string]any{
		"EMPTY": nil, "NOT_FOUND": map[string]any{"kind": "NOT_FOUND", "name": "Synthetic place"},
		"BLANK":           map[string]any{"kind": "NOT_FOUND", "name": " "},
		"CATALOG_STATION": map[string]any{"kind": "CATALOG_STATION", "station_id": id(52)},
		"ORG_SUPPLIER":    map[string]any{"kind": "ORG_SUPPLIER", "supplier_id": id(53)},
		"INTERNAL_TANK":   map[string]any{"kind": "INTERNAL_TANK", "tank_id": id(54)},
		"GARAGE":          map[string]any{"kind": "GARAGE", "name": "Synthetic place"},
	}
	leancontract.Replay(t, "fuelings/submit-form", func(c in) string {
		op := operation(t, func(_, p map[string]any) {
			clear(p)
			for _, part := range []map[string]string{c.Required, c.Optional} {
				for key, sent := range part {
					switch sent {
					case "EMPTY":
						p[key] = nil
					case "GOOD":
						p[key] = leanValues[key][0]
					case "BAD":
						p[key] = leanValues[key][1]
					}
				}
			}
			if c.Place != "ABSENT" {
				p["place"] = places[c.Place]
			}
		})
		switch _, err := app.ParseOperation(op); {
		case err == nil:
			return "ACCEPTED"
		case errors.Is(err, app.ErrUnsupported):
			return "UNAVAILABLE"
		case errors.Is(err, app.ErrMalformed):
			return "MALFORMED"
		default:
			t.Fatalf("unknown answer %v", err)
			return ""
		}
	})
}
