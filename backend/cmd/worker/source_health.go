package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	chargingjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/jobs"
	chargingread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/charging/adapters/read"
	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	officialdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	qualityread "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/read"
	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/adapters/inmet"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

const (
	// sourceCheckHour is 11:00 UTC: the import of the night has ended by then.
	sourceCheckHour = 11 * time.Hour
	// heldWeeks is how far back discovery can still look for a corrected file.
	heldWeeks = 5
	// dieselTolerance is the part of the reference price of S10 past which the law
	// asks ANTT for a new freight table.
	dieselTolerance = 0.05
	// dieselWeeks is how old a mean price may be and still say something.
	dieselWeeks = 5
)

func sourceHealthSchedule(enabled bool) jobs.Schedule {
	return jobs.Schedule{
		Name: "source-health-daily", Kind: sourcehealth.JobKind, Version: 1,
		Interval: 24 * time.Hour, NotBefore: sourceCheckHour, Enabled: enabled, Reason: "disabled by configuration",
		Build: func(period string) map[string]any { return map[string]any{"period": period} },
	}
}

// sourceHealth is the daily check of every source. The handler is there also while
// the schedule is off, so that one check can be queued by hand.
func sourceHealth(cfg config.Config, pool *pgxpool.Pool) sourcehealth.Job {
	survey := official.NewImporter(pool)
	loads := directory.SourceLoads{Pool: pool}
	return sourcehealth.Job{Pool: pool, Asker: sourcehealth.NewAsker(), Readers: map[string]sourcehealth.Reader{
		sourcehealth.Survey: {
			Signal: func(ctx context.Context, now time.Time) (sourcehealth.Signal, error) {
				return surveySignal(ctx, survey, !cfg.ANPDiscoveryEnabled, now)
			},
			Judge: judgeSurveyPage,
		},
		sourcehealth.Registry:  since(loads.Registry),
		sourcehealth.Positions: since(loads.Positions),
		sourcehealth.TradeNames: {Signal: func(ctx context.Context, _ time.Time) (sourcehealth.Signal, error) {
			month, loaded, err := loads.TradeNames(ctx)
			return sourcehealth.Signal{Served: true, Edition: month, EditionOn: dayOf(loaded)}, err
		}},
		sourcehealth.Cities: {Signal: undated(true)},
		sourcehealth.Quality: qualityReader(cfg, pool, cfg.QualityImportsEnabled && cfg.QualityDiscoveryEnabled,
			"pmqc", quality.StreamPMQCAssay),
		sourcehealth.Fines: qualityReader(cfg, pool, cfg.QualityImportsEnabled && cfg.QualitySanctionsDiscoveryEnabled,
			"sanctions", quality.StreamSanction),
		sourcehealth.Enforcement: qualityReader(cfg, pool, cfg.QualityEnforcementImportsEnabled && cfg.QualityEnforcementDiscoveryEnabled,
			"enforcement", quality.StreamEnforcement),
		sourcehealth.WeatherAlerts: {Signal: undated(cfg.RoadCostsEnabled), Judge: judgeWeatherAlerts},
		sourcehealth.Tolls:         roadCostTable(cfg, func(e roadcost.Editions) time.Time { return e.Tolls }),
		sourcehealth.Freight: {Signal: func(ctx context.Context, now time.Time) (sourcehealth.Signal, error) {
			return freightSignal(ctx, survey, !cfg.RoadCostsEnabled, now)
		}},
		sourcehealth.EnergyFlag: roadCostTable(cfg, func(e roadcost.Editions) time.Time { return e.EnergyFlag }),
		sourcehealth.Vehicles:   roadCostTable(cfg, func(e roadcost.Editions) time.Time { return e.Vehicles }),
		sourcehealth.Lubricants: roadCostTable(cfg, func(e roadcost.Editions) time.Time { return e.Lubricants }),
		sourcehealth.MapData:    roadCostTable(cfg, func(e roadcost.Editions) time.Time { return e.Map }),
		sourcehealth.Charging: {
			Signal: func(ctx context.Context, _ time.Time) (sourcehealth.Signal, error) {
				if !cfg.ChargingReadsEnabled {
					return sourcehealth.Signal{Off: true}, nil
				}
				published, err := chargingread.NewReader(pool).CatalogPublished(ctx)
				return dated(published), err
			},
			Judge: judgeChargingIndex,
		},
		// Nothing in this project reads them yet.
		sourcehealth.Gazette:   {Signal: undated(false)},
		sourcehealth.ForumNews: {Signal: undated(false)},
	}}
}

// dated is a source that people see and that no switch turns off.
func dated(at time.Time) sourcehealth.Signal {
	signal := sourcehealth.Signal{Served: true, EditionOn: dayOf(at)}
	if !at.IsZero() {
		signal.Edition = signal.EditionOn.Format(time.DateOnly)
	}
	return signal
}

func since(read func(context.Context) (time.Time, error)) sourcehealth.Reader {
	return sourcehealth.Reader{Signal: func(ctx context.Context, _ time.Time) (sourcehealth.Signal, error) {
		at, err := read(ctx)
		return dated(at), err
	}}
}

