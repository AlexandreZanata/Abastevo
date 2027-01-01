package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	data "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgdata/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// `jobs replay-dead` requeues one dead company closure or Data watch job after
// its rights are rechecked (B-BR-EMP-862..864, EDR-454).
var errReplayUsage = errors.New("usage: ops jobs replay-dead --org <uuid> --reason " +
	strings.Join(platformjobs.ReplayReasons, "|") + " [--operator <uuid>] <job-uuid>")

func parseReplayDeadArgs(args []string, getenv func(string) string) (enterprisesuite.JobReplay, error) {
	var none enterprisesuite.JobReplay
	fs := flag.NewFlagSet("jobs replay-dead", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	org := fs.String("org", "", "company UUID the job belongs to")
	reason := fs.String("reason", "", "why the job can succeed now")
	operator := fs.String("operator", "", "accountable operator UUID")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 || !jobIDPattern.MatchString(fs.Arg(0)) ||
		!slices.Contains(platformjobs.ReplayReasons, *reason) {
		return none, errReplayUsage
	}
	who, err := resolveOperatorID(*operator, getenv)
	if err != nil {
		return none, err
	}
	if _, ok := canonicalUUID(who); !ok {
		return none, errors.New("the operator identity of a job replay must be a canonical UUID")
	}
	id, ok := canonicalUUID(*org)
	if !ok {
		return none, errReplayUsage
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		return none, errReplayUsage
	}
	return enterprisesuite.JobReplay{Scope: scope, JobID: strings.ToLower(fs.Arg(0)), OperatorID: who, Reason: *reason}, nil
}

func runReplayDead(args []string, getenv func(string) string, out io.Writer) error {
	in, err := parseReplayDeadArgs(args, getenv)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, cfg, err := openPool(ctx)
	if err != nil {
		return errors.New("enterprise database unavailable")
	}
	defer pool.Close()
	result, err := enterprisesuite.ReplayDeadJob(ctx, enterprisesuite.Options{
		Enabled: cfg.EnterpriseEnabled, BillingEnabled: cfg.EnterpriseBillingEnabled, Pool: pool.Underlying(),
	}, in)
	if err != nil {
		return replayError(err)
	}
	said := "replayed"
	if result.Already {
		said = "already replayed"
	}
	_, err = fmt.Fprintf(out, "%s %s %s\n", said, result.Kind, in.JobID)
	return err
}

// replayError keeps the named refusals and hides everything else.
func replayError(err error) error {
	if errors.Is(err, database.ErrUnsafeOrgRole) {
		return errUnsafeLogin
	}
	for _, known := range []error{
		enterprisesuite.ErrJobNotFound, enterprisesuite.ErrJobKind, enterprisesuite.ErrJobNotDead,
		enterprisesuite.ErrJobRecoveryDisabled, orgpg.ErrClosureReplayMoot, orgpg.ErrClosureReplayNotDue,
		orgpg.ErrClosureReplayOpenItems, orgpg.ErrClosureReplayFiscal, data.ErrWatchReplayMoot, data.ErrWatchReplayRights,
	} {
		if errors.Is(err, known) {
			return known
		}
	}
	return errors.New("job replay unavailable")
}
