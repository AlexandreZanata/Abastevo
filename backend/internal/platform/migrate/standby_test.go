package migrate

import (
	"testing"
	"testing/fstest"
)

// A primary may run one release ahead of its schema, because the release adds
// the missing part itself. A standby cannot: the program on it serves only
// what replication has already brought.
func TestAStandbyNeedsEveryKnownMigration(t *testing.T) {
	checker, err := NewChecker(fstest.MapFS{
		"000001_a.sql": {Data: []byte("SELECT 1;")},
		"000002_b.sql": {Data: []byte("SELECT 2;")},
		schemaMinFile:  {Data: []byte("000001\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	behind := map[string]string{"000001": checksum("SELECT 1;")}
	current := map[string]string{"000001": checksum("SELECT 1;"), "000002": checksum("SELECT 2;")}
	newer := map[string]string{"000001": checksum("SELECT 1;"), "000002": checksum("SELECT 2;"), "000003": "later"}
	for name, c := range map[string]struct {
		recorded   map[string]string
		recovering bool
		accepted   bool
	}{
		"primary behind":  {behind, false, true},
		"primary current": {current, false, true},
		"standby behind":  {behind, true, false},
		"standby current": {current, true, true},
		"standby newer":   {newer, true, true},
		"standby empty":   {map[string]string{}, true, false},
	} {
		if err := checker.judge(Database{Recovering: c.recovering}, c.recorded); (err == nil) != c.accepted {
			t.Errorf("%s: %v, want accepted=%t", name, err, c.accepted)
		}
	}
}
