package anp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

const casesDir = "../../../../../../contracts/testdata/anp-source/cases/"

// The forms of a file that a reader accepts give the cells of the original one,
// and the others give a reason of the contract and no row. The files whose values
// are written in another way are read by the import tests.
func TestSharedCasesGiveTheSameCells(t *testing.T) {
	raw, err := os.ReadFile(casesDir + "cases-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Files []struct{ File, Hold string } `json:"files"`
		Rows  []json.RawMessage             `json:"rows"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	read := func(name string) ([]map[string]string, error) {
		data, err := os.ReadFile(filepath.Join(casesDir, name))
		if err != nil {
			t.Fatal(err)
		}
		var rows []map[string]string
		_, err = Parser{Limits: DefaultLimits()}.ParseSheet(data, "", func(row Row) error {
			for key, text := range row.Cells {
				if text == "" {
					delete(row.Cells, key)
				}
			}
			rows = append(rows, row.Cells)
			return nil
		})
		return rows, err
	}
	want, err := read("original.xlsx")
	if err != nil || len(want) != len(index.Rows) {
		t.Fatalf("original: %d rows, %v", len(want), err)
	}
	form := map[string]bool{
		domain.HoldMissingColumn: true, domain.HoldAmbiguousColumn: true, domain.HoldSheetsDiffer: true,
		domain.HoldSummaryFile: true, domain.HoldUnreadableFormat: true,
	}
	otherValues := map[string]bool{"text-values.xlsx": true, "product-spellings.xlsx": true}
	for _, file := range index.Files {
		t.Run(file.File, func(t *testing.T) {
			got, err := read(file.File)
			if form[file.Hold] {
				var refusal *FormError
				if !errors.As(err, &refusal) || refusal.Code != file.Hold || refusal.Detail == "" || len(got) != 0 {
					t.Errorf("%d rows, %v; want %s", len(got), err, file.Hold)
				}
				return
			}
			if err != nil || len(got) != len(want) {
				t.Fatalf("%d rows, %v", len(got), err)
			}
			if file.Hold == "" && !otherValues[file.File] && !reflect.DeepEqual(got, want) {
				t.Errorf("rows = %v", got)
			}
		})
	}
}

// Every name of the contract finds its column, and a second column with a name of
// the same needed column holds the file.
func TestEveryKnownNameFindsItsColumn(t *testing.T) {
	titles := []string{"CNPJ", "PRODUTO", "PREÇO", "DATA", "UNIDADE DE MEDIDA", "MUNICÍPIO", "ESTADO", "RAZÃO", "FANTASIA"}
	values := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}
	sheet := func(titles ...string) ([]Row, error) {
		rows := map[int][]cellSpec{10: nil, 11: nil}
		for i, title := range titles {
			rows[10] = append(rows[10], strCell(title))
			rows[11] = append(rows[11], strCell(append(values, "10")[i]))
		}
		var got []Row
		_, err := testParser().ParseSheet(buildXLSX(t, "S", nil, rows), "", func(row Row) error { got = append(got, row); return nil })
		return got, err
	}
	for _, column := range anpsource.Columns(anpsource.Station) {
		at := -1
		for i, title := range titles {
			if key, _ := anpsource.ColumnKey(anpsource.Station, title); key == column.Key {
				at = i
			}
		}
		if at < 0 {
			continue
		}
		for _, name := range column.Names {
			named := append([]string{}, titles...)
			named[at] = strings.ToLower(name)
			got, err := sheet(named...)
			if err != nil || len(got) != 1 || got[0].Cells[column.Key] != values[at] {
				t.Errorf("%s as %q: %v, %v", column.Key, name, got, err)
			}
			got, err = sheet(append(named, column.Names[0])...)
			var refusal *FormError
			if column.Required && (!errors.As(err, &refusal) || refusal.Code != domain.HoldAmbiguousColumn || !strings.HasPrefix(refusal.Detail, column.Key)) {
				t.Errorf("two columns of %s: %v, %v", column.Key, got, err)
			}
			if !column.Required && (err != nil || got[0].Cells[column.Key] != "") {
				t.Errorf("two columns of %s were read: %v, %v", column.Key, got, err)
			}
		}
	}
}
