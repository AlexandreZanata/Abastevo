package application_test

import (
	"errors"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
	"strings"
	"testing"
)

func TestSignedFuelingAuthorChanges(t *testing.T) {
	parse := func(kind string, revision any, body map[string]any) (app.AuthorChange, error) {
		t.Helper()
		return app.ParseAuthorChange(operation(t, func(e, _ map[string]any) {
			e["type"], e["payload"] = kind, body
			e["entity"].(map[string]any)["expected_revision"] = revision
		}))
	}
	input := map[string]any{"quantity": "120000", "paid_total": "77880", "fill": "FULL", "receipt_document_id": id(55)}
	corrected, err := parse("fueling.correct", 1, input)
	if err != nil || corrected.Quantity != 120000 || corrected.Paid != 77880 || corrected.Fill != "FULL" || corrected.ReceiptID != id(55) {
		t.Fatal("valid correction rejected", err)
	}
	for key, bad := range map[string]any{"paid_total": 77880, "quantity": "01", "fill": "full", "receipt_document_id": "invalid", "trip_id": id(21)} {
		old, had := input[key]
		input[key] = bad
		if _, err := parse("fueling.correct", 1, input); !errors.Is(err, app.ErrMalformed) {
			t.Fatal("invalid correction", key)
		}
		if had {
			input[key] = old
		} else {
			delete(input, key)
		}
	}
	if _, err := parse("fueling.correct", nil, input); !errors.Is(err, app.ErrMalformed) {
		t.Fatal("revision absent")
	}
	if _, err := parse("fueling.cancel", 1, map[string]any{"reason": strings.Repeat("a", 281)}); !errors.Is(err, app.ErrMalformed) {
		t.Fatal("long reason admitted")
	}
	cancel, err := parse("fueling.cancel", 1, map[string]any{"reason": ""})
	if err != nil {
		t.Fatal(err)
	}
	actor := review.Identity{Accounts: []string{id(1)}, Memberships: []string{id(3)}, Employees: []string{id(30)}}
	facts := review.Facts{Actor: actor, Author: actor, Permitted: true}
	history := []review.Entry{{Kind: review.Submit, State: review.Submitted, Revision: 1}, {Kind: review.Open, State: review.InReview, Revision: 1}, {Kind: review.Return, State: review.Returned, Revision: 1, Reason: "Synthetic mismatch"}}
	for _, n := range []int{1, 2, 3} {
		entry, err := cancel.Next(history[:n], facts)
		if n == 2 && !errors.Is(err, review.ErrConflict) || n != 2 && (err != nil || entry.State != review.Cancelled || entry.Revision != 1) {
			t.Fatal("invalid cancellation", n, err)
		}
		entry, err = corrected.Next(history[:n], facts)
		if n != 3 && !errors.Is(err, review.ErrConflict) || n == 3 && (err != nil || entry.State != review.Submitted || entry.Revision != 2) {
			t.Fatal("invalid correction", n, err)
		}
	}
	facts.Actor = review.Identity{Accounts: []string{id(18)}, Memberships: []string{id(19)}, Employees: []string{id(20)}}
	if _, err := corrected.Next(history, facts); !errors.Is(err, review.ErrForbidden) {
		t.Fatal("non-author correction", err)
	}
}
