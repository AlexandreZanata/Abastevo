package ncm

import (
	"strings"
	"testing"
)

func TestNCMEdition(t *testing.T) {
	for _, code := range []string{"01012100", "38249983", "84212300", "97069000", "01234567", "99999999", "8421.23.00", "8421230", "842123000", "", "00000000"} {
		want := code == "01012100" || code == "38249983" || code == "84212300" || code == "97069000"
		got, ok := Lookup(code)
		if !ok || got.Edition != "2026-12-10" || got.Listed != want {
			t.Fatalf("unexpected lookup of synthetic %q", code)
		}
	}
}

func TestNCMExactMembershipAndIntegrity(t *testing.T) {
	if !verified(codes) || verified("") || verified(codes[:len(codes)-1]) ||
		verified(strings.Replace(codes, "84212300", "84212301", 1)) {
		t.Fatal("unexpected pin decision")
	}
	prev := ""
	for code := range strings.SplitSeq(strings.TrimSuffix(codes, "\n"), "\n") {
		if code <= prev || len(code) != 8 || strings.Trim(code, "0123456789") != "" {
			t.Fatal("ambiguous official reference")
		}
		result, ok := Lookup(code)
		if !ok || !result.Listed {
			t.Fatal("unreachable official code")
		}
		prev = code
	}
}

func BenchmarkNCM(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		Lookup("84212300")
	}
}
