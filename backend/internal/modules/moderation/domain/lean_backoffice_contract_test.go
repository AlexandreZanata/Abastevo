package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-BO-23: contracts/lean/Abastevo/Rules/BackofficeReview.lean.
func TestLeanBackofficeCaseMove(t *testing.T) {
	type in struct{ From, Action string }
	leancontract.Replay(t, "backoffice/case-move", func(c in) string {
		next, err := NextStatus(c.Action, c.From)
		if (err == nil) != (next != "") {
			t.Errorf("%s %s: %q with %v", c.From, c.Action, next, err)
		}
		return next
	})
}
