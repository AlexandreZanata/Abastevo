package anp

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

// Spec limits (ANP_INGESTION import stage 2). Parser.Zero value is invalid;
// use DefaultLimits.
type Limits struct {
	MaxCompressedBytes   int64
	MaxUncompressedBytes int64
	MaxSheets            int
	MaxRows              int
	MaxHeaderScanRows    int
	MaxSharedStrings     int
}

// DefaultLimits mirrors the documented import caps.
func DefaultLimits() Limits {
	return Limits{
		MaxCompressedBytes:   30 << 20,
		MaxUncompressedBytes: 250 << 20,
		MaxSheets:            100,
		MaxRows:              500000,
		MaxHeaderScanRows:    anpsource.HeaderScanRows(),
		MaxSharedStrings:     500000,
	}
}

var (
	ErrTooLarge       = errors.New("anp: input exceeds bounded limits")
	ErrMalformed      = errors.New("anp: malformed workbook")
	ErrUnsafeEntry    = errors.New("anp: unsafe archive entry")
	ErrMissingSheet   = errors.New("anp: expected sheet not found")
	ErrMissingColumns = errors.New("anp: essential columns not found")
)

// Row is one data row: column key of the contract to raw cell text. Texts are
// preserved byte-exact (no float, no rounding); normalization belongs to the
// import flow, which quarantines what it cannot prove.
type Row struct {
	Number int
	Sheet  int // place of its sheet in the workbook
	Cells  map[string]string
}

// FormError says that the form of a file is not one that can be read. Code is a
// reason of the contract; Detail names formats, sheets or columns, never a row.
type FormError struct {
	Code   string
	Detail string
	cause  error
}

func (e *FormError) Error() string { return e.cause.Error() + ": " + e.Detail }

// Unwrap returns the general error of the reader.
func (e *FormError) Unwrap() error { return e.cause }

// formatOf names a known file format by its first bytes.
func formatOf(data []byte) string {
	head := bytes.ToLower(bytes.TrimLeft(bytes.TrimPrefix(data[:min(len(data), 1024)], []byte("\xef\xbb\xbf")), " \t\r\n"))
	switch {
	case bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")):
		return "old Excel file (XLS)"
	case bytes.HasPrefix(head, []byte("%pdf")):
		return "PDF file"
	case bytes.HasPrefix(head, []byte("<!doctype html")), bytes.HasPrefix(head, []byte("<html")):
		return "HTML page"
	case bytes.HasPrefix(data, []byte("PK")):
		return "damaged workbook"
	}
	return "unknown format"
}

// zipFormat names the format of an archive that is not an XLSX workbook, or
// returns an empty text.
func zipFormat(zr *zip.Reader) string {
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	switch {
	case names["xl/workbook.xml"]:
		return ""
	case names["mimetype"]:
		return "OpenDocument file (ODS)"
	case names["xl/workbook.bin"]:
		return "binary Excel file (XLSB)"
	}
	return "archive without a workbook"
}

// Parser reads bounded ANP workbooks. The zero value is invalid.
type Parser struct {
	Limits Limits
}

// openZip guards entry traversal and pre-checks compressed and declared
// uncompressed sizes before any content is read.
func (p Parser) openZip(data []byte) (*zip.Reader, error) {
	if int64(len(data)) > p.Limits.MaxCompressedBytes {
		return nil, fmt.Errorf("%w: %d compressed bytes", ErrTooLarge, len(data))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, &FormError{Code: domain.HoldUnreadableFormat, Detail: formatOf(data), cause: ErrMalformed}
	}
	limit, total := uint64(p.Limits.MaxUncompressedBytes), uint64(0)
	for _, f := range zr.File {
		name := path.Clean("/" + f.Name)
		if name != "/"+f.Name || strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "..") {
			return nil, fmt.Errorf("%w: %q", ErrUnsafeEntry, f.Name)
		}
		if f.UncompressedSize64 > limit-total {
			return nil, fmt.Errorf("%w: declared content", ErrTooLarge)
		}
		total += f.UncompressedSize64 // never above limit, so neither the sum nor the difference wraps
	}
	if format := zipFormat(zr); format != "" {
		return nil, &FormError{Code: domain.HoldUnreadableFormat, Detail: format, cause: ErrMalformed}
	}
	return zr, nil
}

func readCapped(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	// LimitReader bounds actual bytes even when headers lie about sizes.
	return io.ReadAll(io.LimitReader(rc, limit+1))
}

