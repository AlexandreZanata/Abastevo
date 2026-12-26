package registrysync

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serve makes the runner download these editions of the registry, one after the
// other, and the last one from then on.
func serve(t *testing.T, r *Runner, editions ...string) {
	t.Helper()
	others, next := r.Client.Transport, 0
	r.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != ANPURL {
			return others.RoundTrip(req)
		}
		raw, err := os.ReadFile(filepath.Join(editions[min(next, len(editions)-1)], "registry.csv"))
		next++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header)}, err
	})}
	r.Analyze = func(previous, current string) error {
		_, err := AnalyzeRegistryEdition(previous, current)
		return err
	}
}

func setAside(t *testing.T, r *Runner) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(r.Root, "refused-*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func isHeld(err error, reason string) bool {
	var refusal Refusal
	return errors.As(err, &refusal) && refusal.Reason == reason
}

func TestARefusedEditionNeverStopsTheNextOne(t *testing.T) {
	r, _, applied, _ := fixture(t)
	missing := func(from, to int) func(int, []string) [][]string {
		return func(i int, station []string) [][]string {
			if i >= from && i < to {
				return nil
			}
			return [][]string{station}
		}
	}
	serve(t, r, writeEdition(t, 200, nil), writeEdition(t, 200, missing(0, 60)), writeEdition(t, 200, missing(0, 70)), writeEdition(t, 201, nil))
	ctx := context.Background()
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	good, _ := readState(r.Root)
	for range 2 {
		if err := r.Run(ctx); !isHeld(err, "row-drop") {
			t.Fatal("a cut edition is not held", err)
		}
		state, err := readState(r.Root)
		if err != nil || state.Pending != nil || state.Success.Key != good.Success.Key {
			t.Fatal("a held edition replaced the good one", state, err)
		}
		// The newest one stays for whoever looks into it.
		aside := setAside(t, r)
		if len(aside) != 1 || !strings.HasPrefix(filepath.Base(aside[0]), "refused-row-drop-") {
			t.Fatal(aside)
		}
		if _, err := os.Stat(filepath.Join(aside[0], "registry.csv")); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Run(ctx); err != nil {
		t.Fatal("the good edition after two held ones", err)
	}
	if state, _ := readState(r.Root); *applied != 2 || state.Success.Key == good.Success.Key || state.Previous.Key != good.Success.Key {
		t.Fatal(*applied, state)
	}
}

// An edition that was frozen before and is refused now gives way in the same run,
// and an interruption still resumes it.
func TestARefusedPendingEditionGivesWayInTheSameRun(t *testing.T) {
	r, fetches, applied, _ := fixture(t)
	serve(t, r, writeEdition(t, 200, nil), writeEdition(t, 201, nil))
	r.Apply = func(context.Context, string) error { return os.ErrDeadlineExceeded }
	ctx := context.Background()
	if r.Run(ctx) == nil || len(setAside(t, r)) != 0 {
		t.Fatal("an interruption is no refusal")
	}
	before, _ := readState(r.Root)
	r.Apply = func(_ context.Context, dir string) error {
		if strings.Contains(dir, before.Pending.Key) {
			return Refusal{"city-conflicts"}
		}
		*applied++
		return nil
	}
	if err := r.Run(ctx); err != nil {
		t.Fatal("the next edition did not enter", err)
	}
	state, _ := readState(r.Root)
	if *applied != 1 || *fetches == 0 || state.Pending != nil || state.Success.Key == before.Pending.Key || len(setAside(t, r)) != 1 {
		t.Fatal(*applied, state, setAside(t, r))
	}
}

// While the refused edition cannot be moved, the next one waits: its folder would be
// taken for a pending edition later, and the old one published over the new.
func TestARefusedEditionThatStaysInTheWayLetsNoOtherPass(t *testing.T) {
	r, _, _, _ := fixture(t)
	serve(t, r, writeEdition(t, 200, nil), writeEdition(t, 201, nil))
	r.Apply = func(context.Context, string) error { return os.ErrDeadlineExceeded }
	ctx := context.Background()
	if r.Run(ctx) == nil {
		t.Fatal("an interruption is no success")
	}
	state, _ := readState(r.Root)
	old := *state.Pending
	var published []string
	r.Apply = func(_ context.Context, dir string) error {
		if strings.Contains(dir, old.Key) {
			return Refusal{"city-conflicts"}
		}
		published = append(published, dir)
		return nil
	}
	inTheWay := filepath.Join(r.Root, "refused-city-conflicts-"+old.SourceHash[:12])
	if err := os.WriteFile(inTheWay, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx); !isHeld(err, "city-conflicts") || len(published) != 0 {
		t.Fatal("another edition passed", err, published)
	}
	if err := os.Remove(inTheWay); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	state, _ = readState(r.Root)
	if len(published) != 1 || state.Pending != nil || !strings.Contains(published[0], state.Success.Key) || len(setAside(t, r)) != 1 {
		t.Fatal(published, state)
	}
}

// What the database refused can be right tomorrow, after somebody corrected it. The
// same edition is then taken up again: a new one would add rows of every station.
func TestAnEditionRefusedByTheDatabaseIsNotLoadedTwice(t *testing.T) {
	r, _, _, _ := fixture(t)
	serve(t, r, writeEdition(t, 200, nil))
	var loaded []string
	refuse := true
	r.Apply = func(_ context.Context, dir string) error {
		loaded = append(loaded, dir)
		if refuse {
			return Refusal{"city-conflicts"}
		}
		return nil
	}
	ctx := context.Background()
	for range 2 {
		if err := r.Run(ctx); !isHeld(err, "city-conflicts") {
			t.Fatal(err)
		}
		if state, _ := readState(r.Root); state.Pending != nil || len(setAside(t, r)) != 1 {
			t.Fatal(state, setAside(t, r))
		}
	}
	refuse = false
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 3 || loaded[0] != loaded[1] || loaded[1] != loaded[2] || len(setAside(t, r)) != 0 {
		t.Fatal("another edition with the same content", loaded, setAside(t, r))
	}
}

// Facts of the refused load would be older than the ones published since then, and
// the publication would leave them out without a word.
func TestARefusedEditionOlderThanTheGoodOneIsLoadedAgain(t *testing.T) {
	r, _, _, _ := fixture(t)
	clock := r.Now()
	r.Now = func() time.Time { clock = clock.Add(24 * time.Hour); return clock }
	refused, good := writeEdition(t, 200, nil), writeEdition(t, 201, nil)
	serve(t, r, refused, good, refused)
	var loaded []string
	r.Apply = func(_ context.Context, dir string) error {
		loaded = append(loaded, dir)
		if len(loaded) == 1 {
			return Refusal{"city-conflicts"}
		}
		return nil
	}
	ctx := context.Background()
	if err := r.Run(ctx); !isHeld(err, "city-conflicts") {
		t.Fatal(err)
	}
	for range 2 {
		if err := r.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(loaded) != 3 || loaded[2] == loaded[0] {
		t.Fatal("the old load came back", loaded)
	}
}

// The process can end after the state was saved and before the folder has its name.
func TestAnInterruptedRefusalIsRepeated(t *testing.T) {
	r, _, _, _ := fixture(t)
	serve(t, r, writeEdition(t, 200, nil))
	r.Apply = func(context.Context, string) error { return Refusal{"city-conflicts"} }
	ctx := context.Background()
	if err := r.Run(ctx); !isHeld(err, "city-conflicts") {
		t.Fatal(err)
	}
	aside := setAside(t, r)
	raw, err := os.ReadFile(filepath.Join(aside[0], "snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, key, _ := strings.Cut(string(raw), `"key":"`)
	if err := os.Rename(aside[0], filepath.Join(r.Root, key[:64])); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx); !isHeld(err, "city-conflicts") || len(setAside(t, r)) != 1 {
		t.Fatal(err, setAside(t, r))
	}
}
