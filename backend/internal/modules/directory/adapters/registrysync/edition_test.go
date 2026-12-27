package registrysync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const casesDir = "../../../../../../contracts/testdata/anp-source/cases/"

// anpHeader has the thirteen columns in the order of ANP.
const anpHeader = "CODIGOISIMP;AUTORIZACAO;DATAPUBLICACAO;RAZAOSOCIAL;CNPJ;ENDERECO;COMPLEMENTO;BAIRRO;CEP;UF;MUNICIPIO;BANDEIRA;DATAVINCULACAO\n"

// syntheticStation is the line of one invented station. Its CNPJ has no valid
// check digits, which are the matter of the preparer.
func syntheticStation(i int) []string {
	brand := ""
	if i%10 < 6 {
		brand = "BRANCA"
	}
	return []string{fmt.Sprint(i), "SP/0001", "01/03/2024", fmt.Sprintf("Posto São João %d Ltda", i), fmt.Sprintf("%012d00", i+1), fmt.Sprintf("Rua Três %d", i),
		"", "Centro", "01000-000", "SP", "São Paulo", brand, "10/03/2024"}
}

const nameColumn, cnpjColumn, streetColumn, brandColumn = 3, 4, 5, 11

// writeEdition writes an edition of n stations, with the lines that change gives.
// It returns no line for a station that is left out, and can return more than one.
func writeEdition(t *testing.T, n int, change func(i int, station []string) [][]string) string {
	t.Helper()
	dir := t.TempDir()
	var text strings.Builder
	text.WriteString(anpHeader)
	for i := range n {
		lines := [][]string{syntheticStation(i)}
		if change != nil {
			lines = change(i, lines[0])
		}
		for _, line := range lines {
			text.WriteString(strings.Join(line, ";") + "\n")
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "registry.csv"), []byte(text.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// held returns the code that holds an edition, "" for an accepted one.
func held(t *testing.T, err error) string {
	t.Helper()
	var refusal Refusal
	if err != nil && !errors.As(err, &refusal) {
		t.Fatalf("the edition failed without a reason: %v", err)
	}
	return refusal.Reason
}

// The forms that the layout accepts are one edition, and the others are held with
// the code of the contract.
func TestEveryKnownFormIsTheSameEdition(t *testing.T) {
	var index struct{ Files []struct{ File, Hold string } }
	raw, err := os.ReadFile(casesDir + "registry-cases-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &index); err != nil || len(index.Files) < 14 {
		t.Fatal(len(index.Files), err)
	}
	place := func(name string) string {
		dir := t.TempDir()
		raw, err := os.ReadFile(casesDir + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "registry.csv"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	original := place("registry-original.csv")
	for _, file := range index.Files {
		t.Run(file.File, func(t *testing.T) {
			report, err := AnalyzeRegistryEdition(original, place(file.File))
			if got := held(t, err); got != file.Hold {
				t.Fatalf("held with %q, want %q", got, file.Hold)
			}
			if file.Hold == "" && (report.Rows != 3 || report.Unchanged != 3) {
				t.Errorf("another edition: %+v", report)
			}
		})
	}
}

func TestAFewBadLinesAreSetAside(t *testing.T) {
	bad := func(count int, kind func(station []string) [][]string) func(int, []string) [][]string {
		return func(i int, station []string) [][]string {
			if i < count {
				return kind(station)
			}
			return [][]string{station}
		}
	}
	with := func(station []string, column int, value string) []string {
		other := append([]string(nil), station...)
		other[column] = value
		return other
	}
	kinds := map[string]func([]string) [][]string{
		"a CNPJ that is none": func(s []string) [][]string { return [][]string{with(s, cnpjColumn, "invalid")} },
		"a short line":        func(s []string) [][]string { return [][]string{s[:7]} },
		"a line twice":        func(s []string) [][]string { return [][]string{s, s} },
		"another line":        func(s []string) [][]string { return [][]string{s, with(s, streetColumn, "Rua Quatro 4")} },
	}
	for name, kind := range kinds {
		for count, want := range map[int]string{3: "", 11: "quarantine-share"} {
			t.Run(fmt.Sprintf("%s, %d in 1000", name, count), func(t *testing.T) {
				report, err := AnalyzeRegistryEdition("", writeEdition(t, 1000, bad(count, kind)))
				if got := held(t, err); got != want {
					t.Fatalf("held with %q, want %q", got, want)
				}
				if want == "" && (report.SetAside != count || report.Rows < 997) {
					t.Errorf("%+v", report)
				}
			})
		}
	}
}

// A quote that is never closed joins the lines up to the next one. All of them count
// as set aside, and a literal quote in a cell is no reason to.
func TestAQuoteThatStaysOpenCountsEveryLineItTakes(t *testing.T) {
	for closing, want := range map[int]string{12: "", 13: "quarantine-share"} {
		report, err := AnalyzeRegistryEdition("", writeEdition(t, 1000, func(i int, station []string) [][]string {
			switch i {
			case 3:
				station[streetColumn] = `"Rua Três 3`
			case closing:
				station[streetColumn] = `Rua Três"`
			case 500:
				station[streetColumn] = `"Vila" Três "B" 5`
			}
			return [][]string{station}
		}))
		if got := held(t, err); got != want {
			t.Errorf("up to line %d: held with %q, want %q", closing, got, want)
		}
		if want == "" && (report.SetAside != 10 || report.Rows != 990) {
			t.Errorf("%+v", report)
		}
	}
}

// The preparer also sets aside what only it can judge, and both kinds count together.
func TestSetAsideAndRepeatedLinesShareOneLimit(t *testing.T) {
	for counts, want := range map[string]string{
		`{"input":1000,"accepted":990,"duplicates":5,"quarantined":5}`:  "",
		`{"input":1000,"accepted":989,"duplicates":6,"quarantined":5}`:  "quarantine-share",
		`{"input":1000,"accepted":0,"duplicates":0,"quarantined":1000}`: "quarantine-share",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"counts":{"registry-13col":`+counts+`}}`), 0600); err != nil {
			t.Fatal(err)
		}
		if got := held(t, ValidateRegistryAdmission(dir)); got != want {
			t.Errorf("%s: held with %q, want %q", counts, got, want)
		}
	}
}

// An edition of good form that says something else of too many stations is held,
// and another way to write the same words is no change.
func TestAnEditionThatSaysSomethingElseIsHeld(t *testing.T) {
	first := func(count, column int, value string) func(int, []string) [][]string {
		return func(i int, station []string) [][]string {
			if i < count {
				station[column] = value
			}
			return [][]string{station}
		}
	}
	for name, test := range map[string]struct {
		change func(i int, station []string) [][]string
		want   string
	}{
		"the same":                              {nil, ""},
		"one in five has another street":        {first(200, streetColumn, "Rua Quatro 4"), ""},
		"one in four has another street":        {first(250, streetColumn, "Rua Quatro 4"), "stations-changed"},
		"one in four has another name":          {first(250, nameColumn, "Posto Azul"), "stations-changed"},
		"every brand is empty":                  {first(1000, brandColumn, ""), "column-emptied"},
		"every authorization is empty":          {first(1000, 1, " "), "column-emptied"},
		"a column that was always empty is so":  {first(1000, 6, ""), ""},
		"one in four has another authorization": {first(250, 1, "SP/0002"), ""},
		"one station in five is missing": {func(i int, station []string) [][]string {
			if i < 200 {
				return nil
			}
			return [][]string{station}
		}, ""},
		"more than one station in five is missing": {func(i int, station []string) [][]string {
			if i < 201 {
				return nil
			}
			return [][]string{station}
		}, "row-drop"},
		"all in lower case and without accents": {func(_ int, station []string) [][]string {
			for i, cell := range station {
				if i != cnpjColumn {
					station[i] = strings.NewReplacer("ã", "a", "ê", "e", "-", "").Replace(strings.ToLower(cell))
				}
			}
			return [][]string{station}
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			current := writeEdition(t, 1000, test.change)
			_, err := AnalyzeRegistryEdition(writeEdition(t, 1000, nil), current)
			if got := held(t, err); got != test.want {
				t.Fatalf("held with %q, want %q", got, test.want)
			}
			if _, err := os.Stat(filepath.Join(current, "edition-report.json")); (err == nil) != (test.want == "") {
				t.Error("only an accepted edition has a report", err)
			}
		})
	}
	// A few stations say nothing about a whole edition.
	if _, err := AnalyzeRegistryEdition(writeEdition(t, 99, nil), writeEdition(t, 99, first(99, brandColumn, ""))); err != nil {
		t.Error(err)
	}
}