// refuseDoctype refuses a document type or an entity, in any letter case.
func refuseDoctype(raw []byte) error {
	for {
		i := bytes.Index(raw, []byte("<!"))
		if i < 0 {
			return nil
		}
		raw = raw[i+2:]
		for _, keyword := range []string{"DOCTYPE", "ENTITY"} {
			if len(raw) >= len(keyword) && bytes.EqualFold(raw[:len(keyword)], []byte(keyword)) {
				return fmt.Errorf("%w: document type declarations refused", ErrMalformed)
			}
		}
	}
}

type sheetRef struct {
	Name   string
	Target string
}

// nextStart returns the next element, or nil at the end of the part. A part that
// ends in the middle is an error, never a shorter file.
func nextStart(dec *xml.Decoder) (*xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			return &se, nil
		}
	}
}

func attribute(se *xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// partName resolves a target of the workbook. An absolute one starts at the root
// of the archive.
func partName(target string) string {
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return path.Join("xl", target)
}

// workbookSheets lists the worksheets in declaration order with their part
// targets. Charts have a sheet of their own, without cells. date1904 tells that
// the days of this workbook are counted from 1904.
func workbookSheets(read func(string) ([]byte, error)) (sheets []sheetRef, date1904 bool, err error) {
	raw, err := read("xl/workbook.xml")
	if err != nil {
		return nil, false, err
	}
	if err := refuseDoctype(raw); err != nil {
		return nil, false, err
	}
	rels, err := read("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, false, err
	}
	if err := refuseDoctype(rels); err != nil {
		return nil, false, err
	}
	targets := map[string]string{} // empty for what is not a worksheet
	dec := xml.NewDecoder(bytes.NewReader(rels))
	for {
		se, err := nextStart(dec)
		if err != nil {
			return nil, false, err
		}
		if se == nil {
			break
		}
		if se.Name.Local != "Relationship" {
			continue
		}
		target := ""
		if strings.HasSuffix(attribute(se, "Type"), "/worksheet") {
			target = partName(attribute(se, "Target"))
		}
		targets[attribute(se, "Id")] = target
	}
	dec = xml.NewDecoder(bytes.NewReader(raw))
	for {
		se, err := nextStart(dec)
		if err != nil {
			return nil, false, err
		}
		if se == nil {
			return sheets, date1904, nil
		}
		switch se.Name.Local {
		case "workbookPr":
			date1904 = attribute(se, "date1904") == "1" || attribute(se, "date1904") == "true"
		case "sheet":
			name := attribute(se, "name")
			target, ok := targets[attribute(se, "id")]
			if !ok || name == "" {
				return nil, false, fmt.Errorf("%w: dangling sheet reference", ErrMalformed)
			}
			// Two sheets are never one part: reading it for each name would let a
			// small file cost many times its size.
			known := slices.ContainsFunc(sheets, func(s sheetRef) bool { return s.Target == target })
			if target != "" && !known {
				sheets = append(sheets, sheetRef{Name: name, Target: target})
			}
		}
	}
}

// richText reads the text of an element that may be cut into runs, such as a
// partly bold cell. A reading aid beside the text is not part of it.
func richText(dec *xml.Decoder, element string) (string, error) {
	var out strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("%w: text: %v", ErrMalformed, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "r": // One run: its text comes next.
			case "t":
				var text string
				if err := dec.DecodeElement(&text, &t); err != nil {
					return "", fmt.Errorf("%w: text: %v", ErrMalformed, err)
				}
				out.WriteString(text)
			default:
				if err := dec.Skip(); err != nil {
					return "", fmt.Errorf("%w: text: %v", ErrMalformed, err)
				}
			}
		case xml.EndElement:
			if t.Name.Local == element {
				return out.String(), nil
			}
		}
	}
}

// stringTable is the shared texts of a workbook. A cell only names its text, so
// the texts that the cells use are counted too: a long one named by many cells
// would cost hours of reading in a file of some kilobytes.
type stringTable struct {
	texts []string
	left  int64 // bytes that the cells of the file may still use
}

func (s *stringTable) at(index string) (string, error) {
	i, err := strconv.Atoi(index)
	if err != nil || i < 0 || i >= len(s.texts) {
		return "", fmt.Errorf("%w: shared string %q out of range", ErrMalformed, index)
	}
	if s.left -= int64(len(s.texts[i])); s.left < 0 {
		return "", fmt.Errorf("%w: text of the cells", ErrTooLarge)
	}
	return s.texts[i], nil
}

// sharedStrings loads the string table with count and byte caps: one text for
// each entry, because the cells count the entries.
func sharedStrings(raw []byte, lim Limits) ([]string, error) {
	if err := refuseDoctype(raw); err != nil {
		return nil, err
	}
	var out []string
	var total int64
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		se, err := nextStart(dec)
		if err != nil || se == nil {
			return out, err
		}
		if se.Name.Local != "si" {
			continue
		}
		text, err := richText(dec, "si")
		if err != nil {
			return nil, err
		}
		total += int64(len(text))
		out = append(out, text)
		if len(out) > lim.MaxSharedStrings || total > lim.MaxUncompressedBytes {
			return nil, fmt.Errorf("%w: string table", ErrTooLarge)
		}
	}
}

