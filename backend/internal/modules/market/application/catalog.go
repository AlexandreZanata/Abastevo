// Package application reads precomputed fleet statistics. No network or database
// access is needed at startup or on a reader's request.
package application

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/market/snapshot"
)

type edition struct {
	Version int
	Month   string
	Areas   int
	Total   int
}

var areaPattern = regexp.MustCompile(`^([A-Z]{2}|[0-9]{7})$`)
var monthPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// Only the outer manifest has a digest. Compare all other fields including
// source receipts, rule versions and the review date, independent of key order.
func sameMetadata(raw []byte, metadata map[string]any) bool {
	var expected map[string]any
	if json.Unmarshal(raw, &expected) != nil {
		return false
	}
	delete(expected, "sha256")
	return reflect.DeepEqual(expected, metadata)
}

// Counts may be zero. Percentages and changes may be explicitly null, but
// must never be absent from the public API response.
type category struct {
	Name     string
	Count    *int
	Previous *int
	Percent  json.RawMessage
}

type ranking struct {
	Top            []category
	Other, Unknown *int
}

func validPercent(raw json.RawMessage) bool {
	if bytes.Equal(raw, []byte("null")) {
		return true
	}
	_, err := strconv.ParseFloat(string(raw), 64)
	return err == nil
}

func validChange(raw json.RawMessage) bool {
	if bytes.Equal(raw, []byte("null")) {
		return true
	}
	var value struct {
		Delta   *int
		Percent json.RawMessage
	}
	return json.Unmarshal(raw, &value) == nil && value.Delta != nil && validPercent(value.Percent)
}

func balanced(rows []category, total int) bool {
	if rows == nil {
		return false
	}
	for _, row := range rows {
		if row.Name == "" || row.Count == nil || *row.Count < 0 || *row.Count > total || !validPercent(row.Percent) {
			return false
		}
		total -= *row.Count
	}
	return total == 0
}

// Older editions omit every prior type count. A partial or unbalanced
// prior distribution must not produce apparently valid growth rates.
func validPriorTypes(rows []category, month string, history map[string]*int) bool {
	if len(rows) == 0 {
		return false
	}
	hasBase := rows[0].Previous != nil
	remaining := 0
	if hasBase {
		year, _ := strconv.Atoi(month[:4])
		base := history[fmt.Sprintf("%04d%s", year-1, month[4:])]
		if base == nil {
			return false
		}
		remaining = *base
	}
	for _, row := range rows {
		if (row.Previous != nil) != hasBase {
			return false
		}
		if hasBase {
			if *row.Previous < 0 || *row.Previous > remaining {
				return false
			}
			remaining -= *row.Previous
		}
	}
	return remaining == 0
}

func (r ranking) valid(total int) bool {
	return len(r.Top) <= 10 && r.Other != nil && *r.Other >= 0 && *r.Other <= total &&
		r.Unknown != nil && *r.Unknown >= 0 && *r.Unknown <= total-*r.Other &&
		balanced(r.Top, total-*r.Other-*r.Unknown)
}

// Decode one document at a time. Only the original JSON survives startup.
func validArea(key string, body []byte, manifest edition, places map[string]json.RawMessage) bool {
	var area struct {
		ID, Name, UF, Month string
		Total, ModelTotal   *int
		History             map[string]*int
		Monthly, Annual     json.RawMessage
		Types               []category
		Brands, Models      ranking
		Source, ModelSource string
	}
	if !areaPattern.MatchString(key) || json.Unmarshal(body, &area) != nil ||
		area.ID != key || area.Name == "" || area.Month != manifest.Month ||
		len(area.UF) != 2 || places[area.UF] == nil ||
		(len(key) == 2 && area.UF != key) || (len(key) == 7 && area.UF == "BR") ||
		area.Total == nil || *area.Total < 0 || (key == "BR" && *area.Total != manifest.Total) ||
		area.ModelTotal == nil || *area.ModelTotal < 0 ||
		!strings.HasPrefix(area.Source, "https://www.gov.br/transportes/") ||
		!strings.HasPrefix(area.ModelSource, "https://dados.transportes.gov.br/dataset/") {
		return false
	}
	for month, count := range area.History {
		if !monthPattern.MatchString(month) || (count != nil && *count < 0) {
			return false
		}
	}
	current := area.History[manifest.Month]
	return current != nil && *current == *area.Total &&
		validChange(area.Monthly) && validChange(area.Annual) &&
		balanced(area.Types, *area.Total) && validPriorTypes(area.Types, manifest.Month, area.History) &&
		area.Brands.valid(*area.ModelTotal) && area.Models.valid(*area.ModelTotal)
}

