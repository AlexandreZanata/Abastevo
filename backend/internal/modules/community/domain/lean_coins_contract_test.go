package domain

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractCityGoal(t *testing.T) {
	leancontract.Replay(t, "coins/city-goal", WeeklyGoal)
}
