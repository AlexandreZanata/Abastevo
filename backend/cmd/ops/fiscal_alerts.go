package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fiscalReminder repeats an open Fiscal case once a day. It waits for a
// person, and nothing is submitted or charged meanwhile.
const fiscalReminder = 24 * time.Hour

// fiscalSignals is what public.fiscal_health() must answer, in order. True
// marks what needs a person. An abandoned reservation only occupies a link.
var fiscalSignals = []struct {
	name string
	call bool
}{
	{"nfe_review", true}, {"nfe_stuck", true}, {"dps_review", true}, {"dps_stuck", true},
	{"event_review", true}, {"event_stuck", true},
	{"billing_unmatched", true}, {"billing_unsettled", true}, {"billing_overdue", true}, {"billing_rejected", true},
	{"billing_abandoned", false},
}

type fiscalSignal struct {
	Signal        string
	Cases         int64
	OldestSeconds int64
}

// readFiscalHealth reads counts only. The function takes no argument and the
// monitoring login may call nothing else of Fiscal.
func readFiscalHealth(ctx context.Context, pool *pgxpool.Pool) ([]fiscalSignal, error) {
	rows, err := pool.Query(ctx, "SELECT signal, cases, oldest_seconds FROM public.fiscal_health()")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[fiscalSignal])
}

// fiscalRule tells which signals have open cases (B-BR-FIS-195). An answer
// that lacks a known signal, or brings an unknown one, is a failed check.
func fiscalRule(enabled bool, read func(context.Context) ([]fiscalSignal, error)) alerts.Rule {
	return alerts.Rule{
		Name: "fiscal_attention", Severity: alerts.SeverityWarning, Cooldown: fiscalReminder, RenotifyOnChange: true,
		Check: func(ctx context.Context) (bool, string, error) {
			if !enabled {
				return false, "", nil
			}
			found, err := read(ctx)
			if err != nil {
				return false, "", err
			}
			if !slices.EqualFunc(found, fiscalSignals, func(got fiscalSignal, want struct {
				name string
				call bool
			}) bool {
				return got.Signal == want.name && got.Cases >= 0
			}) {
				return false, "", errors.New("fiscal health answered other signals")
			}
			var open []string
			for i, signal := range found {
				if fiscalSignals[i].call && signal.Cases > 0 {
					open = append(open, fmt.Sprintf("%s=%d", signal.Signal, signal.Cases))
				}
			}
			return len(open) > 0, strings.Join(open, ","), nil
		},
	}
}
