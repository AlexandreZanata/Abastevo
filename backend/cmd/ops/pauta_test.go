package main

import (
	"strings"
	"testing"
)

func TestPautaRequiresOperatorAndNeverEchoesProviderReferences(t *testing.T) {
	for _, command := range []string{"health", "queue", "match"} {
		err := run([]string{"pauta", command}, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), "operator identity required") {
			t.Fatal("anonymous recovery was not refused")
		}
	}
	const synthetic = "cs_test_synthetic"
	for _, args := range [][]string{
		{"pauta", "health", "--case", synthetic},
		{"pauta", "health", "--after", ""},
		{"pauta", "queue", "--after", synthetic},
		{"pauta", "match", "--case", synthetic},
		{"pauta", "match", "--session", synthetic},
		{"pauta", "resolve", "--case", synthetic},
		{"pauta", "queue", "--operator", "  "},
	} {
		err := run(args, func(string) string { return "restricted" })
		if err == nil || strings.Contains(err.Error(), synthetic) {
			t.Fatal("invalid arguments accepted or disclosed")
		}
	}
}
