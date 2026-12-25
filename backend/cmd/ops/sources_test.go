package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSourcesArguments(t *testing.T) {
	none := func(string) string { return "" }
	checksum := "sha256:" + strings.Repeat("a1", 32)
	if parsed, err := parseSourcesArgs(nil, none); err != nil || parsed.accept || parsed.weeks != 12 {
		t.Fatalf("list = %+v, %v", parsed, err)
	}
	accept := func(change ...string) []string {
		args := []string{
			"accept", "--source", "anp-survey", "--checksum", checksum, "--reasons", "price-jump, row-drop",
			"--text", "the tax changed", "--operator", "op-7",
		}
		for i := 0; i < len(change); i += 2 {
			args[slices.Index(args, change[i])+1] = change[i+1]
		}
		return args
	}
	parsed, err := parseSourcesArgs(accept(), none)
	if err != nil || !parsed.accept || parsed.decision.Checksum != checksum || !slices.Equal(parsed.decision.Reasons, []string{"price-jump", "row-drop"}) ||
		parsed.decision.Note != "the tax changed" || parsed.decision.OperatorID != "op-7" {
		t.Fatalf("accept = %+v, %v", parsed, err)
	}
	for name, args := range map[string][]string{
		"loose text":         {"now"},
		"no weeks":           {"--weeks", "0"},
		"too many weeks":     {"--weeks", "53"},
		"another source":     accept("--source", "anp-quality"),
		"a short checksum":   accept("--checksum", "sha256:a1a1"),
		"no reasons":         accept("--reasons", ""),
		"no text":            accept("--text", "  "),
		"a long text":        accept("--text", strings.Repeat("a", 501)),
		"no operator":        accept()[:9],
		"text after the end": append(accept(), "yes"),
	} {
		if _, err := parseSourcesArgs(args, none); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}
