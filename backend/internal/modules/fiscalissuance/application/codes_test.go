package application

import (
	"strings"
	"testing"
)

func TestCodeQueryLimits(t *testing.T) {
	for _, table := range []string{CodeService, CodeNBS, CodeCity} {
		if !(CodeQuery{Table: table, Query: "ab"}).Valid() || !(CodeQuery{Table: table, Query: strings.Repeat("ç", 80)}).Valid() {
			t.Fatal("refused a search", table)
		}
	}
	for _, q := range []CodeQuery{{}, {Table: "NCM", Query: "filtro"}, {Table: CodeNBS, Query: "a"}, {Table: CodeNBS, Query: " ab"}, {Table: CodeNBS, Query: "ab "},
		{Table: CodeNBS, Query: "a\nb"}, {Table: CodeNBS, Query: "ab\xff"}, {Table: CodeNBS, Query: strings.Repeat("ç", 81)}} {
		if q.Valid() {
			t.Fatal("accepted a search", q.Table)
		}
	}
}
