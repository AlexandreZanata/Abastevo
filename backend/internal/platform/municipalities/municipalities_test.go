package municipalities

import "testing"

func TestEveryNameFindsItsOwnCode(t *testing.T) {
	table := load()
	if len(table.byCode) < 5570 || len(table.byName) != len(table.byCode) {
		t.Fatalf("%d codes, %d names: two cities of one state share a name", len(table.byCode), len(table.byName))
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
