package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
)

func runAPI(args []string, getenv func(string) string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: ops api health | grant-pilot --workspace <uuid> --plan <starter|business|scale> --until <RFC3339> | suspend|restore --workspace <uuid> [--operator <id>]")
	}
	sub := args[0]
	fs := flag.NewFlagSet("ops api "+sub, flag.ContinueOnError)
	operator := fs.String("operator", "", "operator identifier")
	workspace := fs.String("workspace", "", "commercial API workspace UUID")
	planCode := fs.String("plan", "", "plan code (developer|starter|business|scale)")
	until := fs.String("until", "", "RFC3339 UTC expiry timestamp")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if _, err := resolveOperatorID(*operator, getenv); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch sub {
	case "health":
		report, err := adapters.OpsHealth(ctx, pool.Underlying())
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	case "grant-pilot":
		exp, err := time.Parse(time.RFC3339, *until)
		if err != nil || !exp.After(time.Now().UTC()) {
			return errors.New("--until must be a future RFC3339 timestamp")
		}
		if err := adapters.OpsGrantPilot(ctx, pool.Underlying(), *workspace, *planCode, exp); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "pilot %s granted on %s until %s\n", *planCode, *workspace, exp.UTC().Format(time.RFC3339))
		return err
	case "suspend":
		if err := adapters.OpsSetWorkspaceState(ctx, pool.Underlying(), *workspace, "SUSPENDED"); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "workspace %s suspended\n", *workspace)
		return err
	case "restore":
		if err := adapters.OpsSetWorkspaceState(ctx, pool.Underlying(), *workspace, "ACTIVE"); err != nil {
			return err
		}
		_, err := fmt.Fprintf(out, "workspace %s restored\n", *workspace)
		return err
	default:
		return fmt.Errorf("unknown api command %q", sub)
	}
}
