package migrate

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Panel.lean. A script that does not read as a list of grants stops
// before any connection: the address of the database is malformed.
func TestLeanEmp6RuntimeGrants(t *testing.T) {
	type in struct {
		Header bool
		Lines  []string
	}
	type out struct {
		Refused    string
		Privileges []string
	}
	const none = "-- Schema version: 000501.\nGRANT SELECT ON a TO :\"runtime_role\";\n"
	leancontract.Replay(t, "emp6/runtime-grants", func(c in) out {
		script := strings.Join(c.Lines, "\n") + "\n"
		if c.Header {
			script = "-- Schema version: 000501.\n" + script
		}
		version, privileges, err := parseGrants(script)
		for _, lists := range [][2]string{{script, none}, {none, script}} {
			change, failed := GrantRuntime(t.Context(), "postgres://%zz", lists[0], lists[1], RuntimeRole)
			if change != (GrantChange{}) || failed == nil || strings.Contains(failed.Error(), "grants connect") != (err == nil) {
				t.Fatal("a refused list reached the database, or a good one did not", c, failed)
			}
		}
		if err == nil {
			if version != "000501" {
				t.Fatal("another version", version)
			}
			return out{Privileges: privileges}
		}
		for text, answer := range map[string]string{"no schema version": "SCHEMA", "another statement": "OTHER",
			"no object": "OBJECT", "are empty": "EMPTY"} {
			if strings.Contains(err.Error(), text) {
				return out{answer, []string{}}
			}
		}
		return out{err.Error(), []string{}}
	})
}
