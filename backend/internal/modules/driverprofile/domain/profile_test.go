package domain

import "testing"

func TestRankingUsesUnambiguousStationScopes(t *testing.T) {
	for _, args := range [][2]string{{"", ""}, {"MT", ""}, {"MT", "5103403"}} {
		if !ValidScope(args[0], args[1]) {
			t.Errorf("invalid valid scope: %v", args)
		}
	}
	for _, args := range [][2]string{{"", "5103403"}, {"XX", ""}, {"MT", "short"}, {"SP", "5103403"}, {"mt", ""}} {
		if ValidScope(args[0], args[1]) {
			t.Errorf("ambiguous scope allowed: %v", args)
		}
	}
	if !ValidAlias("abcd-2345-ghjk") || ValidAlias("account@example.invalid") || ValidAlias("../photo") {
		t.Fatal("alias privacy")
	}
}
