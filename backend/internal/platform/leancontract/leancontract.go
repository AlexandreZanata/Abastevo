// Package leancontract replays the cases of the Lean models against the real
// functions. The proofs in contracts/lean are about a model; these cases tie
// the model to the code, so neither can change alone. Tests only.
package leancontract

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

type file struct {
	Model string `json:"model"`
	Cases []struct {
		In  json.RawMessage `json:"in"`
		Out json.RawMessage `json:"out"`
	} `json:"cases"`
}

// Replay calls answer with every case of a model, such as "forum/transition",
// and fails for each answer that differs from the model.
func Replay[In, Out any](t *testing.T, model string, answer func(In) Out) {
	t.Helper()
	raw, err := os.ReadFile(Path(model))
	if err != nil {
		t.Fatalf("lean contract %s: %v", model, err)
	}
	var cases file
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("lean contract %s: %v", model, err)
	}
	if cases.Model != model || len(cases.Cases) == 0 {
		t.Fatalf("lean contract %s: the file has model %q and %d cases", model, cases.Model, len(cases.Cases))
	}
	wrong := 0
	for _, one := range cases.Cases {
		var in In
		var want Out
		decode(t, model, one.In, &in)
		decode(t, model, one.Out, &want)
		if got := answer(in); !reflect.DeepEqual(got, want) {
			if wrong++; wrong <= 10 {
				t.Errorf("%s %s: the code answers %+v, the contract %+v", model, one.In, got, want)
			}
		}
	}
	if wrong > 10 {
		t.Errorf("%s: %d of %d cases differ", model, wrong, len(cases.Cases))
	}
}

// Path is where the cases of a model are.
func Path(model string) string {
	_, self, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(self), "..", "..", "..", "..", "contracts", "testdata", "lean", filepath.FromSlash(model)+".json")
}

// decode refuses a field that the test does not know: a model that gained an
// input must not be replayed without it.
func decode(t *testing.T, model string, raw json.RawMessage, into any) {
	t.Helper()
	reader := json.NewDecoder(bytes.NewReader(raw))
	reader.DisallowUnknownFields()
	if err := reader.Decode(into); err != nil {
		t.Fatalf("lean contract %s: case %s: %v", model, raw, err)
	}
}