// sheetColumns is how many columns a sheet can have.
const sheetColumns = 1 << 14

type cell struct {
	col    int
	text   string
	isErr  bool
	number bool
}

// colIndex converts an A1 column reference to a zero-based index.
func colIndex(ref string) (int, error) {
	i := 0
	letters := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		i = i*26 + int(r-'A'+1)
		if letters++; letters > 3 {
			break
		}
	}
	if letters == 0 || letters > 3 {
		return 0, fmt.Errorf("%w: bad cell reference %q", ErrMalformed, ref)
	}
	return i - 1, nil
}

// sheetCells streams rows of raw cells: column index to text. Formula cells
// contribute only their cached value; cells without one stay empty. Error
// cells are flagged so the import can quarantine with cause.
func sheetCells(raw []byte, shared *stringTable, maxRows int, yield func(num int, cells []cell) error) error {
	if err := refuseDoctype(raw); err != nil {
		return err
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	rows := 0
	for {
		se, err := nextStart(dec)
		if err != nil || se == nil {
			return err
		}
		if se.Name.Local != "row" {
			continue
		}
		rows++
		if rows > maxRows {
			return fmt.Errorf("%w: rows", ErrTooLarge)
		}
		num := rows
		if n, cerr := strconv.Atoi(attribute(se, "r")); cerr == nil {
			num = n
		}
		var cells []cell
	Row:
		for {
			tok, err := dec.Token()
			if err != nil {
				return fmt.Errorf("%w: truncated row %d: %v", ErrMalformed, num, err)
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local != "c" {
					if err := dec.Skip(); err != nil {
						return fmt.Errorf("%w: %v", ErrMalformed, err)
					}
					continue
				}
				ref, typ := attribute(&t, "r"), attribute(&t, "t")
				col := 0 // Without a reference, the place after the last cell.
				if len(cells) > 0 {
					col = cells[len(cells)-1].col + 1
				}
				if ref != "" {
					var err error
					if col, err = colIndex(ref); err != nil {
						return err
					}
				}
				var value, cached string
				var isErr bool
				if typ == "e" {
					isErr = true
				}
			Cell:
				for {
					ctok, err := dec.Token()
					if err != nil {
						return fmt.Errorf("%w: truncated cell %s: %v", ErrMalformed, ref, err)
					}
					switch ct := ctok.(type) {
					case xml.StartElement:
						switch ct.Name.Local {
						case "v":
							var v string
							if err := dec.DecodeElement(&v, &ct); err != nil {
								return fmt.Errorf("%w: %v", ErrMalformed, err)
							}
							cached = v
						case "t":
							var s string
							if err := dec.DecodeElement(&s, &ct); err != nil {
								return fmt.Errorf("%w: %v", ErrMalformed, err)
							}
							value = s
						case "is":
							text, err := richText(dec, "is")
							if err != nil {
								return err
							}
							value = text
						default:
							// <f> formulas are skipped: never evaluate,
							// keep whatever cached <v> was stored.
							if err := dec.Skip(); err != nil {
								return fmt.Errorf("%w: %v", ErrMalformed, err)
							}
						}
					case xml.EndElement:
						if ct.Name.Local == "c" {
							text := value
							if text == "" {
								text = cached
							}
							if typ == "s" {
								if text, err = shared.at(cached); err != nil {
									return err
								}
							}
							if len(cells) == sheetColumns {
								return fmt.Errorf("%w: cells of row %d", ErrTooLarge, num)
							}
							cells = append(cells, cell{col: col, text: text, isErr: isErr, number: typ == "" || typ == "n"})
							break Cell
						}
					}
				}
			case xml.EndElement:
				if t.Name.Local == "row" {
					break Row
				}
			}
		}
		if err := yield(num, cells); err != nil {
			return err
		}
	}
}

// ExcelSerialToDate converts a 1900-system serial to an ISO date. Serial 60
// is the Lotus phantom 1900-02-29 and fails; the epoch math 1899-12-30 plus
// serial days is exact for every other value in range.
func ExcelSerialToDate(serial int) (string, error) {
	if serial <= 0 || serial == 60 || serial > 2958465 {
		return "", fmt.Errorf("%w: excel serial %d", ErrMalformed, serial)
	}
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	return base.AddDate(0, 0, serial).Format("2006-01-02"), nil
}
