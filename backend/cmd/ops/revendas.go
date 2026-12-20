package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"
	"time"

	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/revendasbilling/adapters"
	"github.com/jackc/pgx/v5/pgtype"
)

func validRevendasUUID(raw string) bool {
	var id pgtype.UUID
	return id.Scan(raw) == nil && id.Valid && id.Bytes != [16]byte{} && id.String() == raw
}

// No provider reference is accepted through command arguments or printed.
// A match only checks a digest and cannot mutate a payment or account.
func runRevendas(args []string, getenv func(string) string, in io.Reader, out io.Writer) error {
	invalid := errors.New("invalid Revendas review request")
	if len(args) == 0 || (args[0] != "health" && args[0] != "queue" && args[0] != "match") {
		return invalid
	}
	flags := flag.NewFlagSet("revendas", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	op := flags.String("operator", "", "operator identity")
	var cursor, target string
	if args[0] != "health" {
		flags.StringVar(&cursor, "after", "", "after case UUID")
		flags.StringVar(&target, "case", "", "case UUID")
	}
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return invalid
	}
	actor, err := resolveOperatorID(*op, getenv)
	if err != nil {
		return err
	}
	if strings.TrimSpace(actor) == "" {
		return invalid
	}
	var session string
	if args[0] == "match" {
		if cursor != "" || !validRevendasUUID(target) {
			return invalid
		}
		raw, err := io.ReadAll(io.LimitReader(in, 257))
		if err != nil || len(raw) > 256 {
			return invalid
		}
		session = strings.TrimSpace(string(raw))
		if !strings.HasPrefix(session, "cs_") {
			return invalid
		}
	} else if target != "" || (cursor != "" && !validRevendasUUID(cursor)) {
		return invalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return errors.New("revendas review database unavailable")
	}
	defer pool.Close()
	if args[0] == "health" {
		counts, err := billing.PaymentHealth(ctx, pool.Underlying())
		if err != nil {
			return errors.New("revendas health unavailable")
		}
		return json.NewEncoder(out).Encode(counts)
	}
	if args[0] == "match" {
		state, err := billing.MatchCase(ctx, pool.Underlying(), target, session)
		if err != nil {
			return errors.New("revendas case match unavailable or refused")
		}
		return json.NewEncoder(out).Encode(state)
	}
	rows, err := billing.ListCases(ctx, pool.Underlying(), cursor)
	if err != nil {
		return errors.New("revendas queue unavailable")
	}
	return json.NewEncoder(out).Encode(rows)
}
