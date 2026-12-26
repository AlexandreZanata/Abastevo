package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	adminstore "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const (
	reactivateUsage = "usage: ops directory reactivate (--station <uuid> | --cnpj <cnpj>) --reason <text> [--against-registry suspended|revoked] [--apply] [--operator <id>]"
	minuteUTC       = "2006-01-02 15:04 UTC"
)

type stationReactivator interface {
	ReactivateStation(context.Context, directory.ReactivationRequest, directory.AuditWriter) (application.Reactivation, error)
}

// parseStationReactivation names exactly one station. The audit row has no
// operator column, so the reason carries the operator.
func parseStationReactivation(args []string, getenv func(string) string) (directory.ReactivationRequest, error) {
	var none, in directory.ReactivationRequest
	fs := flag.NewFlagSet("directory reactivate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	station := fs.String("station", "", "station id")
	cnpj := fs.String("cnpj", "", "CNPJ of the station")
	reason := fs.String("reason", "", "audited reason")
	fs.StringVar(&in.Against, "against-registry", "", "the word of the registry that this decision goes against")
	fs.BoolVar(&in.Apply, "apply", false, "write the decision")
	operator := fs.String("operator", "", "restricted operator identity")
	if fs.Parse(args) != nil || fs.NArg() != 0 || (*station == "") == (*cnpj == "") ||
		(in.Against != "" && in.Against != "suspended" && in.Against != "revoked") || !admindomain.ValidReason(*reason) {
		return none, errors.New(reactivateUsage + " (reason of 10 characters or more)")
	}
	if *station != "" {
		if in.StationID = strings.ToLower(*station); !admindomain.ValidUUID(in.StationID) {
			return none, errors.New("--station is not a station id; use --cnpj for a CNPJ")
		}
	} else {
		parsed, err := kernel.ParseCNPJ(*cnpj)
		if err != nil {
			return none, err
		}
		in.CNPJ = parsed.Normalized()
	}
	actor, err := resolveOperatorID(*operator, getenv)
	if err != nil {
		return none, err
	}
	in.Reason = "operator " + actor + ": " + strings.TrimSpace(*reason)
	if !admindomain.ValidReason(in.Reason) {
		return none, errors.New("operator and reason together must fit in 500 characters")
	}
	return in, nil
}

func runStationReactivation(args []string, getenv func(string) string, out io.Writer) error {
	in, err := parseStationReactivation(args, getenv)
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
	return reactivateStation(ctx, out, directory.NewRepository(pool.Underlying()), in)
}

// reactivateStation shows what the command does, and does it with --apply
// (B-BR-D14). A refusal says why, and changes nothing.
func reactivateStation(ctx context.Context, out io.Writer, stations stationReactivator, in directory.ReactivationRequest) error {
	station, err := stations.ReactivateStation(ctx, in, func(ctx context.Context, tx pgx.Tx, record application.AuditRecord) error {
		return adminstore.RecordOperatorAudit(ctx, tx, adminapp.AuditEvent(record))
	})
	if err != nil {
		return explainReactivation(station, err)
	}
	var b strings.Builder
	if in.Apply {
		b.WriteString("Put back in the lists:\n")
	}
	fmt.Fprintf(&b, "station   %s %s, %s %s\n", station.StationID, station.Name, station.MunicipalityCode, station.State)
	fmt.Fprintf(&b, "status    %s -> active\n", station.Status)
	fmt.Fprintf(&b, "registry  %s\n", registryWord(station.Registry, ", by "))
	if !station.LastAt.IsZero() {
		fmt.Fprintf(&b, "before    put back on %s (%s)\n", station.LastAt.UTC().Format(minuteUTC), station.LastReason)
	}
	if station.Registry.Refuses() {
		b.WriteString("\nWARNING: the registry still says that this station is not authorised. The registry has the last word:\n" +
			"the next edition or act that says so again takes it off the lists.\n")
	}
	if in.Apply {
		fmt.Fprintf(&b, "\nAudit record: %s. Search, map data, rankings, averages and the partner API show the station within minutes.\n"+
			"The static map needs a new map release, and the public site follows at its next export.\n", application.ReactivationAudit)
	} else {
		against := ""
		if station.Registry.Refuses() {
			against = " --against-registry " + station.Registry.Says
		}
		fmt.Fprintf(&b, "\nNothing changed. To put the station back:\n  ops directory reactivate --station %s --operator <id> --reason \"<why>\"%s --apply\n", station.StationID, against)
	}
	_, err = io.WriteString(out, b.String())
	return err
}

func registryWord(word application.RegistryWord, by string) string {
	if word.Says == "" {
		return "says nothing about the authorisation of this station"
	}
	text := word.Says + by + word.Source + ", read " + word.ReadAt.UTC().Format(minuteUTC)
	if !word.Effective.IsZero() {
		text += ", in force since " + word.Effective.Format(time.DateOnly)
	}
	return text
}

func explainReactivation(station application.Reactivation, err error) error {
	switch {
	case errors.Is(err, application.ErrStationListed) && !station.LastAt.IsZero():
		return fmt.Errorf("%w (put back on %s, %s); nothing changed", err, station.LastAt.UTC().Format(minuteUTC), station.LastReason)
	case errors.Is(err, application.ErrStatusUnknown):
		return fmt.Errorf("%w: its status is %q; nothing changed", err, station.Status)
	case errors.Is(err, application.ErrRegistryRefuses), errors.Is(err, application.ErrRegistryDiffers):
		word := registryWord(station.Registry, " (")
		if station.Registry.Says != "" {
			word = "says " + word + ")"
		}
		return fmt.Errorf("%w: it %s; nothing changed. Read the answer without --apply and decide again", err, word)
	case errors.Is(err, application.ErrUnclearStation):
		return fmt.Errorf("%w: another station has it or had it; nothing changed. Find the right one and use --station <uuid>", err)
	case errors.Is(err, application.ErrReadOnlyCopy):
		return err
	case errors.Is(err, application.ErrNotConfirmed):
		return fmt.Errorf("%w. Run the command without --apply: it says whether the station is active already", err)
	}
	return fmt.Errorf("%w; nothing changed", err)
}
