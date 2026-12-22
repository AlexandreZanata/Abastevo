package domain

import (
	"strconv"
	"strings"
)

// Toll is one charging place of the published catalog. Prices are centavos;
// nil means that nobody published the value.
type Toll struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Operator     *string `json:"operator"`
	OperatorID   *string `json:"operator_id"`
	Road         *string `json:"road"`
	UF           *string `json:"uf"`
	Municipality *string `json:"municipality"`
	Lat          float64 `json:"lat"`
	Lon          float64 `json:"lon"`
	Car          *int64  `json:"car"`
	Moto         *int64  `json:"moto"`
	Axle         *int64  `json:"axle"`
	CarWeekend   *int64  `json:"car_weekend"`
	MotoWeekend  *int64  `json:"moto_weekend"`
	AxleWeekend  *int64  `json:"axle_weekend"`
	PriceSource  *string `json:"price_source"`
	PriceDate    *string `json:"price_date"`
	PriceStatus  string  `json:"price_status"`
	ByDistance   bool    `json:"by_distance"`
}

// Price statuses of B-BR-ROAD-02.
const (
	StatusOfficial    = "OFFICIAL"
	StatusCommunity   = "COMMUNITY"
	StatusUnconfirmed = "UNCONFIRMED"
	StatusUnknown     = "UNKNOWN"
)

// VehicleClass is a toll class of B-BR-ROAD-04.
type VehicleClass struct {
	name string
	// base is "moto", "car" or "axle"; halves multiplies it in half steps.
	base   string
	halves int64
}

// ParseVehicleClass reads MOTORCYCLE, CAR, CAR_TRAILER_3_AXLES,
// CAR_TRAILER_4_AXLES or COMMERCIAL_2 to COMMERCIAL_9.
func ParseVehicleClass(raw string) (VehicleClass, bool) {
	switch raw {
	case "MOTORCYCLE":
		return VehicleClass{raw, "moto", 2}, true
	case "CAR":
		return VehicleClass{raw, "car", 2}, true
	case "CAR_TRAILER_3_AXLES":
		return VehicleClass{raw, "car", 3}, true
	case "CAR_TRAILER_4_AXLES":
		return VehicleClass{raw, "car", 4}, true
	}
	number, ok := strings.CutPrefix(raw, "COMMERCIAL_")
	if !ok || len(number) != 1 {
		return VehicleClass{}, false
	}
	axles, err := strconv.Atoi(number)
	if err != nil {
		return VehicleClass{}, false
	}
	return CommercialClass(axles)
}

// CommercialClass is a truck or bus with the given axles.
func CommercialClass(axles int) (VehicleClass, bool) {
	if axles < MinAxles || axles > MaxAxles {
		return VehicleClass{}, false
	}
	return VehicleClass{"COMMERCIAL_" + strconv.Itoa(axles), "axle", int64(axles) * 2}, true
}

func (c VehicleClass) String() string { return c.name }

// Charge is what the class pays, or false when the base price is missing.
func (c VehicleClass) Charge(toll Toll, weekend bool) (int64, bool) {
	base, special := toll.Car, toll.CarWeekend
	switch c.base {
	case "moto":
		base, special = toll.Moto, toll.MotoWeekend
	case "axle":
		base, special = toll.Axle, toll.AxleWeekend
	}
	if weekend && special != nil {
		base = special
	}
	if base == nil {
		return 0, false
	}
	return (*base*c.halves + 1) / 2, true
}

// TollTotals sums a list of tolls without hiding what is missing.
type TollTotals struct {
	Amount      int64
	Priced      int
	Unknown     int
	Unconfirmed int
	ByDistance  int
}

// SumTolls applies B-BR-ROAD-02 and B-BR-ROAD-04 to one pass over the tolls.
func SumTolls(tolls []Toll, class VehicleClass, weekend bool) TollTotals {
	var totals TollTotals
	for _, toll := range tolls {
		if toll.ByDistance {
			totals.ByDistance++
			continue
		}
		amount, ok := class.Charge(toll, weekend)
		if !ok {
			totals.Unknown++
			continue
		}
		totals.Amount += amount
		totals.Priced++
		if toll.PriceStatus == StatusUnconfirmed {
			totals.Unconfirmed++
		}
	}
	return totals
}

// Plus joins the totals of two passes.
func (t TollTotals) Plus(other TollTotals) TollTotals {
	return TollTotals{
		Amount: t.Amount + other.Amount, Priced: t.Priced + other.Priced, Unknown: t.Unknown + other.Unknown,
		Unconfirmed: t.Unconfirmed + other.Unconfirmed, ByDistance: t.ByDistance + other.ByDistance,
	}
}
