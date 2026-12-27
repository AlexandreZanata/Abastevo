package main

import (
	"context"
	"errors"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/sourcereport"
)

// verdict is the last word about a source, which the health of the sources shows.
// The database accepts only codes, never words of a source.
type verdict struct{ source, outcome, reason, edition string }

func recordVerdict(ctx context.Context, db sourcereport.DBTX, v verdict) error {
	err := sourcereport.New(db).SaveReport(ctx, sourcereport.SaveReportParams{Source: v.source, Outcome: v.outcome, Reason: v.reason, Edition: v.edition})
	if err != nil {
		return errors.New("the verdict was not recorded: the database is older, read only or refused it")
	}
	return nil
}
