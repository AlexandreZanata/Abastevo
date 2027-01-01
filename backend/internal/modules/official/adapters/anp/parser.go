package anp

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

// Parse reads one ANP station workbook and streams its data rows to yield.
// sheetHint names the sheet to look at first (e.g. DPC). Headers are detected by
// the exact names of the contract within the first MaxHeaderScanRows rows; data
// starts on the following row. Unknown labels pass through as raw text:
// rejection with cause belongs to the import flow, which owns the quarantine
// codes.
func (p Parser) Parse(data []byte, sheetHint string, yield func(Row) error) (sheet string, headerRow int, err error) {
	found, err := p.ParseSheet(data, sheetHint, yield)
	return found.Name, found.HeaderRow, err
}

// Sheet describes the sheet that was read: the first one when the rows are
// spread over several.
type Sheet struct {
	Name      string
	HeaderRow int
	// Titles are the texts above the header, in order.
	Titles []string
	// Unknown counts the header cells with a name that is in no list.
	Unknown int
}

var (
	// ErrNoPeriod marks a sheet whose title does not say one survey week.
	ErrNoPeriod = errors.New("anp: sheet has no survey period")
	periodTitle = regexp.MustCompile(`^PERIODO: *(\d{2}/\d{2}/\d{4}) +A +(\d{2}/\d{2}/\d{4})$`)
)

// TitleDates reads the two days in the title of the sheet, whatever they are.
func (s Sheet) TitleDates() (start, end time.Time, found bool) {
	for _, title := range s.Titles {
		m := periodTitle.FindStringSubmatch(anpsource.Fold(title))
		if m == nil {
			continue
		}
		start, startErr := time.Parse("02/01/2006", m[1])
		end, endErr := time.Parse("02/01/2006", m[2])
		return start, end, startErr == nil && endErr == nil
	}
	return time.Time{}, time.Time{}, false
}

// Period reads the survey week from the title of the sheet. File names of older
// weeks do not say it, so the content decides (B-BR-HIST-01).
func (s Sheet) Period() (start, end time.Time, err error) {
	start, end, found := s.TitleDates()
	if !found || !IsSurveyWeek(start, end) {
		return time.Time{}, time.Time{}, ErrNoPeriod
	}
	return start, end, nil
}

// IsSurveyWeek tells whether two days are the Sunday and the Saturday of a week.
func IsSurveyWeek(start, end time.Time) bool {
	return start.Weekday() == time.Sunday && end.Sub(start) == 6*24*time.Hour
}

// sheetRows is how many rows a sheet can have. The rows of a later sheet are
// numbered after it, so that every row of a file has a number of its own.
const sheetRows = 1 << 20

// stationSheet is a sheet with the header of the station file.
type stationSheet struct {
	Sheet
	raw     []byte
	columns map[int]string // cell column to key
	place   int            // in the workbook
}

// ParseSheet is Parse with the description of the sheet that was read. Every
// sheet with the same station header is read; sheets without one are ignored. A
// file whose form is not certain gives a FormError and no row.
func (p Parser) ParseSheet(data []byte, sheetHint string, yield func(Row) error) (Sheet, error) {
	book, err := p.workbook(data, sheetHint)
	if err != nil {
		return Sheet{}, err
	}
	sheets, date1904, shared, read := book.sheets, book.date1904, book.shared, book.read
	if at := slices.IndexFunc(sheets, func(s sheetRef) bool { return s.Name == sheetHint }); at > 0 {
		sheets = slices.Insert(slices.Delete(slices.Clone(sheets), at, at+1), 0, sheets[at])
	}
	var found []stationSheet
	var refusals []*FormError
	for i, s := range sheets {
		raw, err := read(s.Target)
		if err != nil {
			return Sheet{}, err
		}
		sheet, refusal, err := findHeader(raw, shared, p.Limits)
		if err != nil {
			return Sheet{}, err
		}
		if refusal != nil {
			refusals = append(refusals, refusal)
		} else if sheet.columns != nil {
			sheet.Name, sheet.raw, sheet.place = s.Name, raw, i
			found = append(found, sheet)
		}
	}
	if err := chooseRefusal(found, refusals); err != nil {
		return Sheet{}, err
	}
	rows := 0
	for _, sheet := range found {
		if err := sheet.stream(shared, date1904, p.Limits, &rows, yield); err != nil {
			return Sheet{}, err
		}
	}
	return found[0].Sheet, nil
}

