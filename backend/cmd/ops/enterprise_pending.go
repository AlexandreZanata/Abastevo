package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	qorg "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/organization"
	orgapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
)

// runEnterprisePending lists the companies waiting for the pilot, oldest
// first (B-BR-EMP-647). It prints the reference the company sees and dates
// only: the name stays in the administrative panel.
func runEnterprisePending(args []string, out io.Writer) error {
	if len(args) != 0 {
		return errors.New("usage: ops enterprise pending")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return errors.New("enterprise database unavailable")
	}
	defer pool.Close()
	rows, err := qorg.New(pool.Underlying()).ListWaitingPilots(ctx, orgapp.WaitingPilotLimit)
	if err != nil {
		return errors.New("enterprise database unavailable")
	}
	return printWaitingPilots(rows, time.Now(), out)
}

func printWaitingPilots(rows []qorg.ListWaitingPilotsRow, now time.Time, out io.Writer) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(out, "no company is waiting for approval")
		return err
	}
	for _, row := range rows {
		days := int(now.Sub(row.RequestedAt.Time).Hours() / 24)
		if _, err := fmt.Fprintf(out, "organization %s requested_at=%s waiting_days=%d\n", row.OrgID, row.RequestedAt.Time.UTC().Format(time.RFC3339), days); err != nil {
			return err
		}
	}
	return nil
}