func undated(on bool) func(context.Context, time.Time) (sourcehealth.Signal, error) {
	return func(context.Context, time.Time) (sourcehealth.Signal, error) {
		return sourcehealth.Signal{Off: !on, Served: on}, nil
	}
}

func dayOf(at time.Time) time.Time {
	if at.IsZero() {
		return at
	}
	return at.UTC().Truncate(24 * time.Hour)
}

func surveySignal(ctx context.Context, survey *official.Importer, off bool, now time.Time) (sourcehealth.Signal, error) {
	end, sourceURL, err := survey.NewestWeek(ctx)
	if err != nil {
		return sourcehealth.Signal{}, err
	}
	signal := dated(end)
	signal.Off, signal.Served = off, !end.IsZero()
	second := source.SecondRoot()
	signal.At = []string{source.ANPListingURL, second.ListingURL}
	if source.UnderRoot(second.Allow, sourceURL) {
		signal.At = []string{second.ListingURL, source.ANPListingURL}
		signal.Note = sourcehealth.ReasonSecond
	}
	weeks, err := survey.HeldWeeks(ctx, officialjobs.WeekStart(now).AddDate(0, 0, -7*heldWeeks))
	if err != nil {
		return sourcehealth.Signal{}, err
	}
	var held []string
	for _, week := range weeks {
		if week.Accepted != nil {
			continue // it waits for the import, not for a person
		}
		codes := officialdomain.Codes(week.Findings)
		if len(codes) == 0 {
			codes = []string{sourcehealth.ReasonNotRecorded}
		}
		signal.Held = append(signal.Held, codes...)
		held = append(held, week.Start.Format(time.DateOnly)+" "+strings.Join(codes, "+"))
	}
	signal.Detail = strings.Join(held, "; ")
	return signal, nil
}

func judgeSurveyPage(reply sourcehealth.Reply) string {
	newest, code := officialjobs.NewestListed(reply.URL, reply.Body, reply.Now)
	switch {
	case code != "":
		return code
	case newest.After(reply.Signal.EditionOn):
		return sourcehealth.ReasonNewer
	}
	return sourcehealth.Answered
}

// judgeWeatherAlerts reads the alerts as the road costs do. Too many alerts for one
// light request are still judged by how the answer starts.
func judgeWeatherAlerts(reply sourcehealth.Reply) string {
	if answer := reply.Marker(); answer != sourcehealth.Answered || !reply.Whole {
		return answer
	}
	if _, err := inmet.Parse(reply.Body); err != nil {
		return sourcehealth.ReasonAlerts
	}
	return sourcehealth.Answered
}

func judgeChargingIndex(reply sourcehealth.Reply) string {
	sha, at, err := chargingjobs.NewestRevision(reply.Body)
	if err != nil {
		return sourcehealth.ReasonForm
	}
	if known := reply.Source.Known; sha != known.Revision && dayOf(at).After(known.Day()) {
		return sourcehealth.ReasonNewer
	}
	return sourcehealth.Answered
}

func qualityReader(cfg config.Config, pool *pgxpool.Pool, imports bool, name, stream string) sourcehealth.Reader {
	return sourcehealth.Reader{Signal: func(ctx context.Context, now time.Time) (sourcehealth.Signal, error) {
		newest, err := qualityread.NewReader(pool).SourceDay(ctx, now, name, stream)
		return sourcehealth.Signal{
			Off: !imports, Served: cfg.QualityReadsEnabled && newest.Published, Edition: newest.Edition, EditionOn: newest.On,
		}, err
	}}
}

func roadCostTable(cfg config.Config, day func(roadcost.Editions) time.Time) sourcehealth.Reader {
	return sourcehealth.Reader{Signal: func(context.Context, time.Time) (sourcehealth.Signal, error) {
		editions, err := roadcost.ReadEditions(snapshot.Dated)
		signal := dated(day(editions))
		signal.Off, signal.Served = !cfg.RoadCostsEnabled, cfg.RoadCostsEnabled
		return signal, err
	}}
}

// freightSignal compares the price of diesel S10 with the one of the table: past 5%
// the law asks for a new table before the six months end.
func freightSignal(ctx context.Context, survey *official.Importer, off bool, now time.Time) (sourcehealth.Signal, error) {
	editions, err := roadcost.ReadEditions(snapshot.Dated)
	if err != nil {
		return sourcehealth.Signal{}, err
	}
	signal := dated(editions.Freight)
	signal.Off, signal.Served, signal.Edition = off, !off, editions.FreightAct
	mean, err := survey.NationalMean(ctx, "DIESEL_S10", "L", now.AddDate(0, 0, -7*dieselWeeks))
	if err != nil {
		return sourcehealth.Signal{}, err
	}
	return withDiesel(signal, mean, editions.DieselMilli), nil
}

func withDiesel(signal sourcehealth.Signal, mean, reference int64) sourcehealth.Signal {
	if mean == 0 {
		return signal
	}
	moved := float64(mean-reference) / float64(reference)
	signal.Detail = fmt.Sprintf("diesel S10 %.1f%% from the price of the table", 100*moved)
	if math.Abs(moved) > dieselTolerance {
		signal.Old = sourcehealth.ReasonDiesel
	}
	return signal
}