// chooseRefusal gives the reason that holds the file, if any. Beside a station
// sheet, only another sheet of stations matters.
func chooseRefusal(found []stationSheet, refusals []*FormError) error {
	if len(found) == 0 {
		if len(refusals) == 0 {
			return &FormError{Code: domain.HoldMissingColumn, Detail: "no header with the known names", cause: ErrMissingColumns}
		}
		for _, code := range []string{domain.HoldSummaryFile, domain.HoldAmbiguousColumn} {
			for _, refusal := range refusals {
				if refusal.Code == code {
					return refusal
				}
			}
		}
		return refusals[0]
	}
	differs := &FormError{Code: domain.HoldSheetsDiffer, Detail: found[0].Name, cause: ErrMissingColumns}
	for _, sheet := range found[1:] {
		if !maps.Equal(sheet.columns, found[0].columns) {
			differs.Detail += " and " + sheet.Name
			return differs
		}
	}
	for _, refusal := range refusals {
		if refusal.Code != domain.HoldSummaryFile {
			return differs
		}
	}
	return nil
}

// minHeaderNames is how many known names make a row a header. Fewer may be a
// title or a row of data, whose texts must not be shown.
const minHeaderNames = 3

// findHeader looks for the header in the first rows of a sheet. Columns are found
// by their exact names and keep their own place, so a blank or an unknown header
// cell moves nothing. A sheet without a header gives no columns.
func findHeader(raw []byte, shared *stringTable, lim Limits) (sheet stationSheet, refusal *FormError, err error) {
	scanned := 0
	err = sheetCells(raw, shared, lim.MaxHeaderScanRows+1, func(num int, cells []cell) error {
		if scanned++; scanned > lim.MaxHeaderScanRows {
			return errStopScan
		}
		columns, unknown, problem := matchHeader(cells)
		if columns != nil || problem != nil && problem.Code != domain.HoldMissingColumn {
			sheet.columns, sheet.HeaderRow, sheet.Unknown, refusal = columns, num, unknown, problem
			return errStopScan
		}
		if refusal == nil {
			refusal = problem // The real header may still come.
		}
		for _, c := range cells {
			if strings.TrimSpace(c.text) != "" {
				sheet.Titles = append(sheet.Titles, c.text)
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopScan) {
		return stationSheet{}, nil, err
	}
	return sheet, refusal, nil
}

// matchHeader reads one row as the header of a station sheet.
func matchHeader(cells []cell) (columns map[int]string, unknown int, refusal *FormError) {
	columns = map[int]string{}
	at := map[string][]int{}
	var names []string
	for _, c := range cells {
		name := anpsource.Fold(c.text)
		if name == "" || c.isErr {
			continue
		}
		names = append(names, name)
		if key, known := anpsource.ColumnKey(anpsource.Station, name); known {
			columns[c.col] = key
			at[key] = append(at[key], c.col)
		} else {
			unknown++
		}
	}
	if isSummary(names) {
		return nil, 0, &FormError{Code: domain.HoldSummaryFile, Detail: "header " + namesFound(names), cause: ErrMissingColumns}
	}
	if len(at) < minHeaderNames {
		return nil, 0, nil
	}
	var missing []string
	for _, column := range anpsource.Columns(anpsource.Station) {
		switch places := at[column.Key]; {
		case len(places) > 1 && column.Required:
			return nil, 0, &FormError{Code: domain.HoldAmbiguousColumn, Detail: column.Key + "; header " + namesFound(names), cause: ErrMissingColumns}
		case len(places) > 1:
			for _, place := range places {
				delete(columns, place)
			}
		case len(places) == 0 && column.Required:
			missing = append(missing, column.Key)
		}
	}
	if len(missing) > 0 {
		return nil, 0, &FormError{
			Code: domain.HoldMissingColumn, Detail: strings.Join(missing, ", ") + "; header " + namesFound(names), cause: ErrMissingColumns,
		}
	}
	return columns, unknown, nil
}

// isSummary tells whether a header has every needed column of the summary.
func isSummary(names []string) bool {
	found := map[string]bool{}
	for _, name := range names {
		if key, known := anpsource.ColumnKey(anpsource.Summary, name); known {
			found[key] = true
		}
	}
	for _, column := range anpsource.Columns(anpsource.Summary) {
		if column.Required && !found[column.Key] {
			return false
		}
	}
	return true
}

// namesFound writes the names of a header in a bounded line.
func namesFound(names []string) string {
	var out []string
	for _, name := range names[:min(len(names), 20)] {
		out = append(out, string([]rune(name)[:min(len([]rune(name)), 30)]))
	}
	return strings.Join(out, " | ")
}

type stopScan struct{}

func (stopScan) Error() string { return "stop" }

var errStopScan = stopScan{}

// ErrorMark starts the text of a cell that holds a spreadsheet error.
const ErrorMark = "!<err>:"

// days1904 is what a day counted from 1904 lacks to be counted from 1900.
const days1904 = 1462

// stream replays the sheet below its header and gives each cell to its column.
// Sparse cells stay empty strings; error cells keep a marker prefix so the import
// quarantines with cause instead of parsing "#N/A" as a value. rows counts the
// data rows of the whole file.
func (s stationSheet) stream(shared *stringTable, date1904 bool, lim Limits, rows *int, yield func(Row) error) error {
	return sheetCells(s.raw, shared, lim.MaxRows+s.HeaderRow+5, func(num int, cells []cell) error {
		if num <= s.HeaderRow {
			return nil
		}
		out := Row{Number: s.place*sheetRows + num, Sheet: s.place, Cells: map[string]string{}}
		empty := true
		for _, c := range cells {
			key, known := s.columns[c.col]
			if !known {
				continue
			}
			text := c.text
			switch {
			case c.isErr:
				text = ErrorMark + text
			case date1904 && c.number && (key == anpsource.CollectedOn || key == "first_day" || key == "last_day"):
				text = from1904(text)
			}
			if strings.TrimSpace(text) != "" {
				empty = false
			}
			out.Cells[key] = text
		}
		if empty {
			return nil
		}
		if *rows++; *rows > lim.MaxRows {
			// A run ending in error is invalid: the caller must discard
			// every row yielded so far instead of publishing a prefix.
			return fmt.Errorf("%w: data rows", ErrTooLarge)
		}
		return yield(out)
	})
}

func from1904(serial string) string {
	whole, _, _ := strings.Cut(strings.TrimSpace(serial), ".")
	days, err := strconv.Atoi(whole)
	if err != nil {
		return serial
	}
	return strconv.Itoa(days + days1904)
}

type workbook struct {
	sheets   []sheetRef
	date1904 bool
	shared   *stringTable
	read     func(string) ([]byte, error)
}

func (p Parser) workbook(data []byte, sheetHint string) (*workbook, error) {
	zr, err := p.openZip(data)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	read := func(name string) ([]byte, error) {
		if raw, ok := files[name]; ok {
			return raw, nil
		}
		for _, f := range zr.File {
			if f.Name != name {
				continue
			}
			raw, err := readCapped(f, p.Limits.MaxUncompressedBytes)
			if err != nil {
				return nil, fmt.Errorf("%w: %s: %v", ErrMalformed, name, err)
			}
			if int64(len(raw)) > p.Limits.MaxUncompressedBytes {
				return nil, fmt.Errorf("%w: %s content", ErrTooLarge, name)
			}
			files[name] = raw
			return raw, nil
		}
		return nil, fmt.Errorf("%w: missing part %s", ErrMalformed, name)
	}
	sheets, date1904, err := workbookSheets(read)
	if err != nil {
		return nil, err
	}
	if len(sheets) > p.Limits.MaxSheets {
		return nil, fmt.Errorf("%w: sheets", ErrTooLarge)
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrMissingSheet, sheetHint)
	}
	shared := &stringTable{left: p.Limits.MaxUncompressedBytes}
	for _, f := range zr.File {
		if f.Name != "xl/sharedStrings.xml" {
			continue
		}
		raw, err := read(f.Name)
		if err != nil {
			return nil, err
		}
		shared.texts, err = sharedStrings(raw, p.Limits)
		if err != nil {
			return nil, err
		}
	}
	return &workbook{sheets, date1904, shared, read}, nil
}
