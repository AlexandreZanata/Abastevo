package registrysync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// ibgeList is an answer of IBGE with the first n cities of the country.
func ibgeList(n int) string {
	var known map[string]municipalities.Entry
	if err := json.Unmarshal(municipalities.Raw(), &known); err != nil {
		panic(err)
	}
	var rows []string
	for _, code := range slices.Sorted(maps.Keys(known))[:n] {
		rows = append(rows, fmt.Sprintf(`{"id":%s,"nome":%q,"microrregiao":{"mesorregiao":{"UF":{"sigla":%q}}}}`, code, known[code].Name, known[code].UF))
	}
	return "[" + strings.Join(rows, ",") + "]"
}

var wholeCountry = sync.OnceValue(func() string { return ibgeList(minimumCities) })

// answerIBGE makes IBGE answer with this status and body from now on.
func answerIBGE(r *Runner, status int, body string) {
	others := r.Client.Transport
	r.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != IBGEURL {
			return others.RoundTrip(req)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
}

func TestWithoutAGoodListOfCitiesTheStoredOneIsUsed(t *testing.T) {
	whole := ibgeList(5570)
	for name, test := range map[string]struct {
		status  int
		body    string
		verdict Verdict
	}{
		"5000 cities":    {200, ibgeList(5000), Verdict{Held: true, Reason: "cities-missing"}},
		"5569 cities":    {200, ibgeList(5569), Verdict{Held: true, Reason: "cities-missing"}},
		"another form":   {200, strings.ReplaceAll(whole, `"nome"`, `"name"`), Verdict{Held: true, Reason: "cities-missing"}},
		"no answer":      {503, "", Verdict{Reason: "stored-list"}},
		"an empty body":  {200, "", Verdict{Reason: "stored-list"}},
		"the whole list": {200, whole, Verdict{}},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, applied, _ := fixture(t)
			said := verdicts(r)
			answerIBGE(r, 200, whole)
			serve(t, r, writeEdition(t, 200, nil), writeEdition(t, 201, nil))
			ctx := context.Background()
			if err := r.Run(ctx); err != nil {
				t.Fatal(err)
			}
			if got := of(said, "ibge-cities"); len(got) != 1 || got[0].Held || got[0].Reason != "" {
				t.Fatal(got)
			}
			first, _ := readState(r.Root)
			answerIBGE(r, test.status, test.body)
			if err := r.Run(ctx); err != nil {
				t.Fatal("the registry of the day was not published", err)
			}
			second, _ := readState(r.Root)
			if *applied != 2 || second.Success.Key == first.Success.Key || second.Success.AliasHash != first.Success.AliasHash {
				t.Error("not published with the stored list", *applied, second)
			}
			if got := of(said, "ibge-cities"); len(got) != 1 || got[0].Held != test.verdict.Held || got[0].Reason != test.verdict.Reason {
				t.Errorf("%+v, want %+v", got, test.verdict)
			}
		})
	}
}

// Without a stored list there is nothing to publish with, and one that was changed
// on the disk is none.
func TestAStoredListOfCitiesIsNeverTakenUnchecked(t *testing.T) {
	r, _, applied, _ := fixture(t)
	answerIBGE(r, 200, ibgeList(5000))
	if r.Run(context.Background()) == nil || *applied != 0 {
		t.Fatal("a short list was enough for the first edition")
	}
	answerIBGE(r, 200, ibgeList(5570))
	serve(t, r, writeEdition(t, 200, nil), writeEdition(t, 201, nil))
	if err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	state, _ := readState(r.Root)
	if err := os.WriteFile(filepath.Join(r.Root, state.Success.Key, "aliases.json"), []byte(`{"entries":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	answerIBGE(r, 503, "")
	if r.Run(context.Background()) == nil || *applied != 1 {
		t.Fatal("an altered list was used")
	}
}

// Every known way to write a city leads to its code, and no other name to one.
func TestAKnownOldNameOfACityIsTheSameCity(t *testing.T) {
	list := func(body string) map[string]string {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "ibge.json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := WriteAliases(dir); err != nil {
			t.Fatal(err)
		}
		var file struct{ Entries []alias }
		raw, err := os.ReadFile(filepath.Join(dir, "aliases.json"))
		if err != nil || json.Unmarshal(raw, &file) != nil {
			t.Fatal(err)
		}
		found := map[string]string{}
		for _, entry := range file.Entries {
			for _, name := range entry.Aliases {
				// As the preparer compares: without accents and case.
				key := entry.UF + "/" + anpsource.Fold(name)
				if other := found[key]; other != "" && other != entry.IBGE {
					t.Errorf("%s is %s and %s", key, other, entry.IBGE)
				}
				found[key] = entry.IBGE
			}
		}
		return found
	}
	today := list(ibgeList(5571))
	for name, code := range map[string]string{
		"SP/EMBU DAS ARTES": "3515004", "SP/EMBU": "3515004", "MT/SANTO ANTONIO DO LEVERGER": "5107800", "RN/ACU": "2400208", "RN/ASSU": "2400208",
		"SP/EMBU-GUACU": "3515103", "SP/EMBU GUACU": "3515103", "RS/SANT'ANA DO LIVRAMENTO": "4317103", "RS/SANTANA DO LIVRAMENTO": "4317103",
		"SP/SANTA BARBARA D OESTE": "3545803", "SP/SANTA BARBARA DOESTE": "3545803", "RJ/EMBU": "", "SP/EMBU DOS LAGOS": "",
	} {
		if today[name] != code {
			t.Errorf("%s is %q, want %q", name, today[name], code)
		}
	}
	// The day IBGE takes the other name, the one of today still leads there.
	renamed := list(strings.ReplaceAll(ibgeList(5571), `"nome":"EMBU DAS ARTES"`, `"nome":"EMBU"`))
	if renamed["SP/EMBU DAS ARTES"] != "3515004" || renamed["SP/EMBU"] != "3515004" {
		t.Error("the name before the change is lost")
	}
}
