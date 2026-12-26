package registrysync

import (
	"context"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

func verdicts(r *Runner) *[]Verdict {
	said := &[]Verdict{}
	r.Record = func(_ context.Context, v Verdict) { *said = append(*said, v) }
	return said
}

// of returns what was said of one source since the last call.
func of(said *[]Verdict, source string) []Verdict {
	found := slices.DeleteFunc(slices.Clone(*said), func(v Verdict) bool { return v.Source != source })
	*said = nil
	return found
}

func TestEveryDayLeavesAVerdict(t *testing.T) {
	r, _, _, _ := fixture(t)
	said := verdicts(r)
	good, cut := writeEdition(t, 200, nil), writeEdition(t, 100, nil)
	hash := func(dir string) string {
		t.Helper()
		sum, err := fileHash(dir+"/registry.csv", SourceCap)
		if err != nil {
			t.Fatal(err)
		}
		return "2026-10-10 " + sum[:12]
	}
	next := writeEdition(t, 201, nil)
	serve(t, r, good, good, cut, next, next)
	ctx := context.Background()
	want := func(day string, err error, verdicts ...Verdict) {
		t.Helper()
		if got := of(said, "anp-registry"); !slices.Equal(got, verdicts) {
			t.Errorf("%s: %+v, want %+v (%v)", day, got, verdicts, err)
		}
	}
	want("published", r.Run(ctx), Verdict{Source: "anp-registry", Edition: hash(good)})
	want("unchanged", r.Run(ctx), Verdict{Source: "anp-registry", Edition: hash(good)})
	want("refused before the load", r.Run(ctx), Verdict{Source: "anp-registry", Held: true, Reason: "row-drop", Edition: hash(cut)})
	apply := r.Apply
	r.Apply = func(context.Context, string) error { return Refusal{"city-conflicts"} }
	want("refused by the database", r.Run(ctx), Verdict{Source: "anp-registry", Held: true, Reason: "city-conflicts", Edition: hash(next)})
	// A failure says nothing: the last word stays and gets old.
	r.Apply = func(context.Context, string) error { return os.ErrDeadlineExceeded }
	want("interrupted", r.Run(ctx))
	r.Apply = apply
	want("resumed", r.Run(ctx), Verdict{Source: "anp-registry", Edition: hash(next)})
	verify := r.Verify
	r.Verify = func(context.Context, string) error { return Refusal{"city-conflicts"} }
	want("refused on a day without news", r.Run(ctx), Verdict{Source: "anp-registry", Held: true, Reason: "city-conflicts", Edition: hash(next)})
	if state, _ := readState(r.Root); state.Success == nil || state.Pending != nil {
		t.Error("the published edition was set aside", state)
	}
	r.Verify = verify
	r.Client = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	want("away", r.Run(ctx))
}
