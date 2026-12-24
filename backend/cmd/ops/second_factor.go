package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

const secondFactorUsage = "usage: ops second-factor reset (--owner | --member <uuid>) --reason <text> [--operator <id>]"

type secondFactorStore interface {
	ResetSecondFactor(ctx context.Context, member, reason string) (bool, error)
}

type secondFactorReset struct {
	member, reason string // an empty member is the owner
}

// parseSecondFactorReset names exactly one person. The audit row has no
// operator column, so the reason carries the operator (B-BR-BO-48).
func parseSecondFactorReset(args []string, getenv func(string) string) (secondFactorReset, error) {
	var none secondFactorReset
	if len(args) == 0 || args[0] != "reset" {
		return none, errors.New(secondFactorUsage)
	}
	fs := flag.NewFlagSet("second-factor reset", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	owner := fs.Bool("owner", false, "the owner of the backoffice")
	member := fs.String("member", "", "person of the team")
	reason := fs.String("reason", "", "audited reason")
	operator := fs.String("operator", "", "restricted operator identity")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || *owner == (*member != "") || (*member != "" && !admindomain.ValidUUID(*member)) ||
		!admindomain.ValidReason(*reason) {
		return none, errors.New(secondFactorUsage + " (reason of 10 characters or more)")
	}
	actor, err := resolveOperatorID(*operator, getenv)
	if err != nil {
		return none, err
	}
	full := "operator " + actor + ": " + strings.TrimSpace(*reason)
	if !admindomain.ValidReason(full) {
		return none, errors.New("operator and reason together must fit in 500 characters")
	}
	return secondFactorReset{member: *member, reason: full}, nil
}

func resetSecondFactor(ctx context.Context, out io.Writer, store secondFactorStore, in secondFactorReset) error {
	removed, err := store.ResetSecondFactor(ctx, in.member, in.reason)
	if err != nil {
		return err
	}
	message := "no second factor for this person; nothing changed"
	if removed {
		message = "second factor removed and sessions ended; the key alone logs in until a new enrolment"
	}
	_, err = fmt.Fprintln(out, message)
	return err
}

func runSecondFactor(args []string, getenv func(string) string, out io.Writer) error {
	in, err := parseSecondFactorReset(args, getenv)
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
	return resetSecondFactor(ctx, out, adapters.NewStore(pool.Underlying()), in)
}
