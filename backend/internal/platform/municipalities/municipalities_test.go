package municipalities

import "testing"

func TestEveryNameFindsItsOwnCode(t *testing.T) {
	table := load()
	if len(table.byCode) < 5570 || len(table.byName) != len(table.byCode) {
		t.Fatalf("%d codes, %d names: two cities of one state share a name", len(table.byCode), len(table.byName))
	}
	for name, code := range table.joined {
		if other, taken := table.byName[name]; taken {
			t.Errorf("%s names %s and, without its apostrophe, %s", name, other, code)
		}
	}
	for code, entry := range table.byCode {
		if found, ok := Code(entry.UF, entry.Name); !ok || found != code {
			t.Errorf("%s/%s = %q, want %s", entry.UF, entry.Name, found, code)
		}
	}
}

// The ANP sheet writes the state by name, without accents, and keeps hyphens.
func TestCodeReadsTheSpellingOfTheANPSheet(t *testing.T) {
	for _, c := range []struct{ state, city, want string }{
		{"RONDONIA", "JI-PARANA", "1100122"},
		{"RO", "Ji-Paraná", "1100122"},
		{"MATO GROSSO", "RONDONOPOLIS", "5107602"},
		{"DISTRITO FEDERAL", "BRASILIA", "5300108"},
		{"MATO GROSSO DO SUL", "CAMPO GRANDE", "5002704"},
		{"RIO GRANDE DO SUL", "SANTANA DO LIVRAMENTO", "4317103"},
		{"RS", "Sant'Ana do Livramento", "4317103"},
	} {
		if got, ok := Code(c.state, c.city); !ok || got != c.want {
			t.Errorf("Code(%q, %q) = %q, %v, want %s", c.state, c.city, got, ok, c.want)
		}
	}
	for _, c := range [][2]string{{"", ""}, {"-", "-"}, {"SAO PAULO", "RONDONOPOLIS"}, {"XX", "BRASILIA"}} {
		if got, ok := Code(c[0], c[1]); ok {
			t.Errorf("Code(%q, %q) = %q, want unknown", c[0], c[1], got)
		}
	}
}

func TestEveryCityOpensWithTheCodeOfItsState(t *testing.T) {
	table := load()
	if len(table.states) != 27 {
		t.Fatalf("%d states", len(table.states))
	}
	for code, entry := range table.byCode {
		if state, ok := StateCode(entry.UF); !ok || state != code[:2] {
			t.Errorf("%s = %q, but %s is %s", entry.UF, state, entry.Name, code)
		}
	}
	if code, ok := StateCode("XX"); ok {
		t.Errorf("XX = %q", code)
	}
}
