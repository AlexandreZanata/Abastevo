package database

import (
	"bytes"
	"flag"
	"strings"
	"testing"
)

func TestDSNFlagNeverPrintsTheEnvironmentValue(t *testing.T) {
	const fromEnvironment = "postgres://operator:synthetic-password@127.0.0.1:5432/anpfuel"
	const given = "postgres://operator@127.0.0.1:5432/other"
	for name, tc := range map[string]struct {
		environment string
		args        []string
		want        string
		refused     bool
	}{
		"environment":            {fromEnvironment, nil, fromEnvironment, false},
		"flag before":            {fromEnvironment, []string{"--dsn", given}, given, false},
		"flag alone":             {"", []string{"-dsn=" + given}, given, false},
		"neither":                {"", nil, "", false},
		"help":                   {fromEnvironment, []string{"-h"}, fromEnvironment, true},
		"mistyped argument":      {fromEnvironment, []string{"--dns", given}, fromEnvironment, true},
		"value missing for flag": {fromEnvironment, []string{"--dsn"}, fromEnvironment, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ANPFUEL_DATABASE_URL", tc.environment)
			var printed bytes.Buffer
			flags := flag.NewFlagSet("command", flag.ContinueOnError)
			flags.SetOutput(&printed)
			dsn := DSNFlag(flags)
			if err := flags.Parse(tc.args); (err != nil) != tc.refused {
				t.Fatalf("parse: %v", err)
			}
			if *dsn != tc.want {
				t.Fatalf("dsn = %q, want %q", *dsn, tc.want)
			}
			if tc.refused && !strings.Contains(printed.String(), "ANPFUEL_DATABASE_URL") {
				t.Fatalf("the help does not name the variable: %s", &printed)
			}
			if strings.Contains(printed.String(), "synthetic-password") {
				t.Fatalf("the help prints the value: %s", &printed)
			}
		})
	}
}
