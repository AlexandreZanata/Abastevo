package domain

import "errors"

// ErrInvalidTrip means a trip input is outside its bounds.
var ErrInvalidTrip = errors.New("trip input out of range")

// TripCostRequest is the energy part of a trip in the units a driver reads
// on the dashboard and on the pump.
type TripCostRequest struct {
	DistanceMeters int64
	// KmLTenths is km per litre (or per kWh) in tenths.
	KmLTenths int64
	// PriceMilli is the price of a litre (or kWh) in thousandths of a real.
	PriceMilli int64
}

// TripEnergy is the energy a trip uses and what it costs.
type TripEnergy struct {
	// VolumeMilli is thousandths of a litre (or kWh).
	VolumeMilli int64
	Cost        int64
}

// Energy applies B-BR-ROAD-05: no hidden correction, halves rounded up.
func (r TripCostRequest) Energy() (TripEnergy, error) {
	if r.DistanceMeters < 0 || r.DistanceMeters > 2*MaxDistanceMeters || r.KmLTenths < 1 || r.KmLTenths > 1_000 || r.PriceMilli < 1 || r.PriceMilli > 100_000 {
		return TripEnergy{}, ErrInvalidTrip
	}
	// meters / (tenths/10 km/l * 1000 m) litres = meters*10/tenths millilitres.
	return TripEnergy{
		VolumeMilli: divRound(r.DistanceMeters*10, r.KmLTenths),
		Cost:        divRound(r.DistanceMeters*r.PriceMilli, r.KmLTenths*1_000),
	}, nil
}
