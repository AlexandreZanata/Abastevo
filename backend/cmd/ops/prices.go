package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const pricesUsage = "usage: ops prices history --weeks <1..120> [--operator <id>] | ops prices compare [--operator <id>]"

// parsePricesArgs returns the weeks to bring; zero asks for the comparison only.
func parsePricesArgs(args []string, getenv func(string) string) (int, error) {
	if len(args) == 0 {
		return 0, errors.New(pricesUsage)
	}
	fs := flag.NewFlagSet("prices", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	operator := fs.String("operator", "", "restricted operator identity")
	weeks := fs.Int("weeks", 0, "survey weeks to bring, newest backwards")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return 0, errors.New(pricesUsage)
	}
	if _, err := resolveOperatorID(*operator, getenv); err != nil {
		return 0, err
	}
	if args[0] == "history" && officialjobs.ValidHistoryWeeks(*weeks) || args[0] == "compare" && *weeks == 0 {
		return *weeks, nil
	}
	return 0, errors.New(pricesUsage)
}

// runPrices only queues the work. The worker does it, so the command answers at
// once and a closed terminal stops nothing.
func runPrices(args []string, getenv func(string) string, out io.Writer) error {
	weeks, err := parsePricesArgs(args, getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	// One command of each kind per minute: a repeated call finds the same job.
	minute := ":ops:" + time.Now().UTC().Format("2006-01-02T15:04")
	var queued platformjobs.EnqueueResult
	if weeks == 0 {
		queued, err = platformjobs.Enqueue(ctx, pool.Underlying(), officialjobs.ComparisonRefreshKind,
			[]byte(`{"version":1}`), officialjobs.ComparisonRefreshKind+minute, 3, time.Time{})
	} else {
		var payload []byte
		if payload, err = json.Marshal(officialjobs.HistoryPlanPayload{Version: 1, Weeks: weeks}); err != nil {
			return err
		}
		queued, err = platformjobs.Enqueue(ctx, pool.Underlying(), officialjobs.HistoryPlanKind,
			payload, officialjobs.HistoryPlanKind+minute, 3, time.Time{})
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "queued: %s (%s)\n", queued.ID, queued.Status)
	return err
}
