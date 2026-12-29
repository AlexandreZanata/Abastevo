// Package codes finds candidates in dated copies of public code tables. It
// never picks one, ranks them or says how a service is taxed (B-BR-FIS-269).
package codes

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// Reproduce both lists with scripts/fiscal_codes/extract.py. See
// docs/enterprise/fiscal/code-tables.md for the source and its limits.
var (
	//go:embed service.tsv
	service string
	//go:embed nbs.tsv
	nbs string
)

const (
	// The digest of the workbook, not of the extracted list.
	annex        = "a588fea05010a037826d826dd74520e32651bee926f2faa1ffd2794fba55d424"
	annexEdition = "2025-10-03"
	// The day this repository received the city table.
	cityEdition = "2026-10-26"
	// Nobody compared the copies with what the authority publishes today.
	unconfirmed = "UNCONFIRMED"
)

type entry struct {
	app.CodeCandidate
	folded string
}

type table struct {
	edition, hash string
	entries       []entry
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// list refuses the whole table when one byte differs from the review.
func list(raw, want string, count, width int) []entry {
	if digest(raw) != want {
		return nil
	}
	out := make([]entry, 0, count)
	for line := range strings.Lines(raw) {
		code, label, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if !ok || len(code) != width || label == "" {
			return nil
		}
		out = append(out, entry{app.CodeCandidate{Code: code, Label: label}, municipalities.Fold(label)})
	}
	if len(out) != count {
		return nil
	}
	return out
}

func cities() []entry {
	var byCode map[string]municipalities.Entry
	if json.Unmarshal(municipalities.Raw(), &byCode) != nil {
		return nil
	}
	out := make([]entry, 0, len(byCode))
	for code, city := range byCode {
		label := city.Name + " (" + city.UF + ")"
		out = append(out, entry{app.CodeCandidate{Code: code, Label: label}, municipalities.Fold(label)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

var tables = sync.OnceValue(func() map[string]table {
	return map[string]table{
		app.CodeService: {annexEdition, annex, list(service, "0c2d5fee0392f7181242d360caeb0a5353839dafdc97777a4e9f08c3c3dd1722", 335, 6)},
		app.CodeNBS:     {annexEdition, annex, list(nbs, "a07593a49e51f5bb7bffebd779ce839987b45190e624695e98b45480b6eea86d", 917, 9)},
		app.CodeCity:    {cityEdition, digest(string(municipalities.Raw())), cities()},
	}
})

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// Search matches the start of a code or every word of the text, in any order
// and without accents. The second result is false when the table is unusable.
func Search(q app.CodeQuery) (app.CodeCandidates, bool) {
	t := tables()[q.Table]
	if len(t.entries) == 0 {
		return app.CodeCandidates{}, false
	}
	out := app.CodeCandidates{Table: q.Table, Edition: t.edition, SourceHash: t.hash, Currency: unconfirmed, Candidates: []app.CodeCandidate{}}
	number := strings.ReplaceAll(q.Query, ".", "")
	words := strings.Fields(municipalities.Fold(q.Query))
	if len(words) == 0 {
		return out, true
	}
	for _, e := range t.entries {
		if digits(number) {
			if !strings.HasPrefix(e.Code, number) {
				continue
			}
		} else if !every(e.folded, words) {
			continue
		}
		if len(out.Candidates) == app.MaxCandidates {
			out.More = true
			break
		}
		out.Candidates = append(out.Candidates, e.CodeCandidate)
	}
	return out, true
}

func every(text string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
