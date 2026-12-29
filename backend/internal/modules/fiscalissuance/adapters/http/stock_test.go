package http

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

func TestStockHistoryRequest(t *testing.T) {
	const fields = `"sku":"A-1","revision":52`
	for i, raw := range []string{
		`{}`, `{"sku":"A-1"}`, `{"revision":1}`, `{"sku":null,"revision":1}`, `{"sku":"A","revision":1.5}`,
		`{"sku":"A","revision":null}`, `{"sku":"A","revision":"1"}`, `{` + fields + `,"cursor":""}`,
		`{` + fields + `,"cursor":null}`, `{` + fields + `,"from":1}`, `{` + fields + `,"SKU":"A"}`, `{` + fields + `,"sk\u0075":"A-1"}`,
		`{` + fields + `,"cursor":"` + strings.Repeat("a", 2049) + `"}`, `{` + fields + strings.Repeat(" ", client.MaxBody) + `}`,
	} {
		if httpapi.DecodeJSON([]byte(raw), new(stockHistory)) == nil {
			t.Errorf("accepted malformed case %d", i)
		}
	}
	var in stockHistory
	if in.MaxRequestBytes() != client.MaxBody || httpapi.DecodeJSON([]byte("{"+fields+"}"), &in) != nil || !in.query(0).Valid() || !in.query(2).Valid() ||
		in.query(1).Valid() || in.query(-1).Valid() || in.query(52).Valid() {
		t.Fatal("bad revision boundary")
	}
	for _, in := range []stockHistory{{SKU: "A", Revision: 0}, {SKU: "A", Revision: 1 << 53}, {SKU: "a", Revision: 1}, {SKU: "", Revision: 1}} {
		if in.query(0).Valid() {
			t.Fatal("invalid input")
		}
	}
}
