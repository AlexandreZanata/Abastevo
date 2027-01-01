package application

import (
	"encoding/json"
	"strings"
	"testing"
)

const commercialSample = `{"kind":"COMMERCIAL","document":{"model":"55","external_number":"15","discount_centavos":10,"freight_centavos":5,"items":[{"sku":"ONE","unit":"UN","quantity_milli":1000,"amount_centavos":100},{"sku":"TWO","unit":"KG","quantity_milli":900,"amount_centavos":200}],"payments":[{"method":"PIX","amount_centavos":200},{"method":"CASH","amount_centavos":95}]}}`

func TestCommercialInput(t *testing.T) {
	var in Input
	if err := json.Unmarshal([]byte(commercialSample), &in); err != nil || !in.Valid() {
		t.Fatal("balanced sample", err)
	}
	for _, pair := range [][2]string{
		{"COMMERCIAL", "SALE"}, {`"15"`, `"000"`}, {`"55"`, `"65"`}, {"PIX", "TRANSFER"},
		{"1000", "0"}, {"ONE", "invalid"}, {"95", "94"}, {"95", "96"}, {"900", "1000000001"},
		{`"discount_centavos":10`, `"discount_centavos":300`}, {`"unit":"KG"`, `"unit":"U"`},
		{`"document":`, `"sku":"ONE","document":`}, {`"document":`, `"amount_centavos":1,"document":`},
	} {
		var bad Input
		b := strings.Replace(commercialSample, pair[0], pair[1], 1)
		if b == commercialSample {
			t.Fatal(pair)
		}
		if json.Unmarshal([]byte(b), &bad) == nil && bad.Valid() {
			t.Error("accepted", pair)
		}
	}
}
