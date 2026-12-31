package migrate

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Panel.lean. The address of the database is malformed, so a script
// that passes every check stops before any connection.
func TestLeanEmp6RuntimeGrants(t *testing.T) {
	type in struct {
		Header bool
		Lines  []string
	}
	leancontract.Replay(t, "emp6/runtime-grants", func(c in) string {
		script := strings.Join(c.Lines, "\n") + "\n"
		if c.Header {
			script = "-- Schema version: 000501.\n" + script
		}
		done, err := GrantRuntime(t.Context(), "postgres://%zz", script, RuntimeRole)
		if done || err == nil {
			t.Fatal("a script ran without a database")
		}
		for text, answer := range map[string]string{"no schema version": "SCHEMA", "another statement": "OTHER",
			"are empty": "EMPTY", "grants connect": "RUNS"} {
			if strings.Contains(err.Error(), text) {
				return answer
			}
		}
		return err.Error()
	})
}
