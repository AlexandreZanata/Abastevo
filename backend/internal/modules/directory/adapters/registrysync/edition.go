package registrysync

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

// Codes of the reasons that hold an edition.
const (
	unreadableCSV   = "unreadable-csv"
	missingColumn   = "missing-column"
	ambiguousColumn = "ambiguous-column"
	emptyFile       = "empty"
	quarantineShare = "quarantine-share"
	rowDrop         = "row-drop"
	stationsChanged = "stations-changed"
	columnEmptied   = "column-emptied"
)

// Reasons lists the codes that this package puts in a verdict by itself.
func Reasons() []string {
	return []string{unreadableCSV, missingColumn, ambiguousColumn, emptyFile, quarantineShare, rowDrop, stationsChanged, columnEmptied, citiesMissing, storedList, namesEmptied}
}

const (
	maxRegistryRows = 500000
	// comparableStations is the smallest edition whose shares mean something.
	comparableStations = 100
)

// describing are the columns that say which station it is and where.
var describing = []string{"RAZAOSOCIAL", "ENDERECO", "COMPLEMENTO", "BAIRRO", "CEP", "UF", "MUNICIPIO", "BANDEIRA"}

var fullRegistryCNPJ = regexp.MustCompile(`^[A-Z0-9]{12}[0-9]{2}$`)

// edition is one registry file. It keeps hashes, never a company field. The
// check digits, the cities and the dates belong to the preparer.
type edition struct {
	rows map[string]stationHash // by CNPJ
	// filled counts the stations that have something in each column.
	filled map[string]int
	// input counts the lines, and aside the ones that name no station or repeat one.
	input, aside int
	// header is the code that holds the file because of its columns.
	header string
}

// stationHash tells whether a line is the same: cells as they are written, words only
// what the describing columns say, without case, accents and repeated spaces.
type stationHash struct{ cells, words [sha256.Size]byte }

// readEdition reads a file in any form that the shared layout knows.
func readEdition(path string) (edition, error) {
	raw, err := smallFile(path, SourceCap)
	if err != nil {
		return edition{}, err
	}
	text, ok := registryText(raw)
	if !ok || !bytes.HasSuffix(text, []byte{'\n'}) {
		return edition{}, Refusal{unreadableCSV}
	}
	separator, columns, width, refused := registryHeader(text)
	if columns["CNPJ"] < 0 {
		return edition{}, Refusal{refused}
	}
	// ANP has literal quotes inside unquoted names. The CSV reader of Rust takes
	// them; Go needs LazyQuotes, which would also take a file cut inside a quoted
	// cell.
	if cutInQuotes(text, byte(separator)) {
		return edition{}, Refusal{unreadableCSV}
	}
	read := edition{rows: map[string]stationHash{}, filled: map[string]int{}, header: refused}
	reader := csvReader(text, separator)
	if _, err := reader.Read(); err != nil {
		return edition{}, Refusal{unreadableCSV}
	}
	for {
		line, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || read.input >= maxRegistryRows {
			return edition{}, Refusal{unreadableCSV}
		}
		read.input++
		if len(line) != width {
			read.aside++
			continue
		}
		cnpj := strings.ToUpper(strings.NewReplacer(".", "", "/", "", "-", "", " ", "").Replace(line[columns["CNPJ"]]))
		if _, repeated := read.rows[cnpj]; repeated || !fullRegistryCNPJ.MatchString(cnpj) {
			read.aside++
			continue
		}
		read.add(cnpj, line, columns)
	}
	if len(read.rows) == 0 {
		return edition{}, Refusal{emptyFile}
	}
	return read, nil
}

func (e *edition) add(cnpj string, line []string, columns map[string]int) {
	var cells, words []string
	for _, column := range anpsource.RegistryColumns() {
		value := ""
		if at := columns[column.Key]; at >= 0 {
			value = strings.TrimSpace(line[at])
		}
		cells = append(cells, value)
		if value != "" {
			e.filled[column.Key]++
		}
		if slices.Contains(describing, column.Key) {
			value = anpsource.Fold(value)
			if column.Key == "CEP" {
				value = strings.NewReplacer(".", "", "-", "", " ", "").Replace(value)
			}
			words = append(words, value)
		}
	}
	e.rows[cnpj] = stationHash{hashOf(cells), hashOf(words)}
}

func hashOf(cells []string) [sha256.Size]byte {
	encoded, _ := json.Marshal(cells)
	return sha256.Sum256(encoded)
}

// emptied tells whether a column that at least 1% of the stations of the edition
// before had filled is now empty in all of them.
func (e *edition) emptied(before edition) bool {
	for column, filled := range before.filled {
		if filled*100 >= len(before.rows) && e.filled[column] == 0 {
			return true
		}
	}
	return false
}

// registryText returns the file as UTF-8. Without valid UTF-8 it is Windows-1252,
// unless a part of it is UTF-8: a file that mixes both has no certain reading.
func registryText(raw []byte) ([]byte, bool) {
	raw = bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))
	if utf8.Valid(raw) {
		return raw, true
	}
	for i := 0; i < len(raw); {
		_, size := utf8.DecodeRune(raw[i:])
		if size > 1 || slices.Contains([]byte{0x81, 0x8D, 0x8F, 0x90, 0x9D}, raw[i]) {
			return nil, false
		}
		i++
	}
	text, err := charmap.Windows1252.NewDecoder().Bytes(raw)
	return text, err == nil
}

// registryHeader finds the columns with the separator that gives the most of them.
// A column that is missing, or that two match, is at -1.
func registryHeader(text []byte) (separator rune, columns map[string]int, width int, refused string) {
	best := 0
	columns = map[string]int{"CNPJ": -1}
	for _, candidate := range anpsource.RegistrySeparators() {
		names, err := csvReader(text, candidate).Read()
		if err != nil {
			continue
		}
		at, known, missing, twice := map[string]int{}, 0, false, false
		for _, column := range anpsource.RegistryColumns() {
			at[column.Key] = -1
			matches := 0
			for i, name := range names {
				if slices.Contains(column.Names, anpsource.Fold(name)) {
					at[column.Key] = i
					matches++
				}
			}
			switch {
			case matches == 0:
				missing = true
				continue
			case matches > 1:
				at[column.Key], twice = -1, true
			}
			known++
		}
		if known <= best {
			continue
		}
		best, separator, columns, width, refused = known, candidate, at, len(names), ""
		if missing {
			refused = missingColumn
		} else if twice {
			refused = ambiguousColumn
		}
	}
	if best == 0 {
		refused = unreadableCSV
	}
	return separator, columns, width, refused
}

func csvReader(text []byte, separator rune) *csv.Reader {
	reader := csv.NewReader(bytes.NewReader(text))
	reader.Comma, reader.LazyQuotes, reader.FieldsPerRecord = separator, true, -1
	return reader
}

func cutInQuotes(text []byte, separator byte) bool {
	fieldStart, quoted := true, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quoted {
			if c == '"' {
				if i+1 < len(text) && text[i+1] == '"' {
					i++
				} else if i+1 == len(text) || text[i+1] == separator || text[i+1] == '\n' || text[i+1] == '\r' {
					quoted = false
				}
			}
		} else if fieldStart && c == '"' {
			quoted, fieldStart = true, false
		} else {
			fieldStart = c == separator || c == '\n'
		}
	}
	return quoted
}
