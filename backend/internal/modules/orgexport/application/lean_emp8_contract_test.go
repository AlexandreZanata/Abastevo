package application_test

import (
	"errors"
	"testing"

	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp8Trail.lean: which second right a format may declare, and what a
// file then asks for. The command of an admitted format must carry the same rights.
func TestLeanEmp8ExportSecond(t *testing.T) {
	type in struct{ Read, Second permissions.Permission }
	type out struct {
		Admitted, Complete bool
		Asks               []permissions.Permission
	}
	leancontract.Replay(t, "emp8/export-second", func(c in) out {
		format := syntheticFormat()
		format.read, format.second = c.Read, c.Second
		got := out{Asks: append([]permissions.Permission{}, app.DataPermissions(format)...)}
		formats, err := app.NewRegistry(format)
		if err != nil {
			if !errors.Is(err, domain.ErrInvalid) {
				t.Fatal(err)
			}
			return got
		}
		command, err := app.NewCommand(scopeOf(t, 1), formats, app.CommandInput{OperationID: id(30), Kind: format.kind,
			Parameters: []byte(`{}`)})
		if err != nil {
			t.Fatal("command of an admitted format", c, err)
		}
		got.Admitted, got.Complete, got.Asks = true, command.Complete(), command.DataPermissions()
		return got
	})
}
