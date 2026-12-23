package application

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// MaxComparedStations bounds one read of the comparison: a screen of stations.
const MaxComparedStations = 20

// Sample says whether a figure may be shown (B-BR-HIST-05).
type Sample string

const (
	Available          Sample = "AVAILABLE"
	InsufficientSample Sample = "INSUFFICIENT_SAMPLE"
)

// ComparisonFacts are the stored counts and sums of one fuel of one station.
// A nil figure was never observed.
type ComparisonFacts struct {
	StationID, Product, Unit, MunicipalityCode string
	SurveyStart, SurveyEnd                     time.Time
	LastAmountMilli                            int64
	LastSurveyStart                            time.Time
	// Weeks, Deviation and EarlierMean follow domain.ComparisonWindows.
	Weeks       [3]int
	Deviation   [3]*int64
	EarlierMean [3]*int64
	CityMean    *int64
	// CityStations counts the sellers of the newest week, also when they are too
	// few for an average.
	CityStations int
}

// ComparisonReader reads the stored comparisons of some stations.
type ComparisonReader interface {
	Comparisons(ctx context.Context, stationIDs []string) ([]ComparisonFacts, error)
}

// ComparisonWindow is what the price of a station usually is beside its city
// in one period. DeviationMilli and Position are empty without enough weeks.
type ComparisonWindow struct {
	Weeks          int              `json:"weeks"`
	ObservedWeeks  int              `json:"observed_weeks"`
	RequiredWeeks  int              `json:"required_weeks"`
	Sample         Sample           `json:"sample"`
	DeviationMilli *int64           `json:"deviation_milli_brl"`
	Position       *domain.Position `json:"position"`
}

// CityTrend is how the city average moved since some weeks before.
type CityTrend struct {
	Weeks            int               `json:"weeks"`
	Sample           Sample            `json:"sample"`
	EarlierMeanMilli *int64            `json:"earlier_mean_milli_brl"`
	ChangeMilli      *int64            `json:"change_milli_brl"`
	Direction        *domain.Direction `json:"direction"`
}

// CityAverage is the average of the newest survey week.
type CityAverage struct {
	MunicipalityCode string      `json:"municipality_code"`
	Sample           Sample      `json:"sample"`
	Stations         int         `json:"stations"`
	RequiredStations int         `json:"required_stations"`
	MeanMilli        *int64      `json:"mean_milli_brl"`
	Trend            []CityTrend `json:"trend"`
}

// FuelComparison is the comparison of one fuel of one station.
type FuelComparison struct {
	Product         string             `json:"fuel_product"`
	Unit            string             `json:"unit"`
	LastAmountMilli int64              `json:"last_amount_milli_brl"`
	LastWeekStart   string             `json:"last_survey_week_start"`
	WeekStart       string             `json:"survey_week_start"`
	WeekEnd         string             `json:"survey_week_end"`
	Windows         []ComparisonWindow `json:"windows"`
	City            CityAverage        `json:"city"`
}

// StationComparison holds no fuel when ANP did not survey the station in the
// last year.
type StationComparison struct {
	StationID string           `json:"station_id"`
	Fuels     []FuelComparison `json:"fuels"`
}

// CompareStations answers each asked station once, in the order asked.
func CompareStations(ctx context.Context, reader ComparisonReader, stationIDs []string) ([]StationComparison, error) {
	facts, err := reader.Comparisons(ctx, stationIDs)
	if err != nil {
		return nil, err
	}
	fuels := map[string][]FuelComparison{}
	for _, fact := range facts {
		fuels[fact.StationID] = append(fuels[fact.StationID], fact.compare())
	}
	out := make([]StationComparison, 0, len(stationIDs))
	for _, id := range stationIDs {
		found := fuels[id]
		if found == nil {
			found = []FuelComparison{}
		}
		out = append(out, StationComparison{StationID: id, Fuels: found})
	}
	return out, nil
}

func (f ComparisonFacts) compare() FuelComparison {
	const day = "2006-01-02"
	out := FuelComparison{
		Product: f.Product, Unit: f.Unit, LastAmountMilli: f.LastAmountMilli,
		LastWeekStart: f.LastSurveyStart.Format(day), WeekStart: f.SurveyStart.Format(day), WeekEnd: f.SurveyEnd.Format(day),
		City: CityAverage{
			MunicipalityCode: f.MunicipalityCode, Sample: InsufficientSample, Stations: f.CityStations,
			RequiredStations: domain.MinCityStations, MeanMilli: f.CityMean,
		},
	}
	if f.CityMean != nil {
		out.City.Sample = Available
	}
	for i, rule := range domain.ComparisonWindows {
		window := ComparisonWindow{Weeks: rule.Weeks, ObservedWeeks: f.Weeks[i], RequiredWeeks: rule.MinWeeks, Sample: InsufficientSample}
		if deviation := f.Deviation[i]; deviation != nil && f.Weeks[i] >= rule.MinWeeks {
			position := domain.PositionOf(*deviation, f.LastAmountMilli)
			window.Sample, window.DeviationMilli, window.Position = Available, deviation, &position
		}
		out.Windows = append(out.Windows, window)
		trend := CityTrend{Weeks: rule.Weeks, Sample: InsufficientSample}
		if earlier := f.EarlierMean[i]; earlier != nil && f.CityMean != nil {
			change := *f.CityMean - *earlier
			direction := domain.DirectionOf(change, *earlier)
			trend.Sample, trend.EarlierMeanMilli, trend.ChangeMilli, trend.Direction = Available, earlier, &change, &direction
		}
		out.City.Trend = append(out.City.Trend, trend)
	}
	return out
}
