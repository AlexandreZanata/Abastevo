package application

import (
	"context"
	"fmt"
	"time"
)

// MaxSeriesWeeks bounds the calendar weeks of the history series: two years
// (B-BR-HIST-13).
const MaxSeriesWeeks = 104

// SeriesLevel is the size of the place of a point.
type SeriesLevel int

const (
	SeriesCountry SeriesLevel = iota
	SeriesState
	SeriesCity
)

// SeriesPoint is what the sellers of one place charged for one fuel in one
// survey week (B-BR-HIST-12, 14). Area is empty for Brazil, the two digits that
// open the municipality codes of a state, or a municipality code. Places with
// few sellers are here too, because they are part of the sums above them.
type SeriesPoint struct {
	Level       SeriesLevel
	Area        string
	FuelProduct string
	Unit        string
	SurveyStart string
	SurveyEnd   string
	Stations    int64
	SumMilli    int64
	MinMilli    int64
	MaxMilli    int64
}

// CityWeekSeriesReader is the read-only port of the history series.
type CityWeekSeriesReader interface {
	// CityWeekSeries yields the points of the newest calendar weeks up to
	// toSurvey, one at a time: Brazil, then states, then cities, each by area,
	// fuel, unit and week, oldest first. An error of yield stops the read and is
	// returned.
	CityWeekSeries(ctx context.Context, toSurvey string, weeks int, yield func(SeriesPoint) error) error
}

// ValidateSeries bounds one read of the series.
func ValidateSeries(toSurvey string, weeks int) error {
	if _, err := time.Parse("2006-01-02", toSurvey); err != nil {
		return fmt.Errorf("%w: to_survey", ErrInvalidFilter)
	}
	if weeks < 1 || weeks > MaxSeriesWeeks {
		return fmt.Errorf("%w: series weeks", ErrInvalidFilter)
	}
	return nil
}
