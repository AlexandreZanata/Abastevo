package http

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
)

// Fields follow the lexical order of the original JSON objects. Keep their
// bytes and ETags stable across the public and commercial routes.
type cityResponse struct {
	IBGE string `json:"ibge"`
	Name string `json:"name"`
	UF   string `json:"uf"`
}

func seat(city domain.City) cityResponse {
	return cityResponse{IBGE: city.IBGE, Name: city.Name, UF: city.UF}
}

type tripTotals struct {
	Axle        int64 `json:"axle"`
	ByDistance  int   `json:"by_distance"`
	Car         int64 `json:"car"`
	Moto        int64 `json:"moto"`
	Priced      int   `json:"priced"`
	Unconfirmed int   `json:"unconfirmed"`
	Unknown     int   `json:"unknown"`
	UnknownAxle int   `json:"unknown_axle"`
	UnknownMoto int   `json:"unknown_moto"`
}

// TripResponse describes the route and the toll coverage.
type TripResponse struct {
	Attribution     string        `json:"attribution"`
	DistanceMeters  int64         `json:"distance_m"`
	DurationSeconds int64         `json:"duration_s"`
	From            cityResponse  `json:"from"`
	GeneratedOn     string        `json:"generated_on"`
	Roads           []string      `json:"roads"`
	To              cityResponse  `json:"to"`
	Tolls           []domain.Toll `json:"tolls"`
	Totals          tripTotals    `json:"totals"`
	UFs             []string      `json:"ufs"`
}

// TripBody is the wire form of a route.
func TripBody(trip application.Trip, generatedOn string) TripResponse {
	total := func(name string) domain.TollTotals {
		class, _ := domain.ParseVehicleClass(name)
		return domain.SumTolls(trip.Tolls, class, false)
	}
	car, moto := total("CAR"), total("MOTORCYCLE")
	// One axle: half of the two-axle commercial class.
	axle := total("COMMERCIAL_2")
	return TripResponse{
		From: seat(trip.Path.From), To: seat(trip.Path.To),
		DistanceMeters: trip.Path.DistanceMeters, DurationSeconds: trip.Path.DurationSeconds,
		Roads: trip.Path.Roads, UFs: trip.Path.UFs, Tolls: trip.Tolls,
		Totals: tripTotals{
			Car: car.Amount, Moto: moto.Amount, Axle: axle.Amount / 2,
			Priced: car.Priced, Unknown: car.Unknown, UnknownMoto: moto.Unknown, UnknownAxle: axle.Unknown,
			Unconfirmed: car.Unconfirmed, ByDistance: car.ByDistance,
		},
		GeneratedOn: generatedOn, Attribution: application.Attribution,
	}
}

type dieselResponse struct {
	Cost        int64 `json:"cost"`
	KmLTenths   int64 `json:"km_l_tenths"`
	LitersMilli int64 `json:"liters_milli"`
	PriceMilli  int64 `json:"price_milli"`
}

// FreightResponse keeps absent estimates distinct from a zero cost.
type FreightResponse struct {
	Act               string          `json:"act"`
	Attribution       string          `json:"attribution"`
	Axles             int             `json:"axles"`
	AxlesUsed         int             `json:"axles_used"`
	Cargo             string          `json:"cargo"`
	Diesel            *dieselResponse `json:"diesel"`
	Displacement      int64           `json:"displacement"`
	DistanceMeters    int64           `json:"distance_m"`
	EffectiveFrom     string          `json:"effective_from"`
	EmptyReturn       int64           `json:"empty_return"`
	Floor             int64           `json:"floor"`
	GeneratedOn       string          `json:"generated_on"`
	Loading           int64           `json:"loading"`
	SourceURL         string          `json:"source_url"`
	Table             string          `json:"table"`
	Toll              int64           `json:"toll"`
	TollReturn        *int64          `json:"toll_return"`
	TollReturnUnknown *int            `json:"toll_return_unknown"`
	TollUnknown       int             `json:"toll_unknown"`
	Total             int64           `json:"total"`
	Trip              *TripResponse   `json:"trip"`
}

// FreightBody is the wire form of a floor calculation.
func FreightBody(floor domain.FreightFloor, question application.FreightQuestion, answer application.FreightAnswer, generatedOn string) FreightResponse {
	body := FreightResponse{
		Act: floor.Act, EffectiveFrom: floor.EffectiveFrom, SourceURL: floor.SourceURL,
		Table: answer.Quote.Table, Cargo: question.Cargo, Axles: question.Axles, AxlesUsed: answer.Quote.AxlesUsed,
		DistanceMeters: answer.DistanceMeters, Displacement: answer.Quote.Displacement, Loading: answer.Quote.Loading,
		EmptyReturn: answer.Quote.EmptyReturn, Floor: answer.Quote.Floor,
		Toll: answer.Toll, TollUnknown: answer.Totals.Unknown + answer.Totals.ByDistance,
		Total:       answer.Quote.Floor + answer.Toll,
		GeneratedOn: generatedOn, Attribution: application.Attribution,
	}
	if back := answer.Return; back != nil {
		amount, unknown := back.Amount, back.Unknown+back.ByDistance
		body.TollReturn, body.TollReturnUnknown = &amount, &unknown
	}
	if answer.Diesel != nil {
		body.Diesel = &dieselResponse{
			LitersMilli: answer.Diesel.VolumeMilli, Cost: answer.Diesel.Cost,
			PriceMilli: question.DieselPriceMilli, KmLTenths: question.DieselKmLTenths,
		}
	}
	if answer.Trip != nil {
		trip := TripBody(*answer.Trip, generatedOn)
		body.Trip = &trip
	}
	return body
}
