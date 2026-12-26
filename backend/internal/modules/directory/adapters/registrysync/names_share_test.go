package registrysync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The month of names that lost the field of the trade name is held. The registry
// of the day is published with the names of the last good edition.
func TestAMonthWithoutTradeNamesKeepsTheOnesBefore(t *testing.T) {
	names, _, _ := openCNPJFixture(t)
	filled, competence, trade := 120, "2026-10", "POSTO DE TESTE"
	names.Run = func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "info" {
			return []byte(`{"competence":"` + competence + `"}`), nil
		}
		var rows []string
		for _, id := range strings.Split(strings.TrimPrefix(args[3], "cnpj="), ",") {
			row := map[string]any{"cnpj": id, "situacao_cadastral": "02"}
			// The invented CNPJs count from 1.
			if id[:12] <= fmt.Sprintf("%012d", filled) {
				row["nome_fantasia"] = trade
			}
			raw, _ := json.Marshal(row)
			rows = append(rows, string(raw))
		}
		return []byte(strings.Join(rows, "\n")), nil
	}
	month := func(name string, count int) {
		t.Helper()
		competence, filled = name, count
		// Another content is another snapshot, or the names come from the cache.
		raw := fmt.Appendf(nil, "synthetic snapshot %s %d %q", name, count, trade)
		sum := sha256.Sum256(raw)
		snapshot := filepath.Join(names.DataRoot, "snapshots", "synthetic.ocnpj")
		for path, data := range map[string][]byte{snapshot: raw, snapshot + ".sha256": []byte(hex.EncodeToString(sum[:]))} {
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	r, _, applied, verified := fixture(t)
	r.GenerateNames = names.Generate
	said := verdicts(r)
	serve(t, r, writeEdition(t, 200, nil), writeEdition(t, 200, nil), writeEdition(t, 201, nil))
	ctx := context.Background()
	day := func(want Verdict) Snapshot {
		t.Helper()
		if err := r.Run(ctx); err != nil {
			t.Fatal(err)
		}
		got := of(said, "rfb-names")
		if len(got) != 1 || got[0].Held != want.Held || got[0].Reason != want.Reason || !strings.HasPrefix(got[0].Edition, want.Edition+" ") || len(got[0].Edition) != 20 {
			t.Fatalf("%+v, want %+v", got, want)
		}
		state, err := readState(r.Root)
		if err != nil {
			t.Fatal(err)
		}
		return *state.Success
	}
	month("2026-08", 120)
	first := day(Verdict{Edition: "2026-08"})
	held := Verdict{Held: true, Reason: "names-emptied", Edition: "2026-09"}
	month("2026-09", 0)
	if same := day(held); same.Key != first.Key || *applied != 1 || *verified != 1 {
		t.Fatal("nothing changed but the names that are held", *applied, *verified)
	}
	second := day(held)
	if second.Key == first.Key || second.NameInputsHash != first.NameInputsHash || *applied != 2 {
		t.Fatal("the registry was not published with the names of before", second, *applied)
	}
	trade = "POSTO\x00DE TESTE" // such a name is left out, so it is no name
	month("2026-09", 120)
	if last := day(held); last.NameInputsHash != first.NameInputsHash {
		t.Fatal("names with a zero byte came in")
	}
	trade = "POSTO DE TESTE"
	month("2026-09", 95)
	if last := day(held); last.NameInputsHash != first.NameInputsHash {
		t.Fatal("95 names instead of 120 came in")
	}
	month("2026-10", 97)
	if last := day(Verdict{Edition: "2026-10"}); last.NameInputsHash == first.NameInputsHash {
		t.Fatal("97 names instead of 120 were held")
	}
}
