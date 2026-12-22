package kernel

import "testing"

// The digit count may only skip the expression, never change its answer.
func FuzzCPFTokenShortcutMatchesTheExpression(f *testing.F) {
	for _, seed := range []string{"", "Posto 7", "JOAO 12345678901", "123.456.789-01", "1234567890", "a12345678901", "12345678901 98765432100", "１２３４５６７８９０１"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if HasCPFShapedToken(text) != cpfShapedToken.MatchString(text) {
			t.Fatalf("%q", text)
		}
	})
}

func BenchmarkPublicStationName(b *testing.B) {
	for b.Loop() {
		PublicStationName("AUTO POSTO SAO JORGE DA RODOVIA LTDA", "")
	}
}
