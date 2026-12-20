package main

import (
	"strings"
	"testing"
)

func TestRevendasRequiresOperatorAndNeverEchoesProviderReferences(t *testing.T) {
	for _, command := range []string{"health", "queue", "match"} {
		err := run([]string{"revendas", command}, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), "operator identity required") {
			t.Fatal("anonymous recovery was not refused")
		}
	}
	const synthetic = "cs_test_synthetic"
	for _, args := range [][]string{
		{"revendas", "health", "--case", synthetic},
		{"revendas", "health", "--after", ""},
		{"revendas", "queue", "--after", synthetic},
		{"revendas", "match", "--case", synthetic},
		{"revendas", "match", "--session", synthetic},
		{"revendas", "resolve", "--case", synthetic},
		{"revendas", "queue", "--operator", "  "},
	} {
		err := run(args, func(string) string { return "restricted" })
		if err == nil || strings.Contains(err.Error(), synthetic) {
			t.Fatal("invalid arguments accepted or disclosed")
		}
	}
}
