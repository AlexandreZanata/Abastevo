package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCommandNeverPrintsInputOrConfiguration(t *testing.T) {
	for _, args := range [][]string{nil, {"--dsn", "private-fixture"}, {"--config", "private-fixture"}, {"--config", "/absent/private-fixture", "extra"}} {
		var out bytes.Buffer
		if run(args, strings.NewReader("private-fixture"), &out) == 0 || strings.Contains(out.String(), "private-fixture") || out.Len() == 0 {
			t.Fatal("unsafe CLI response")
		}
	}
}
