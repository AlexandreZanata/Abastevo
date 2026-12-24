package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	officialapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

// priceHistoryKey names the calendar weeks of the series and the revisions
// behind them (B-BR-HIST-17). It changes when a week appears, is replaced or
// leaves, also one older than the station window. Without weeks it is empty, as
// it is with the series switched off. Change the version with the file format.
func priceHistoryKey(ctx context.Context, reader officialapp.CityWeekSeriesReader, toSurvey string) (string, error) {
	weeks, err := reader.SeriesWeeks(ctx, toSurvey, officialapp.MaxSeriesWeeks)
	if err != nil || len(weeks) == 0 {
		return "", err
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte("price-history-v1\n"))
	for _, week := range weeks {
		_, _ = hash.Write([]byte(week.SurveyStart + "|" + week.SurveyEnd + "|" + week.RevisionID + "\n"))
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// withHistoryKey adds the series to the key of a reconcile job. An empty history
// keeps the key as it was.
func withHistoryKey(key, history string) string {
	if history == "" {
		return key
	}
	sum := sha256.Sum256([]byte(key + "|" + history))
	return hex.EncodeToString(sum[:])
}
