package application

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanPricesSurveyName(t *testing.T) {
	type in struct {
		Legal string `json:"legal"`
		Trade string `json:"trade"`
	}
	leancontract.Replay(t, "prices/survey-name", func(c in) string {
		return SurveySeller{CNPJ: "11222333000181", LegalName: c.Legal, TradeName: c.Trade}.Name()
	})
}
