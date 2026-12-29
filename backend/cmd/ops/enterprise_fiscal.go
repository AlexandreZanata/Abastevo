package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"

	fiscalbilling "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/billing"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

var errFiscalCheckoutUsage = errors.New("usage: ops enterprise fiscal-checkout show --org <uuid> [--operator <uuid>] | resolve --org <uuid> --checkout <uuid> --reason link.unused|session.expired --operation-id <uuid> [--operator <uuid>]")

// parseFiscalCheckout returns a resolution. Without a checkout it is a list
// request (B-BR-FIS-111).
func parseFiscalCheckout(args []string, getenv func(string) string) (fiscalbilling.Resolution, error) {
	var in fiscalbilling.Resolution
	if len(args) == 0 || args[0] != "show" && args[0] != "resolve" {
		return in, errFiscalCheckoutUsage
	}
	flags := flag.NewFlagSet("enterprise fiscal-checkout", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	org := flags.String("org", "", "organization UUID")
	operator := flags.String("operator", "", "accountable operator UUID")
	if args[0] == "resolve" {
		flags.StringVar(&in.Checkout, "checkout", "", "operation UUID of the reservation")
		flags.StringVar(&in.Reason, "reason", "", "what the provider shows for the link")
		flags.StringVar(&in.OperationID, "operation-id", "", "operation UUID, reused only to retry")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return in, errFiscalCheckoutUsage
	}
	who, err := resolveOperatorID(*operator, getenv)
	if err != nil {
		return in, err
	}
	id, ok := canonicalUUID(*org)
	if !ok || !audit.ValidID(who) {
		return in, errFiscalCheckoutUsage
	}
	if args[0] == "resolve" && (!audit.ValidID(in.Checkout) || !audit.ValidID(in.OperationID) || in.Checkout == in.OperationID ||
		!slices.Contains(fiscalbilling.ResolutionReasons, in.Reason)) {
		return in, errFiscalCheckoutUsage
	}
	in.Operator = who
	if in.Scope, err = kernel.NewOrgScope(id); err != nil {
		return in, errFiscalCheckoutUsage
	}
	return in, nil
}

func runFiscalCheckout(args []string, getenv func(string) string, out io.Writer) error {
	in, err := parseFiscalCheckout(args, getenv)
	if err != nil {
		return err
	}
	catalog, err := audit.NewCatalog(fiscalbilling.ResolutionAuditDefinitions())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return errors.New("enterprise database unavailable")
	}
	defer pool.Close()
	resolver := fiscalbilling.Resolver{Pool: pool.Underlying(), Audit: auditpg.NewStore(pool.Underlying(), catalog)}
	if in.Checkout == "" {
		rows, err := resolver.List(ctx, in.Scope)
		if err != nil {
			return fiscalCheckoutError(err)
		}
		for _, r := range rows {
			if _, err := fmt.Fprintf(out, "checkout %s plan=%s state=%s age_seconds=%d resolvable=%t\n", r.Checkout, r.Plan, r.State, r.AgeSeconds, r.Resolvable); err != nil {
				return err
			}
		}
		return nil
	}
	replayed, err := resolver.Resolve(ctx, in)
	if err != nil {
		return fiscalCheckoutError(err)
	}
	_, err = fmt.Fprintf(out, "checkout %s resolved reason=%s replayed=%t\n", in.Checkout, in.Reason, replayed)
	return err
}

// Only registered refusals are printed: a database error can hold private text.
func fiscalCheckoutError(err error) error {
	if errors.Is(err, database.ErrUnsafeOrgRole) {
		return errUnsafeLogin
	}
	for _, known := range []error{fiscalbilling.ErrCheckoutUnknown, fiscalbilling.ErrCheckoutEvidence, fiscalbilling.ErrCheckoutWaiting, fiscalbilling.ErrResolution, audit.ErrReused} {
		if errors.Is(err, known) {
			return known
		}
	}
	return errors.New("fiscal checkout resolution unavailable")
}
