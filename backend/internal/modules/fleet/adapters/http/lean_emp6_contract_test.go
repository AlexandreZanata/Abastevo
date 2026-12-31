package http

import (
	"strings"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Panel.lean: the points of a hidden CPF are left out there.
func TestLeanEmp6SupplierShown(t *testing.T) {
	leancontract.Replay(t, "emp6/supplier-shown", func(c struct{ Kind, Document string }) string {
		item := supplierItem(app.SupplierView{ID: "synthetic", Name: "Synthetic supplier", DocumentKind: c.Kind,
			Document: c.Document})
		shown, _ := item["document"].(string)
		if c.Kind == "CPF" {
			for key, value := range item {
				if text, ok := value.(string); ok && strings.Contains(text, c.Document) {
					t.Errorf("%s has the whole CPF", key)
				}
			}
			return strings.NewReplacer(".", "", "-", "").Replace(shown)
		}
		return shown
	})
}
