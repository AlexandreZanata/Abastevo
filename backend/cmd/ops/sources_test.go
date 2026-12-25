package main

import (
	"bytes"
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

func TestSourcesCheckReadsLocalFiles(t *testing.T) {
	const cases = "../../../contracts/testdata/anp-source/cases/"
	none := func(string) string { return "" }
	var out bytes.Buffer
	if err := runSources([]string{"check", cases + "original.xlsx"}, none, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "week 2026-06-07") || !strings.Contains(out.String(), "nothing against it") {
		t.Errorf("answer = %s", out.String())
	}
	out.Reset()
	err := runSources([]string{"check", cases + "original.xlsx", cases + "unit-kilogram.xlsx"}, none, &out)
	if err == nil || err.Error() != "1 of 2 files would be held" || !strings.Contains(out.String(), "held         unit-mismatch: ") {
		t.Errorf("a wrong unit = %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "11222333000181") {
		t.Error("the answer shows a CNPJ")
	}
	if err := runSources([]string{"check", cases + "absent.xlsx"}, none, &out); err == nil {
		t.Error("a file that does not exist was read")
	}
	if err := runSources([]string{"check"}, none, &out); err == nil {
		t.Error("no file was named")
	}
}
