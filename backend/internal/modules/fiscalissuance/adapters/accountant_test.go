package adapters

import (
	"errors"
	"testing"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
)

// B-BR-FIS-258. Whatever shape the query answers with, the parts are the whole
// balance of each side or nothing is shown.
func TestAccountantSidesAreTheWholeBalance(t *testing.T) {
	row := func(direction, bucket, amount string) db.FiscalOpenBalanceRow {
		return db.FiscalOpenBalanceRow{Direction: direction, Bucket: bucket, Amount: amount, Parts: 1, Receivable: "30", Payable: "5"}
	}
	good := []db.FiscalOpenBalanceRow{row("IN", "NOT_DUE", "10"), row("IN", "NOT_DUE", "15"), row("IN", "OVER_90", "5"), row("OUT", "UNDATED", "5")}
	in, out, err := AccountantSides(good)
	if err != nil || in.Total != "30" || in.Buckets[0].Amount != "25" || in.Buckets[0].Parts != 2 || out.Total != "5" || out.Buckets[5].Amount != "5" {
		t.Fatalf("%+v %+v %v", in, out, err)
	}
	empty := db.FiscalOpenBalanceRow{Amount: "0", Receivable: "0", Payable: "0"}
	if in, out, err = AccountantSides([]db.FiscalOpenBalanceRow{empty}); err != nil || in.Total != "0" || out.Total != "0" {
		t.Fatalf("%+v %+v %v", in, out, err)
	}
	hidden := empty
	hidden.Receivable = "1"
	for name, rows := range map[string][]db.FiscalOpenBalanceRow{
		"no row": nil, "a part is missing": good[1:], "a part twice": append(good[:4:4], good[3]), "a hidden balance": {hidden},
		"an empty row beside others": append(good[:4:4], empty), "unknown side": {row("BOTH", "NOT_DUE", "30")}, "unknown bucket": append(good[:3:3], row("OUT", "SOON", "5")),
	} {
		if in, out, err := AccountantSides(rows); !errors.Is(err, app.ErrUnavailable) || in.Buckets != nil || out.Buckets != nil {
			t.Errorf("%s: %+v %+v %v", name, in, out, err)
		}
	}
}
