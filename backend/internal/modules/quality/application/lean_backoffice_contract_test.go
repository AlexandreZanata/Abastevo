package application

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-ENF-02: contracts/lean/Abastevo/Rules/BackofficeData.lean.
func TestLeanBackofficeEnforcementFall(t *testing.T) {
	type in struct{ Published, Rows int }
	leancontract.Replay(t, "backoffice/enforcement-fall", func(c in) bool {
		err := CheckEnforcementFall(c.Published, c.Rows)
		if err != nil && !errors.Is(err, ErrEnforcementRowDrop) {
			t.Errorf("%+v: %v", c, err)
		}
		return err != nil
	})
}
