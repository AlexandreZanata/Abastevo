// Package domain defines the deliberately small chat tool vocabulary.
package domain

import (
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
)

var ErrInvalid = errors.New("chat: invalid input")

const States = "AC AL AP AM BA CE DF ES GO MA MT MS MG PA PB PR PE PI RJ RN RS RO RR SC SP SE TO"
const Fuels = "GASOLINE_REGULAR ETHANOL DIESEL_S10 DIESEL_S500"

type Query struct {
	State string `json:"state"`
	Fuel  string `json:"fuel"`
}

func (q Query) Valid() bool {
	return slices.Contains(strings.Fields(States), q.State) && slices.Contains(strings.Fields(Fuels), q.Fuel)
}

// Quote preserves the exact rational ANP mean in thousandths of BRL per litre.
type Quote struct {
	State       string `json:"state"`
	Fuel        string `json:"fuel"`
	Start       string `json:"survey_week_start"`
	End         string `json:"survey_week_end"`
	Count       int64  `json:"observations"`
	Numerator   int64  `json:"mean_milli_brl_numerator"`
	Denominator int64  `json:"mean_milli_brl_denominator"`
}

type Budget struct {
	Quote
	Litres int   `json:"litres"`
	Cents  int64 `json:"monthly_brl_cents"`
}

func (q Quote) Budget(litres int) (Budget, error) {
	start, err := time.Parse(time.DateOnly, q.Start)
	if err != nil || start.AddDate(0, 0, 6).Format(time.DateOnly) != q.End || !(Query{q.State, q.Fuel}).Valid() ||
		litres < 1 || litres > 1000 || q.Denominator <= 0 || q.Denominator > q.Count || q.Numerator <= 0 || q.Numerator/q.Denominator > 1000000 {
		return Budget{}, ErrInvalid
	}
	mean := big.NewRat(q.Numerator, q.Denominator)
	amount := mean.Mul(mean, big.NewRat(int64(litres), 10))
	amount.Add(amount, big.NewRat(1, 2))
	return Budget{q, litres, new(big.Int).Quo(amount.Num(), amount.Denom()).Int64()}, nil
}

// DisplayMean is for human readers. Budget always uses the exact ratio.
func (q Quote) DisplayMean() string {
	mean := big.NewRat(q.Numerator, q.Denominator)
	return mean.Quo(mean, big.NewRat(1000, 1)).FloatString(3)
}
