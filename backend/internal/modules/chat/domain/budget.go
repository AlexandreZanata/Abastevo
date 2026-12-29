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

const (
	MaxTripKM        = 10000
	MaxTripsPerMonth = 1000000
	MinEconomyTenths = 5
	MaxEconomyTenths = 1000
)

// FleetPlan describes a whole fleet using one representative trip and
// combined fuel economy. A trip already includes any return leg.
type FleetPlan struct {
	TripKM           int64 `json:"trip_km"`
	TripsPerMonth    int64 `json:"trips_per_month"`
	KMPerLitreTenths int64 `json:"km_per_litre_tenths"`
}

func (f FleetPlan) Valid() bool {
	return f.TripKM >= 1 && f.TripKM <= MaxTripKM &&
		f.TripsPerMonth >= 1 && f.TripsPerMonth <= MaxTripsPerMonth &&
		f.KMPerLitreTenths >= MinEconomyTenths && f.KMPerLitreTenths <= MaxEconomyTenths
}

// Keep a comparable value in the frozen budget so replay detection compares
// the assumptions themselves. MonthlyLitres is for display only.
type FleetEstimate struct {
	FleetPlan
	MonthlyKM         int64  `json:"monthly_km"`
	MonthlyLitres     string `json:"monthly_litres"`
	LitresNumerator   int64  `json:"litres_numerator"`
	LitresDenominator int64  `json:"litres_denominator"`
}

type Budget struct {
	Quote
	Litres int           `json:"litres,omitempty"`
	Cents  int64         `json:"monthly_brl_cents"`
	Fleet  FleetEstimate `json:"fleet,omitzero"`
}

// Valid checks the published week and sample before display or calculation.
func (q Quote) Valid() bool {
	start, err := time.Parse(time.DateOnly, q.Start)
	return err == nil && start.AddDate(0, 0, 6).Format(time.DateOnly) == q.End && (Query{q.State, q.Fuel}).Valid() &&
		q.Denominator > 0 && q.Denominator <= q.Count && q.Numerator > 0 && q.Numerator/q.Denominator <= 1000000
}

// One cent is ten thousandths of BRL. Round half up after multiplying the
// exact volume by the survey mean. Both products can exceed int64.
func (q Quote) monthlyCents(volume *big.Rat) int64 {
	amount := big.NewRat(q.Numerator, q.Denominator)
	amount.Mul(amount, volume)
	amount.Quo(amount, big.NewRat(10, 1))
	amount.Add(amount, big.NewRat(1, 2))
	return new(big.Int).Quo(amount.Num(), amount.Denom()).Int64()
}

func (q Quote) Budget(litres int) (Budget, error) {
	if litres < 1 || litres > 1000 || !q.Valid() {
		return Budget{}, ErrInvalid
	}
	return Budget{Quote: q, Litres: litres, Cents: q.monthlyCents(big.NewRat(int64(litres), 1))}, nil
}

func (q Quote) FleetBudget(plan FleetPlan) (Budget, error) {
	if !plan.Valid() || !q.Valid() {
		return Budget{}, ErrInvalid
	}
	// The validated bounds give at most 10^10 km and 2*10^10 litres.
	// Even at the survey price ceiling, the rounded cents fit in 53 bits.
	km := plan.TripKM * plan.TripsPerMonth
	volume := big.NewRat(km*10, plan.KMPerLitreTenths)
	return Budget{Quote: q, Cents: q.monthlyCents(volume), Fleet: FleetEstimate{
		FleetPlan: plan, MonthlyKM: km, MonthlyLitres: volume.FloatString(3),
		LitresNumerator: volume.Num().Int64(), LitresDenominator: volume.Denom().Int64(),
	}}, nil
}

// DisplayMean is for human readers. Budget always uses the exact ratio.
func (q Quote) DisplayMean() string {
	mean := big.NewRat(q.Numerator, q.Denominator)
	return mean.Quo(mean, big.NewRat(1000, 1)).FloatString(3)
}
