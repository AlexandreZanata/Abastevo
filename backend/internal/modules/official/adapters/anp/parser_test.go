package anp

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// cellSpec describes one test cell: inline string, shared-string index or
// raw numeric, with optional formula source (cached value only).
type cellSpec struct {
	str     string
	shared  int
	num     string
	formula string
	hasNum  bool
	hasShr  bool
	isErr   bool
}

func strCell(s string) cellSpec { return cellSpec{str: s} }
func numCell(s string) cellSpec { return cellSpec{num: s, hasNum: true} }
func sharedCell(i int) cellSpec { return cellSpec{shared: i, hasShr: true} }
func errCell(s string) cellSpec { return cellSpec{num: s, hasNum: true, isErr: true} }
func formulaCell(f, cached string) cellSpec {
	return cellSpec{formula: f, num: cached, hasNum: cached != ""}
}

func colName(i int) string {
	name := ""
	for i >= 0 {
		name = string(rune('A'+i%26)) + name
		i = i/26 - 1
	}
	return name
}

// buildXLSX assembles a minimal workbook in memory: one sheet plus an
// optional shared-string table. Rows are 1-based; row 0 entries are skipped
// so headers can sit at any offset (header-shift cases).
func buildXLSX(t *testing.T, sheet string, shared []string, rows map[int][]cellSpec) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	add := func(name, body string) {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("[Content_Types].xml", `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)
	add("_rels/.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`)
	add("xl/workbook.xml", `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="`+sheet+`" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	if shared != nil {
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
		for _, s := range shared {
			sb.WriteString("<si><t>" + s + "</t></si>")
		}
		sb.WriteString("</sst>")
		add("xl/sharedStrings.xml", sb.String())
	}
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	maxRow := 0
	for r := range rows {
		if r > maxRow {
			maxRow = r
		}
	}
	for r := 1; r <= maxRow; r++ {
		cells, ok := rows[r]
		if !ok {
			continue
		}
		fmt.Fprintf(&sb, `<row r="%d">`, r)
		for i, c := range cells {
			ref := fmt.Sprintf("%s%d", colName(i), r)
			switch {
			case c.isErr:
				fmt.Fprintf(&sb, `<c r="%s" t="e"><v>%s</v></c>`, ref, c.num)
			case c.formula != "":
				fmt.Fprintf(&sb, `<c r="%s"><f>%s</f>`, ref, c.formula)
				if c.hasNum {
					fmt.Fprintf(&sb, `<v>%s</v>`, c.num)
				}
				sb.WriteString(`</c>`)
			case c.hasShr:
				fmt.Fprintf(&sb, `<c r="%s" t="s"><v>%d</v></c>`, ref, c.shared)
			case c.hasNum:
				fmt.Fprintf(&sb, `<c r="%s"><v>%s</v></c>`, ref, c.num)
			default:
				fmt.Fprintf(&sb, `<c r="%s" t="str"><v>%s</v></c>`, ref, c.str)
			}
		}
		sb.WriteString(`</row>`)
	}
	sb.WriteString(`</sheetData></worksheet>`)
	add("xl/worksheets/sheet1.xml", sb.String())
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// header and line hold every needed column: a sheet without its cities or its
// units is held.
func header() []cellSpec {
	return []cellSpec{
		strCell("CNPJ"), strCell("PRODUTO"), strCell("PREÇO"), strCell("DATA"), strCell("UNIDADE DE MEDIDA"), strCell("MUNICÍPIO"), strCell("ESTADO"),
	}
}

func line(cnpj, product, price, date cellSpec) []cellSpec {
	return []cellSpec{cnpj, product, price, date, strCell("R$ / litro"), strCell("SÃO PAULO"), strCell("SÃO PAULO")}
}

func stationRows() map[int][]cellSpec {
	return map[int][]cellSpec{
		7: header(),
		8: line(strCell("04.218.406/0001-04"), strCell("GASOLINA COMUM"), strCell("5,999"), numCell("45658")),
		9: line(strCell("12ABC345/01DE-35"), strCell("GASOLINA PODIUM"), strCell("7,999"), numCell("45658")),
	}
}

func collect(t *testing.T, p Parser, data []byte, hint string) (string, int, []Row) {
	t.Helper()
	var rows []Row
	sheet, hdr, err := p.Parse(data, hint, func(r Row) error {
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return sheet, hdr, rows
}

func testParser() Parser {
	lim := DefaultLimits()
	lim.MaxRows = 1000
	return Parser{Limits: lim}
}

func TestHeaderShiftAndExactDecimal(t *testing.T) {
	// Headers at row 11 (A07 drift), values byte-exact, no float anywhere.
	rows := map[int][]cellSpec{
		11: header(),
		12: line(strCell("04.218.406/0001-04"), strCell("GASOLINA COMUM"), strCell("5,999"), numCell("45658")),
	}
	data := buildXLSX(t, "DPC", nil, rows)
	sheet, hdr, got := collect(t, testParser(), data, "DPC")
	if sheet != "DPC" || hdr != 11 {
		t.Errorf("sheet=%q hdr=%d, want DPC/11", sheet, hdr)
	}
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	if got[0].Cells["price"] != "5,999" {
		t.Errorf("decimal not preserved: %q", got[0].Cells["price"])
	}
	if got[0].Cells["collected_on"] != "45658" {
		t.Errorf("serial not preserved: %q", got[0].Cells["collected_on"])
	}
	if got[0].Number != 12 {
		t.Errorf("row number = %d, want 12", got[0].Number)
	}
}

func TestUnknownLabelPassesThrough(t *testing.T) {
	data := buildXLSX(t, "DPC", nil, stationRows())
	_, _, got := collect(t, testParser(), data, "DPC")
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	if got[1].Cells["product"] != "GASOLINA PODIUM" {
		t.Errorf("unknown label coerced: %q", got[1].Cells["product"])
	}
}

func TestSharedStringsAndFormulasNeverEvaluate(t *testing.T) {
	shared := []string{"GASOLINA COMUM", "RESUMO"}
	rows := map[int][]cellSpec{
		1: header(),
		2: line(numCell("123"), sharedCell(0), formulaCell("SUM(A1:A9)", "6"), numCell("45658")),
		3: line(numCell("124"), sharedCell(1), formulaCell("SUM(A1:A9)", ""), numCell("45658")),
	}
	data := buildXLSX(t, "DPC", shared, rows)
	_, _, got := collect(t, testParser(), data, "DPC")
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	if got[0].Cells["product"] != "GASOLINA COMUM" {
		t.Errorf("shared string unresolved: %q", got[0].Cells["product"])
	}
	if got[0].Cells["price"] != "6" {
		t.Errorf("cached formula value lost: %q", got[0].Cells["price"])
	}
	if got[1].Cells["price"] != "" {
		t.Errorf("uncached formula evaluated or filled: %q", got[1].Cells["price"])
	}
}

func TestMissingSheetAndColumns(t *testing.T) {
	rows := map[int][]cellSpec{
		1: {strCell("CNPJ"), strCell("PRODUTO")},
		2: {strCell("x"), strCell("GASOLINA COMUM")},
	}
	data := buildXLSX(t, "RESUMO", nil, rows)
	p := testParser()
	var out []Row
	_, _, err := p.Parse(data, "DPC", func(r Row) error {
		out = append(out, r)
		return nil
	})
	if err == nil {
		t.Fatal("missing sheet/columns accepted")
	}
	if !errors.Is(err, ErrMissingColumns) && !errors.Is(err, ErrMissingSheet) {
		t.Errorf("wrong error: %v", err)
	}
}

func TestMalformedZIPAndXML(t *testing.T) {
	p := testParser()
	if _, _, err := p.Parse([]byte("not a zip"), "DPC", func(Row) error { return nil }); !errors.Is(err, ErrMalformed) {
		t.Errorf("garbage accepted: %v", err)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, _ := w.Create("xl/workbook.xml")
	f.Write([]byte(`<?xml version="1.0"?><workbook><sheets><sheet name="DPC"/></sheets>`))
	w.Close()
	if _, _, err := p.Parse(buf.Bytes(), "DPC", func(Row) error { return nil }); err == nil {
		t.Error("truncated XML accepted")
	}
	var evil bytes.Buffer
	w = zip.NewWriter(&evil)
	f, _ = w.Create("xl/workbook.xml")
	f.Write([]byte(`<?xml version="1.0"?><!DOCTYPE x [<!ENTITY a "b">]><workbook/>`))
	w.Close()
	if _, _, err := p.Parse(evil.Bytes(), "DPC", func(Row) error { return nil }); !errors.Is(err, ErrMalformed) {
		t.Errorf("doctype accepted: %v", err)
	}
	// A doctype inside an otherwise VALID workbook must still refuse: this
	// proves the guard itself, not a coincidental missing-sheet failure.
	valid := buildXLSX(t, "DPC", nil, stationRows())
	for _, declaration := range []string{`<!DOCTYPE workbook [<!ENTITY a "b">]>`, `<!doctype workbook>`, `<!Entity a "b">`} {
		withDecl := splicePart(t, valid, "xl/workbook.xml", `<?xml version="1.0"?>`+declaration)
		if _, _, err := p.Parse(withDecl, "DPC", func(Row) error { return nil }); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s in valid workbook accepted: %v", declaration, err)
		}
	}
	var trav bytes.Buffer
	w = zip.NewWriter(&trav)
	f, _ = w.Create("../../evil.xml")
	f.Write([]byte(`x`))
	w.Close()
	if _, _, err := p.Parse(trav.Bytes(), "DPC", func(Row) error { return nil }); !errors.Is(err, ErrUnsafeEntry) {
		t.Errorf("traversal accepted: %v", err)
	}
}

// splicePart rewrites one entry of an existing workbook, preserving the
// rest byte-identical.
func splicePart(t *testing.T, data []byte, part, newPrefix string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == part {
			idx := bytes.Index(raw, []byte("?>"))
			if idx < 0 {
				t.Fatalf("no XML prolog in %s", part)
			}
			raw = append([]byte(newPrefix), raw[idx+2:]...)
		}
		out, err := w.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSizeLimitsEnforced(t *testing.T) {
	p := Parser{Limits: Limits{
		MaxCompressedBytes: 1 << 20, MaxUncompressedBytes: 1 << 20,
		MaxSheets: 2, MaxRows: 3, MaxHeaderScanRows: 25, MaxSharedStrings: 100,
	}}
	rows := map[int][]cellSpec{
		1: header(),
	}
	for r := 2; r <= 8; r++ {
		rows[r] = line(strCell("x"), strCell("GASOLINA COMUM"), strCell("5,999"), numCell("45658"))
	}
	data := buildXLSX(t, "DPC", nil, rows)
	var n int
	_, _, err := p.Parse(data, "DPC", func(Row) error { n++; return nil })
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize accepted: %v (rows=%d)", err, n)
	}
	if _, _, err := p.Parse(make([]byte, (1<<20)+1), "DPC", func(Row) error { return nil }); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize blob accepted: %v", err)
	}
}

// The declared sizes are added up before anything is read, so their sum must not
// wrap around to a small number.
func TestDeclaredSizesNeverWrapAround(t *testing.T) {
	limit := uint64(testParser().Limits.MaxUncompressedBytes)
	archive := func(sizes ...uint64) []byte {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for i, size := range sizes {
			if _, err := w.CreateRaw(&zip.FileHeader{Name: fmt.Sprintf("xl/part%d.xml", i), UncompressedSize64: size}); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	for name, c := range map[string]struct {
		sizes   []uint64
		refused bool
	}{
		"exactly the limit":   {[]uint64{limit - 1, 1}, false},
		"one byte more":       {[]uint64{limit, 1}, true},
		"sum wraps to little": {[]uint64{limit, math.MaxUint64 - limit + 2}, true},
	} {
		if _, err := testParser().openZip(archive(c.sizes...)); errors.Is(err, ErrTooLarge) != c.refused {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A small file must not cost many times its own size: many sheets that name one
// part, a row with more cells than a sheet can have, or one long text in every cell.
func TestASmallFileCostsLittle(t *testing.T) {
	data := buildXLSX(t, "DPC", nil, stationRows())
	_, _, want := collect(t, testParser(), data, "")
	many := editPart(t, data, "xl/workbook.xml", func(raw string) string {
		entry := regexp.MustCompile(`<sheet [^>]*/>`).FindString(raw)
		return strings.Replace(raw, entry, strings.Repeat(entry, 50), 1)
	})
	if _, _, got := collect(t, testParser(), many, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("%d rows of 50 sheets that are one part, want the %d of the part", len(got), len(want))
	}
	for cells, refused := range map[int]bool{16384: false, 16385: true} {
		wide := editPart(t, data, "xl/worksheets/sheet1.xml", func(raw string) string {
			return strings.Replace(raw, "</sheetData>", `<row r="900">`+strings.Repeat("<c/>", cells)+"</row></sheetData>", 1)
		})
		if _, _, err := testParser().Parse(wide, "", func(Row) error { return nil }); errors.Is(err, ErrTooLarge) != refused {
			t.Errorf("a row with %d cells: %v", cells, err)
		}
	}
	rows := map[int][]cellSpec{1: header()}
	for r := 2; r <= 200; r++ {
		rows[r] = line(sharedCell(0), sharedCell(0), numCell("5.1"), numCell("45658"))
	}
	p := testParser()
	p.Limits.MaxUncompressedBytes = 1 << 20
	for size, refused := range map[int]bool{100: false, 10_000: true} {
		heavy := buildXLSX(t, "DPC", []string{strings.Repeat("x", size)}, rows)
		if _, _, err := p.Parse(heavy, "", func(Row) error { return nil }); errors.Is(err, ErrTooLarge) != refused {
			t.Errorf("one text of %d bytes in every row: %v", size, err)
		}
	}
}

func TestExcelSerialDates(t *testing.T) {
	cases := []struct {
		serial int
		iso    string
	}{
		{45658, "2025-01-01"},
		{45351, "2024-02-29"},
		{61, "1900-03-01"},
	}
	for _, c := range cases {
		got, err := ExcelSerialToDate(c.serial)
		if err != nil || got != c.iso {
			t.Errorf("serial %d = %q, %v; want %q", c.serial, got, err, c.iso)
		}
	}
	for _, serial := range []int{0, -5, 60, 2958466} {
		if _, err := ExcelSerialToDate(serial); err == nil {
			t.Errorf("serial %d accepted", serial)
		}
	}
}

func TestErrorCellsFlagged(t *testing.T) {
	rows := map[int][]cellSpec{
		1: header(),
		2: line(strCell("x"), strCell("GASOLINA COMUM"), errCell("#N/A"), numCell("45658")),
	}
	data := buildXLSX(t, "DPC", nil, rows)
	_, _, got := collect(t, testParser(), data, "DPC")
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	if !strings.HasPrefix(got[0].Cells["price"], "!<err>:") {
		t.Errorf("error cell not flagged: %q", got[0].Cells["price"])
	}
}

// A part that ends in the middle is refused: its first rows are not the file.
func TestTruncatedPartsAreRefused(t *testing.T) {
	for _, part := range []string{"xl/worksheets/sheet1.xml", "xl/sharedStrings.xml", "xl/workbook.xml"} {
		data := buildXLSX(t, "DPC", []string{"GASOLINA COMUM", "ETANOL"}, stationRows())
		cut := editPart(t, data, part, func(raw string) string { return raw[:strings.LastIndex(raw, "</")] })
		if _, _, err := testParser().Parse(cut, "", func(Row) error { return nil }); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: %v, want ErrMalformed", part, err)
		}
	}
}

// editPart changes the text of one entry of a workbook.
func editPart(t *testing.T, data []byte, part string, edit func(string) string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range zr.File {
		raw, err := readCapped(f, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == part {
			raw = []byte(edit(string(raw)))
		}
		out, err := w.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Some writers leave the references out: the cells are then in order.
func TestCellsWithoutReferences(t *testing.T) {
	data := buildXLSX(t, "DPC", nil, stationRows())
	_, _, want := collect(t, testParser(), data, "")
	plain := editPart(t, data, "xl/worksheets/sheet1.xml", func(raw string) string {
		return regexp.MustCompile(` r="[A-Z]+[0-9]+"`).ReplaceAllString(raw, "")
	})
	if _, _, got := collect(t, testParser(), plain, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %+v, want %+v", got, want)
	}
}

// Data after the header row 30 or later is not looked for.
func TestHeaderIsInTheFirstThirtyRows(t *testing.T) {
	for at, found := range map[int]bool{30: true, 31: false} {
		rows := map[int][]cellSpec{at: header(), at + 1: line(strCell("x"), strCell("ETANOL"), strCell("4,1"), numCell("45658"))}
		for r := 1; r < at; r++ {
			rows[r] = []cellSpec{strCell("title")}
		}
		var form *FormError
		_, _, err := Parser{Limits: DefaultLimits()}.Parse(buildXLSX(t, "DPC", nil, rows), "", func(Row) error { return nil })
		if found != (err == nil) || !found && (!errors.As(err, &form) || form.Code != domain.HoldMissingColumn) {
			t.Errorf("header in row %d: %v", at, err)
		}
	}
}

func TestNationalSummaryFindsBrazilByColumns(t *testing.T) {
	rows := map[int][]cellSpec{
		4: {strCell("PRODUTO"), strCell("BRASIL"), strCell("UNIDADE"), strCell("PREÇO MÉDIO DISTRIBUIÇÃO"), strCell("PREÇO MÉDIO REVENDA"), strCell("DATA INICIAL"), strCell("DATA FINAL"), strCell("NÚMERO DE POSTOS PESQUISADOS")},
		5: {strCell("ETANOL"), strCell("BRASIL"), strCell("R$/l"), numCell("3.98"), numCell("4.126"), numCell("46180"), numCell("46186"), numCell("120")},
	}
	p := Parser{Limits: DefaultLimits()}
	read := func(sheet string) ([]Row, error) { return p.NationalRows(buildXLSX(t, sheet, nil, rows)) }
	got, err := read("Outros dados")
	if err != nil || len(got) != 1 || got[0].Cells["average"] != "4.126" {
		t.Fatal(got, err)
	}
	rows[4][1] = strCell("UF")
	if _, err := read("BRASIL"); err == nil {
		t.Fatal("state table accepted")
	}
	rows[4][1] = strCell("BRASIL")
	rows[4][3] = strCell("PRECO MEDIO DE REVENDA")
	if _, err := read("BRASIL"); err == nil {
		t.Fatal("ambiguous mean accepted")
	}
}
