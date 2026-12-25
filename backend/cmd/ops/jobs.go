package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// Dead-letter review (docs/operations/monitoring.md): `jobs dead` lists dead
// jobs whose current death has no acknowledgement; `jobs ack-dead` records
// that an operator reviewed each named job and will not replay it, so it
// stops counting toward jobs_dead. Rows are never deleted or edited.
const (
	defaultDeadListLimit = 200
	maxDeadListLimit     = 1000
	deadErrorWidth       = 160
)

var jobIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type deadJobStore interface {
	ListDead(ctx context.Context, limit int32) ([]platformjobs.DeadJob, error)
	AcknowledgeDead(ctx context.Context, id, reason, operatorID string) error
}

type ackDeadArgs struct {
	reason   string
	operator string
	ids      []string
}

func parseDeadListArgs(args []string) (int32, error) {
	fs := flag.NewFlagSet("jobs dead", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	limit := fs.Int("limit", defaultDeadListLimit, "maximum rows to print")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return 0, errors.New("usage: ops jobs dead [--limit <n>]")
	}
	if *limit < 1 || *limit > maxDeadListLimit {
		return 0, fmt.Errorf("--limit must be 1..%d", maxDeadListLimit)
	}
	return int32(*limit), nil
}

func parseAckDeadArgs(args []string, getenv func(string) string) (ackDeadArgs, error) {
	fs := flag.NewFlagSet("jobs ack-dead", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	reason := fs.String("reason", "", "audited reason the jobs will not be replayed")
	operator := fs.String("operator", "", "restricted operator identity")
	if err := fs.Parse(args); err != nil {
		return ackDeadArgs{}, errors.New("usage: ops jobs ack-dead --reason <text> [--operator <id>] <job-uuid> [<job-uuid> ...]")
	}
	if len(strings.TrimSpace(*reason)) < 3 {
		return ackDeadArgs{}, errors.New("--reason must say why the jobs will not be replayed (at least 3 characters)")
	}
	actor, err := resolveOperatorID(*operator, getenv)
	if err != nil {
		return ackDeadArgs{}, err
	}
	if fs.NArg() == 0 {
		return ackDeadArgs{}, errors.New("name at least one dead job UUID")
	}
	seen := map[string]bool{}
	var ids []string
	for _, id := range fs.Args() {
		if !jobIDPattern.MatchString(id) {
			return ackDeadArgs{}, fmt.Errorf("not a job UUID: %q", id)
		}
		key := strings.ToLower(id)
		if !seen[key] {
			seen[key] = true
			ids = append(ids, key)
		}
	}
	return ackDeadArgs{reason: strings.TrimSpace(*reason), operator: actor, ids: ids}, nil
}

func runJobs(args []string, getenv func(string) string, out io.Writer) error {
	if len(args) > 0 && args[0] == "replay-dead" {
		return runReplayDead(args[1:], getenv, out)
	}
	if len(args) == 0 || (args[0] != "dead" && args[0] != "ack-dead") {
		return fmt.Errorf("unknown jobs command %q", strings.Join(args, " "))
	}
	var (
		limit int32
		ack   ackDeadArgs
		err   error
	)
	if args[0] == "dead" {
		limit, err = parseDeadListArgs(args[1:])
	} else {
		ack, err = parseAckDeadArgs(args[1:], getenv)
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, _, err := openPool(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	queue := platformjobs.NewQueue(pool.Underlying())
	if args[0] == "dead" {
		return printDeadJobs(ctx, out, queue, limit)
	}
	return acknowledgeDeadJobs(ctx, out, queue, ack)
}

// printDeadJobs writes one tab-separated line per unacknowledged dead job.
// The error column is flattened to one line and truncated.
func printDeadJobs(ctx context.Context, out io.Writer, store deadJobStore, limit int32) error {
	rows, err := store.ListDead(ctx, limit)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "id\tkind\tattempts\tcreated_at\tlast_error\torg_id")
	for _, r := range rows {
		company := ""
		if r.OrgID != "" {
			company = "\t" + r.OrgID
		}
		fmt.Fprintf(out, "%s\t%s\t%d\t%s\t%s%s\n", r.ID, r.Kind, r.Attempts,
			r.CreatedAt.UTC().Format(time.RFC3339), oneLine(r.LastError, deadErrorWidth), company)
	}
	fmt.Fprintf(out, "unacknowledged dead jobs listed: %d (limit %d)\n", len(rows), limit)
	return nil
}

// acknowledgeDeadJobs acknowledges each job independently. An already
// acknowledged death counts as done, so a re-run converges; a job that is
// not dead is reported and makes the command fail after the others.
func acknowledgeDeadJobs(ctx context.Context, out io.Writer, store deadJobStore, a ackDeadArgs) error {
	failed := 0
	for _, id := range a.ids {
		err := store.AcknowledgeDead(ctx, id, a.reason, a.operator)
		switch {
		case err == nil:
			fmt.Fprintf(out, "acknowledged %s\n", id)
		case errors.Is(err, platformjobs.ErrAlreadyAcknowledged):
			fmt.Fprintf(out, "already acknowledged %s\n", id)
		case errors.Is(err, platformjobs.ErrNotDead):
			failed++
			fmt.Fprintf(out, "not dead %s\n", id)
		default:
			return fmt.Errorf("acknowledge %s: %w", id, err)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d jobs not acknowledged (not dead)", failed, len(a.ids))
	}
	return nil
}

func oneLine(s string, width int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > width {
		return string(r[:width-1]) + "…"
	}
	return s
}
