package nfe

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

// B-BR-FIS-274. The print tests of the panel read these exact bytes, so a
// change in the serializer cannot leave them behind. Set WRITE_SAMPLES to
// rewrite the files after a reviewed change.
func TestPrintSamplesAreSerializerOutput(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		short, long := syntheticDocument(model), syntheticDocument(model)
		first := long.Items[0]
		first.Profile.Description = strings.Repeat("W", 120)
		long.Items, long.Payments = nil, nil
		total := long.FreightCentavos - long.DiscountCentavos
		for i := range goods.MaxItems {
			item := first
			item.SKU, item.AmountCentavos = fmt.Sprintf("X%04dX%s", i+1, strings.Repeat("W", 34)), 1001+int64(i)*37
			total += item.AmountCentavos
			long.Items = append(long.Items, item)
		}
		long.Payments = []goods.Payment{{Method: goods.Pix, AmountCentavos: total}}
		for name, d := range map[string]goods.Document{"3": short, "20": long} {
			raw, err := PrepareDocument(d)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join("../../../../../../contracts/testdata/enterprise/fiscal", "goods-document-"+model+"-"+name+".xml")
			if os.Getenv("WRITE_SAMPLES") != "" {
				if err := os.WriteFile(file, raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(want, raw) {
				t.Errorf("sample %s-%s is not what the serializer writes", model, name)
			}
		}
	}
}
