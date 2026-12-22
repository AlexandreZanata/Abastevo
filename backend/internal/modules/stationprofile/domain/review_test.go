package domain

import (
	"errors"
	"testing"
)

func TestCheckReview_BO33_BO35(t *testing.T) {
	good := ReviewFacts{State: "in_review", UsableDocuments: 1, AccountActive: true, RequestedCNPJ: "11222333000181", RegisteredCNPJ: "11222333000181"}
	all := ReviewChecks{Identity: true, Authority: true, Registry: true}
	with := func(change func(*ReviewFacts)) ReviewFacts { f := good; change(&f); return f }
	for name, tc := range map[string]struct {
		decision string
		checks   ReviewChecks
		facts    ReviewFacts
		want     error
	}{
		"approve":                {DecisionApproved, all, good, nil},
		"approve, company later": {DecisionApproved, all, with(func(f *ReviewFacts) { f.RequestedCNPJ = "" }), nil},
		"deny without document":  {DecisionDenied, ReviewChecks{}, with(func(f *ReviewFacts) { f.UsableDocuments = 0; f.AccountActive = false }), nil},
		"ask for more":           {DecisionMoreInformation, ReviewChecks{}, with(func(f *ReviewFacts) { f.State = "needs_information" }), nil},
		"unknown decision":       {"maybe", all, good, ErrReviewInput},
		"already approved":       {DecisionApproved, all, with(func(f *ReviewFacts) { f.State = "approved" }), ErrReviewClosed},
		"cancelled by the owner": {DecisionDenied, all, with(func(f *ReviewFacts) { f.State = "cancelled" }), ErrReviewClosed},
		"own request, denial":    {DecisionDenied, all, with(func(f *ReviewFacts) { f.OwnRequest = true }), ErrReviewOwn},
		"identity not checked":   {DecisionApproved, ReviewChecks{Authority: true, Registry: true}, good, ErrReviewChecks},
		"authority not checked":  {DecisionApproved, ReviewChecks{Identity: true, Registry: true}, good, ErrReviewChecks},
		"registry not checked":   {DecisionApproved, ReviewChecks{Identity: true, Authority: true}, good, ErrReviewChecks},
		"account deleted":        {DecisionApproved, all, with(func(f *ReviewFacts) { f.AccountActive = false }), ErrReviewAccount},
		"document expired":       {DecisionApproved, all, with(func(f *ReviewFacts) { f.UsableDocuments = 0 }), ErrReviewDocument},
		"company changed":        {DecisionApproved, all, with(func(f *ReviewFacts) { f.RegisteredCNPJ = "11444777000161" }), ErrReviewRegistry},
		"company unknown":        {DecisionApproved, all, with(func(f *ReviewFacts) { f.RequestedCNPJ = ""; f.RegisteredCNPJ = "" }), ErrReviewRegistry},
	} {
		if err := CheckReview(tc.decision, tc.checks, tc.facts); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestNextGrantStatus_BO36(t *testing.T) {
	for _, tc := range []struct{ from, action, to string }{
		{"active", "suspend", "suspended"}, {"suspended", "reactivate", "active"}, {"active", "end", "revoked"}, {"suspended", "end", "revoked"},
		{"suspended", "suspend", ""}, {"active", "reactivate", ""}, {"revoked", "reactivate", ""}, {"revoked", "end", ""}, {"expired", "end", ""}, {"active", "", ""},
	} {
		if to, err := NextGrantStatus(tc.from, tc.action); to != tc.to || (err == nil) != (tc.to != "") {
			t.Errorf("%s %s = %q, %v", tc.from, tc.action, to, err)
		}
	}
}