// The index is immutable before any worker reads it. Keep both CPU and
// scratch space bounded on smaller hosts. Never expose a partial edition.
func validatePlaces(places map[string]json.RawMessage, manifest edition) bool {
	workers := min(4, runtime.GOMAXPROCS(0), len(places))
	keys := make([]string, 0, len(places))
	for key := range places {
		keys = append(keys, key)
	}
	var failed atomic.Bool
	var wg sync.WaitGroup
	for start := range workers {
		wg.Go(func() {
			for i := start; i < len(keys) && !failed.Load(); i += workers {
				key := keys[i]
				if !validArea(key, places[key], manifest, places) {
					failed.Store(true)
					return
				}
			}
		})
	}
	wg.Wait()
	return !failed.Load()
}

// Open verifies the entire edition before making any document available.
func Open(files fs.FS) (func(string) []byte, error) {
	return lookup(readEdition(files, ""))
}

// OpenEmbedded can reuse the release review for the exact bytes shipped
// in this binary. Never take the review pin from an input or configuration.
func OpenEmbedded() (func(string) []byte, error) {
	return lookup(readEdition(snapshot.Files, snapshot.ReviewedManifest))
}

func lookup(places map[string]json.RawMessage, err error) (func(string) []byte, error) {
	if err != nil {
		return nil, err
	}
	return func(key string) []byte { return places[key] }, nil
}

func readEdition(files fs.FS, reviewed string) (map[string]json.RawMessage, error) {
	raw, err := fs.ReadFile(files, "data/manifest.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var manifest struct {
		edition
		SHA256 string
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.Version != 1 || len(manifest.SHA256) != 64 {
		return nil, errors.New("invalid fleet manifest")
	}
	if _, err := hex.DecodeString(manifest.SHA256); err != nil {
		return nil, err
	}
	compressed, err := fs.ReadFile(files, "data/"+manifest.SHA256+".json.gz")
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(compressed)) != manifest.SHA256 {
		return nil, errors.New("fleet digest mismatch")
	}
	stream, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	const limit = 32 << 20
	// ISIZE only hints at capacity. Still require gzip EOF, checksum and cap.
	var buffer bytes.Buffer
	size := binary.LittleEndian.Uint32(compressed[len(compressed)-4:])
	buffer.Grow(int(min(size, limit)) + bytes.MinRead)
	n, err := buffer.ReadFrom(io.LimitReader(stream, limit))
	if err != nil || n >= limit {
		return nil, errors.New("unreadable or oversized fleet edition")
	}
	var data struct {
		Metadata map[string]any
		Places   map[string]json.RawMessage
	}
	if json.Unmarshal(buffer.Bytes(), &data) != nil || !sameMetadata(raw, data.Metadata) || len(data.Places) != manifest.Areas || data.Places["BR"] == nil {
		return nil, errors.New("inconsistent fleet edition")
	}
	// Do not decode hundreds of thousands of nested values twice at
	// startup. A changed manifest always requires full validation.
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != reviewed && !validatePlaces(data.Places, manifest.edition) {
		return nil, errors.New("inconsistent fleet area")
	}
	return data.Places, nil
}
