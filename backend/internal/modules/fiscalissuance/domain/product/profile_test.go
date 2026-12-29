package product

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestDeclaredProfile(t *testing.T) {
	p := Profile{Description: "Filtro (teste) - ação", NCM: "01012100", Origin: "0", GTIN: "SEM GTIN"}
	if !p.Valid() {
		t.Fatal("ordinary declaration")
	}
	for _, n := range []int{8, 12, 13, 14} {
		v := p
		v.GTIN = strings.Repeat("0", n-2) + "17"
		v.CEST = "0100100"
		v.Origin = "8"
		v.Description = strings.Repeat("Ç", 120)
		if !v.Valid() {
			t.Fatal("valid GTIN length", n)
		}
		for i := range n {
			w := v
			w.GTIN = v.GTIN[:i] + "4" + v.GTIN[i+1:]
			if w.Valid() {
				t.Fatal("incorrect check digit", n, i)
			}
		}
	}
	for _, bad := range []string{"", " ", strings.Repeat("x", 121), " descrição", "ação ", "a\nb", "\u00ad", "\u00a0", "🙂", "a\u0080b", "<teste>\x00"} {
		v := p
		v.Description = bad
		if v.Valid() {
			t.Fatal("invalid description")
		}
	}
	for _, bad := range []string{"", "01", "00000000", "0101.21.00", "12345678\n", "123456７8", "0123456A"} {
		v := p
		v.NCM = bad
		if v.Valid() {
			t.Fatal("invalid NCM")
		}
	}
	for _, bad := range []string{"", "9", "00", " 0", "a"} {
		v := p
		v.Origin = bad
		if v.Valid() {
			t.Fatal("invalid origin")
		}
	}
	for _, bad := range []string{"0000000", "0", "01234567", "1a34567", "012 234"} {
		v := p
		v.CEST = bad
		if v.Valid() {
			t.Fatal("invalid CEST")
		}
	}
	for _, bad := range []string{"", "SEM GTIN ", "sem gtin", "00000000", "1234567", "0000000017", "123456789012345", "012345A7", "12345670x", "12345678"} {
		v := p
		v.GTIN = bad
		if v.Valid() {
			t.Fatal("invalid GTIN")
		}
	}
	if strings.Contains(fmt.Sprintf("%+v %#v %s", p, p, slog.AnyValue(p).Resolve()), p.Description) {
		t.Fatal("unsafe diagnostics")
	}
}
