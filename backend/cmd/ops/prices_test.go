package main

import "testing"

func TestPricesArguments(t *testing.T) {
	none := func(string) string { return "" }
	if weeks, err := parsePricesArgs([]string{"history", "--weeks", "105", "--operator", "owner"}, none); err != nil || weeks != 105 {
		t.Fatalf("history = %d, %v", weeks, err)
	}
	if weeks, err := parsePricesArgs([]string{"compare", "--operator", "owner"}, none); err != nil || weeks != 0 {
		t.Fatalf("compare = %d, %v", weeks, err)
	}
	for name, args := range map[string][]string{
		"nothing":         nil,
		"no operator":     {"history", "--weeks", "105"},
		"no weeks":        {"history", "--operator", "owner"},
		"too many weeks":  {"history", "--weeks", "121", "--operator", "owner"},
		"compare a count": {"compare", "--weeks", "4", "--operator", "owner"},
		"other command":   {"erase", "--operator", "owner"},
		"loose text":      {"compare", "--operator", "owner", "now"},
	} {
		if _, err := parsePricesArgs(args, none); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
