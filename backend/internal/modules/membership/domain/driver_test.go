package domain_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
)

// B-BR-EMP-690: known categories, each once, in one order; both optional.
func TestDriverLicenceKeepsOnlyKnownFacts(t *testing.T) {
	v, err := d.CanonicalDriverLicence(d.DriverLicence{Categories: []string{"D", "ACC", "A"}, ExpiryDay: "2027-02-28"})
	if err != nil || !slices.Equal(v.Categories, []string{"A", "ACC", "D"}) || v.ExpiryDay != "2027-02-28" || !v.Informed() {
		t.Fatal("canonical licence", err)
	}
	for _, partial := range []d.DriverLicence{{Categories: []string{"B"}}, {ExpiryDay: "2027-02-28"}} {
		if v, err := d.CanonicalDriverLicence(partial); err != nil || !v.Informed() || v.Categories == nil {
			t.Fatal("a missing fact is allowed", err)
		}
	}
	if v, err := d.CanonicalDriverLicence(d.DriverLicence{}); err != nil || v.Informed() {
		t.Fatal("no facts", err)
	}
	for name, bad := range map[string]d.DriverLicence{
		"unknown category":  {Categories: []string{"F"}},
		"lower case":        {Categories: []string{"b"}},
		"joined categories": {Categories: []string{"AB"}},
		"repeated":          {Categories: []string{"B", "B"}},
		"too many":          {Categories: []string{"A", "ACC", "B", "C", "D", "E", "A"}},
		"unreal day":        {ExpiryDay: "2027-02-30"},
		"year zero":         {ExpiryDay: "0000-01-01"},
		"an instant":        {ExpiryDay: "2027-02-28T00:00:00Z"},
		"Brazilian order":   {ExpiryDay: "28/02/2027"},
	} {
		if _, err := d.CanonicalDriverLicence(bad); !errors.Is(err, d.ErrInvalid) {
			t.Error(name, err)
		}
	}
	if shown := fmt.Sprintf("%v %+v %#v", v, v, v); strings.Contains(shown, "2027") || strings.Contains(shown, "ACC") {
		t.Fatal("licence facts reached a log line")
	}
}

// B-BR-EMP-692: the last valid day is included, and what is missing is never
// answered as eligible.
func TestDriverEligibilityFollowsTheLocalDay(t *testing.T) {
	both := []string{"B"}
	for _, c := range []struct {
		name, expiry, day string
		categories        []string
		want              d.DriverEligibility
	}{
		{"before the last day", "2027-01-31", "2027-01-30", both, d.DriverEligible},
		{"on the last day", "2027-01-31", "2027-01-31", both, d.DriverEligible},
		{"the day after", "2027-01-31", "2027-02-01", both, d.DriverExpired},
		{"the year after", "2026-12-31", "2027-01-01", both, d.DriverExpired},
		{"nothing informed", "", "2027-01-31", nil, d.DriverNotInformed},
		{"no last day", "", "2027-01-31", both, d.DriverNotInformed},
		{"no category", "2027-01-31", "2027-01-31", nil, d.DriverNotInformed},
		{"no category and over", "2027-01-31", "2027-02-01", nil, d.DriverExpired},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := d.DriverLicence{Categories: c.categories, ExpiryDay: c.expiry}.Eligibility(c.day)
			if err != nil || got != c.want {
				t.Fatal(got, err)
			}
		})
	}
	for _, day := range []string{"", "2027-02-30", "today"} {
		if _, err := (d.DriverLicence{Categories: both, ExpiryDay: "2027-01-31"}).Eligibility(day); !errors.Is(err, d.ErrInvalid) {
			t.Fatal("an unknown day decided something", day, err)
		}
	}
	if _, err := (d.DriverLicence{Categories: []string{"Z"}, ExpiryDay: "2099-01-31"}).Eligibility("2027-01-31"); !errors.Is(err, d.ErrInvalid) {
		t.Fatal("a corrupt category was answered", err)
	}
}
