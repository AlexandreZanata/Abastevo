package enterpriseexport

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"

	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
	officialdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

const (
	// PriceHistoryFile holds the two-year series (B-BR-HIST-17); the kind
	// names its source pin.
	PriceHistoryFile = "price-history.jsonl"
	PriceHistoryKind = "price-history"

	// defaultMaxHistoryPoints is over twice two years of every city and fuel.
	defaultMaxHistoryPoints = 1_000_000
	historyRecordLimit      = 64 << 10
)

// PriceHistorySource is the official module's series port. A nil source, or one
// without weeks, leaves the history out of the snapshot.
type PriceHistorySource = officialapp.CityWeekSeriesReader

type PriceHistoryWeek struct {
	SurveyStart string `json:"survey_start"`
	SurveyEnd   string `json:"survey_end"`
}

// PriceHistoryPin binds the series file and the calendar that its points index.
type PriceHistoryPin struct {
	Kind   string             `json:"kind"`
	Weeks  []PriceHistoryWeek `json:"weeks"`
	Series int                `json:"series"`
	Points int                `json:"points"`
}

// PriceHistoryPoint is one shown week: the index in the calendar of the pin,
// the sellers, their summed price and the lowest and highest price, in
// thousandths of a real. A week that is absent is a gap.
type PriceHistoryPoint [5]int64

// PriceHistorySeries is one place, fuel and unit, with its weeks oldest first.
// Area is empty for Brazil, two digits for a state, else a municipality code.
type PriceHistorySeries struct {
	Level  officialapp.SeriesLevel `json:"level"`
	Area   string                  `json:"area"`
	Fuel   string                  `json:"fuel"`
	Unit   string                  `json:"unit"`
	Points []PriceHistoryPoint     `json:"points"`
}

func (b Builder) maxHistoryPoints() int {
	if b.MaxHistoryPoints <= 0 {
		return defaultMaxHistoryPoints
	}
	return b.MaxHistoryPoints
}

// writePriceHistory streams the series to its file, holding one series at a
// time. Weeks with too few sellers to be shown (B-BR-HIST-15) are not written.
// Without a source or without weeks there is no file and no pin.
func (b Builder) writePriceHistory(ctx context.Context, dir, toSurvey string) (FileDigest, *PriceHistoryPin, error) {
	none := FileDigest{}
	if b.History == nil {
		return none, nil, nil
	}
	weeks, err := b.History.SeriesWeeks(ctx, toSurvey, officialapp.MaxSeriesWeeks)
	if err != nil || len(weeks) == 0 {
		return none, nil, err
	}
	pin := &PriceHistoryPin{Kind: PriceHistoryKind}
	index := make(map[string]int, len(weeks))
	for i, week := range weeks {
		index[week.SurveyStart] = i
		pin.Weeks = append(pin.Weeks, PriceHistoryWeek{SurveyStart: week.SurveyStart, SurveyEnd: week.SurveyEnd})
	}
	file, err := newHashedFile(dir, PriceHistoryFile)
	if err != nil {
		return none, nil, err
	}
	defer func() {
		if !file.closed {
			_, _ = file.Close()
		}
	}()
	enc := json.NewEncoder(file)
	var series PriceHistorySeries
	flush := func() error {
		if len(series.Points) == 0 {
			return nil
		}
		pin.Series++
		pin.Points += len(series.Points)
		if pin.Points > b.maxHistoryPoints() {
			return fmt.Errorf("export: price history budget exceeded")
		}
		err := enc.Encode(series)
		series.Points = series.Points[:0]
		return err
	}
	err = b.History.CityWeekSeries(ctx, toSurvey, officialapp.MaxSeriesWeeks, func(p officialapp.SeriesPoint) error {
		if p.Level != series.Level || p.Area != series.Area || p.FuelProduct != series.Fuel || p.Unit != series.Unit {
			if err := flush(); err != nil {
				return err
			}
			series.Level, series.Area, series.Fuel, series.Unit = p.Level, p.Area, p.FuelProduct, p.Unit
		}
		week, known := index[p.SurveyStart]
		if !known {
			return fmt.Errorf("export: price history week %s is not in the calendar", p.SurveyStart)
		}
		if p.Stations >= officialdomain.SeriesMinimumStations {
			series.Points = append(series.Points, PriceHistoryPoint{int64(week), p.Stations, p.SumMilli, p.MinMilli, p.MaxMilli})
		}
		return nil
	})
	if err != nil {
		return none, nil, err
	}
	if err := flush(); err != nil {
		return none, nil, err
	}
	digest, err := file.Close()
	if err != nil {
		return none, nil, err
	}
	digest.Rows = pin.Series
	return digest, pin, nil
}

// ReadPriceHistory yields the series of a snapshot one at a time, in the order
// Brazil, states, cities. A snapshot without the section yields nothing. The
// file is checked against the manifest as it is read, so the last check comes
// after the last series: an error means that all of them are to be discarded.
func ReadPriceHistory(ctx context.Context, dir string, manifest Manifest, yield func(PriceHistorySeries) error) error {
	pin := manifest.Sources.PriceHistory
	digestAt := slices.IndexFunc(manifest.Files, func(f FileDigest) bool { return f.Name == PriceHistoryFile })
	if pin == nil && digestAt < 0 {
		return nil
	}
	if pin == nil || digestAt < 0 || pin.Kind != PriceHistoryKind || len(pin.Weeks) > officialapp.MaxSeriesWeeks {
		return ErrUnverifiedSnapshot
	}
	digest := manifest.Files[digestAt]
	if digest.Rows != pin.Series || digest.Bytes < 0 || digest.Bytes == math.MaxInt64 {
		return ErrUnverifiedSnapshot
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return ErrUnverifiedSnapshot
	}
	defer root.Close()
	file, err := openCoreFile(root, PriceHistoryFile)
	if err != nil {
		return ErrUnverifiedSnapshot
	}
	defer file.Close()
	raw := &io.LimitedReader{R: file, N: digest.Bytes + 1}
	sum := sha256.New()
	lines := bufio.NewScanner(io.TeeReader(raw, sum))
	lines.Buffer(make([]byte, 4<<10), historyRecordLimit)
	rows, points := 0, 0
	for lines.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var series PriceHistorySeries
		if rows == pin.Series || strictRecord(lines.Bytes(), &series) != nil || !validHistorySeries(series, len(pin.Weeks)) {
			return ErrUnverifiedSnapshot
		}
		rows++
		points += len(series.Points)
		if err := yield(series); err != nil {
			return err
		}
	}
	if lines.Err() != nil || raw.N != 1 || rows != pin.Series || points != pin.Points ||
		"sha256:"+hex.EncodeToString(sum.Sum(nil)) != digest.SHA256 {
		return ErrUnverifiedSnapshot
	}
	return nil
}

func validHistorySeries(s PriceHistorySeries, weeks int) bool {
	areaLength := map[officialapp.SeriesLevel]int{officialapp.SeriesCountry: 0, officialapp.SeriesState: 2, officialapp.SeriesCity: 7}
	length, known := areaLength[s.Level]
	if !known || len(s.Area) != length || s.Fuel == "" || s.Unit == "" || len(s.Points) == 0 {
		return false
	}
	previous := int64(-1)
	for _, point := range s.Points {
		if point[0] <= previous || point[0] >= int64(weeks) || point[1] < officialdomain.SeriesMinimumStations {
			return false
		}
		previous = point[0]
	}
	return true
}
