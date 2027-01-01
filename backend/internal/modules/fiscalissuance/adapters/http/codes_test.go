package http

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestCodeSearchContract(t *testing.T) {
	const good = `{"table":"NBS","query":"conserto de motor"}`
	var in codeSearch
	if httpapi.DecodeJSON([]byte(good), &in) != nil || in.Query != "conserto de motor" || strings.Contains(fmt.Sprintf("%+v", in), "motor") {
		t.Fatal("search refused or printed")
	}
	for _, bad := range []string{"{}", "null", `{"table":"NBS"}`, `{"table":"NBS","query":null}`, `{"table":"NBS","query":""}`,
		`{"Table":"NBS","query":"motor"}`, `{"table":"NBS","query":"motor","select":true}`, `{"table":"NBS","query":"a","query":"b"}`, `{"table":"NBS","query":["motor"]}`} {
		if httpapi.DecodeJSON([]byte(bad), new(codeSearch)) == nil {
			t.Fatal("malformed search accepted", bad)
		}
	}
}
