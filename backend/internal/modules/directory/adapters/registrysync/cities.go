package registrysync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

// CitiesSource is the list of cities of IBGE in the health of the sources.
const CitiesSource = "ibge-cities"

const (
	citiesMissing = "cities-missing"
	storedList    = "stored-list"
)

// minimumCities is the smallest list that is taken for the whole country, which
// has 5571 cities.
const minimumCities = 5570

// fetchCities writes aliases.json from the list of IBGE. Without a good one it is
// the checked list of the last good edition, and the run goes on.
func (r *Runner) fetchCities(ctx context.Context, s *state, temp string) error {
	verdict := Verdict{Source: CitiesSource}
	err := r.download(ctx, IBGEURL, filepath.Join(temp, "ibge.json"), ReferenceCap)
	if err != nil {
		verdict.Reason = storedList
	} else {
		var count int
		if count, err = writeAliases(temp); err == nil && count < minimumCities {
			err = fmt.Errorf("incomplete IBGE list")
		}
		if err != nil {
			verdict.Held, verdict.Reason = true, citiesMissing
		}
	}
	if err != nil {
		if s.Success == nil || ctx.Err() != nil {
			return err
		}
		if e := r.storedCities(*s.Success, temp); e != nil {
			return e
		}
		r.event("stored_cities_used")
	}
	hash, e := fileHash(filepath.Join(temp, "aliases.json"), AliasCap)
	if e != nil {
		return e
	}
	verdict.Edition = editionText(r.Now(), hash)
	r.record(ctx, verdict)
	return nil
}

func (r *Runner) storedCities(last Snapshot, temp string) error {
	dir, err := snapshotDir(r.Root, last)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "aliases.json")
	if hash, err := fileHash(path, AliasCap); err != nil || hash != last.AliasHash {
		return fmt.Errorf("stored list of cities unavailable")
	}
	raw, err := smallFile(path, AliasCap)
	if err != nil {
		return err
	}
	return atomicFile(temp, "aliases.json", raw)
}

// cityNames lists every way to write a city: the one of IBGE, the other known ones,
// and those with a hyphen or an apostrophe also with a space there or in one word.
func cityNames(code, name string) []string {
	names := []string{name}
	for _, city := range anpsource.Cities() {
		if city.IBGE == code {
			names = append(names, city.Names...)
		}
	}
	for _, known := range names {
		names = append(names, strings.NewReplacer("-", " ", "'", " ").Replace(known), strings.ReplaceAll(known, "'", ""))
	}
	var folded []string
	return slices.DeleteFunc(names, func(name string) bool {
		fold := anpsource.Fold(name)
		repeated := slices.Contains(folded, fold)
		folded = append(folded, fold)
		return repeated
	})
}

type uf struct {
	Sigla string `json:"sigla"`
}
type region struct {
	UF uf `json:"UF"`
}
type municipality struct {
	ID    int    `json:"id"`
	Name  string `json:"nome"`
	Micro *struct {
		Meso region `json:"mesorregiao"`
	} `json:"microrregiao"`
	Immediate struct {
		Intermediate region `json:"regiao-intermediaria"`
	} `json:"regiao-imediata"`
}
type alias struct {
	UF      string   `json:"uf"`
	IBGE    string   `json:"ibge"`
	Aliases []string `json:"aliases"`
}

// WriteAliases converts an official IBGE response in dir into the registry reference.
func WriteAliases(dir string) error {
	_, err := writeAliases(dir)
	return err
}

// writeAliases returns how many cities the list has.
func writeAliases(dir string) (int, error) {
	f, e := os.Open(filepath.Join(dir, "ibge.json"))
	if e != nil {
		return 0, e
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, ReferenceCap+1))
	token, e := d.Token()
	if e != nil || token != json.Delim('[') {
		return 0, fmt.Errorf("invalid IBGE list")
	}
	entries := []alias{}
	seen := map[int]bool{}
	ufs := " AC AL AP AM BA CE DF ES GO MA MT MS MG PA PB PR PE PI RJ RN RS RO RR SC SP SE TO "
	for d.More() {
		var row municipality
		if e = d.Decode(&row); e != nil {
			return 0, fmt.Errorf("invalid IBGE record")
		}
		state := row.Immediate.Intermediate.UF.Sigla
		if row.Micro != nil {
			state = row.Micro.Meso.UF.Sigla
		}
		code := strconv.Itoa(row.ID)
		if len(entries) >= 10000 || seen[row.ID] || len(code) != 7 || !strings.Contains(ufs, " "+state+" ") || state == "" || strings.TrimSpace(row.Name) == "" || len(row.Name) > 200 {
			return 0, fmt.Errorf("invalid or duplicate IBGE identity")
		}
		seen[row.ID] = true
		entries = append(entries, alias{state, code, cityNames(code, row.Name)})
	}
	if token, e = d.Token(); e != nil || token != json.Delim(']') || len(entries) == 0 {
		return 0, fmt.Errorf("incomplete IBGE list")
	}
	var tail any
	if e = d.Decode(&tail); e != io.EOF {
		return 0, fmt.Errorf("trailing IBGE input")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].IBGE < entries[j].IBGE })
	b, e := json.Marshal(struct {
		Entries []alias `json:"entries"`
	}{entries})
	if e != nil || len(b) > AliasCap {
		return 0, fmt.Errorf("alias reference exceeds bound")
	}
	return len(entries), atomicFile(dir, "aliases.json", append(b, '\n'))
}
