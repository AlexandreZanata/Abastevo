package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

const (
	sourcesUsage = "usage: ops sources [--weeks <1..52>] | ops sources accept --source " + domain.SourceSurvey +
		" --checksum <sha256:...> --reasons <code,...> --text <why> [--operator <id>] | ops sources check <workbook.xlsx> [<workbook.xlsx>...]"
	// The current prices of a station go twelve weeks back. An acceptance looks at
	// all the weeks that the list can show.
	defaultHeldWeeks = 12
	maxHeldWeeks     = 52
)

var (
	sheetChecksum = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	errSources    = errors.New(sourcesUsage)
)

type sourceArgs struct {
	weeks    int
	accept   bool
	decision adapters.Acceptance
}

func parseSourcesArgs(args []string, getenv func(string) string) (sourceArgs, error) {
	fs := flag.NewFlagSet("sources", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	weeks := fs.Int("weeks", defaultHeldWeeks, "survey weeks to look at, newest backwards")
	if len(args) == 0 || args[0] != "accept" {
		if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *weeks < 1 || *weeks > maxHeldWeeks {
			return sourceArgs{}, errSources
		}
		return sourceArgs{weeks: *weeks}, nil
	}
	source := fs.String("source", "", "source of the held file")
	checksum := fs.String("checksum", "", "content of the held file")
	reasons := fs.String("reasons", "", "every reason that was shown")
	text := fs.String("text", "", "why the file is right")
	operator := fs.String("operator", "", "restricted operator identity")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 || *weeks != defaultHeldWeeks {
		return sourceArgs{}, errSources
	}
	if *source != domain.SourceSurvey {
		return sourceArgs{}, fmt.Errorf("--source must be %s", domain.SourceSurvey)
	}
	if !sheetChecksum.MatchString(*checksum) {
		return sourceArgs{}, errors.New("--checksum must be the whole checksum that 'ops sources' shows")
	}
	if *reasons == "" {
		return sourceArgs{}, errors.New("--reasons must name every reason that 'ops sources' shows")
	}
	if n := len(strings.TrimSpace(*text)); n < 3 || n > 500 {
		return sourceArgs{}, errors.New("--text must say in 3 to 500 characters why the file is right")
	}
	who, err := resolveOperatorID(*operator, getenv)
	if err != nil {
		return sourceArgs{}, err
	}
	decision := adapters.Acceptance{Checksum: *checksum, Note: *text, OperatorID: who}
	for code := range strings.SplitSeq(*reasons, ",") {
		decision.Reasons = append(decision.Reasons, strings.TrimSpace(code))
	}
	return sourceArgs{weeks: maxHeldWeeks, accept: true, decision: decision}, nil
}

func runSources(args []string, getenv func(string) string, out io.Writer) error {
	if len(args) > 1 && args[0] == "check" {
		return checkWorkbooks(args[1:], out)
	}
	parsed, err := parseSourcesArgs(args, getenv)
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
	since := officialjobs.WeekStart(time.Now().UTC()).AddDate(0, 0, -7*parsed.weeks)
	if parsed.accept {
		return acceptSource(ctx, adapters.NewImporter(pool.Underlying()), parsed.decision, since, out)
	}
	return showSources(ctx, pool.Underlying(), since, out)
}

// showSources shows how each source is, and then what waits for a decision. It only
// reads.
func showSources(ctx context.Context, pool *pgxpool.Pool, since time.Time, out io.Writer) error {
	listed, err := sourcehealth.List(ctx, pool)
	if err != nil {
		return err
	}
	if err := writeHealth(listed, out); err != nil {
		return err
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		return err
	}
	return listSources(ctx, adapters.NewImporter(pool), since, out)
}

// listSources shows the held weeks with everything a person needs to decide. It
// only reads the database, and shows no row of a file.
func listSources(ctx context.Context, importer *adapters.Importer, since time.Time, out io.Writer) error {
	weeks, err := importer.HeldWeeks(ctx, since)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d held since %s\n", domain.SourceSurvey, len(weeks), since.Format(time.DateOnly))
	for _, week := range weeks {
		prices := "no prices yet"
		if week.HasPrices {
			prices = "the prices of an earlier file stay"
		}
		fmt.Fprintf(&b, "\nweek %s to %s, %s\n", week.Start.Format(time.DateOnly), week.End.Format(time.DateOnly), prices)
		fmt.Fprintf(&b, "  file      %s\n  checksum  %s\n", week.SourceURL, week.Checksum)
		fmt.Fprintf(&b, "  read      %s, %d rows can be used, %d cannot\n", week.ReadAt.UTC().Format("2006-01-02 15:04 UTC"), week.Staged, week.Aside)
		if len(week.Findings) == 0 {
			fmt.Fprintf(&b, "  reason    %s\n", domain.ExplainFindings(nil))
		}
		for _, finding := range week.Findings {
			fmt.Fprintf(&b, "  reason    %s\n", finding)
		}
		switch {
		case week.Accepted != nil:
			fmt.Fprintf(&b, "  accepted  by %s on %s, waits for the import\n", week.Accepted.OperatorID, week.Accepted.At.UTC().Format("2006-01-02 15:04 UTC"))
		case week.Acceptable():
			fmt.Fprintf(&b, "  to accept ops sources accept --source %s --checksum %s --reasons %s --text \"<why>\"\n",
				domain.SourceSurvey, week.Checksum, strings.Join(domain.Codes(week.Findings), ","))
		default:
			fmt.Fprint(&b, "  cannot be accepted: it waits for a corrected file or for a release\n")
		}
	}
	_, err = io.WriteString(out, b.String())
	return err
}

func acceptSource(ctx context.Context, importer *adapters.Importer, decision adapters.Acceptance, since time.Time, out io.Writer) error {
	var job string
	week, accepted, err := importer.Accept(ctx, decision, since, func(ctx context.Context, tx pgx.Tx, week adapters.HeldWeek, accepted adapters.Accepted) error {
		queued, err := officialjobs.QueueHeldWeek(ctx, tx, week, "accepted-"+accepted.ID)
		job = queued.ID + " (" + queued.Status + ")"
		return err
	})
	switch {
	case errors.Is(err, domain.ErrNeverAcceptable):
		return fmt.Errorf("%w: %s", err, strings.Join(domain.Codes(week.Findings), ","))
	case errors.Is(err, domain.ErrOtherReasons):
		return fmt.Errorf("%w: --reasons must be %s", err, strings.Join(domain.Codes(week.Findings), ","))
	case err != nil:
		return err
	}
	verb := "accepted"
	if accepted.Already {
		verb = "already accepted"
	}
	_, err = fmt.Fprintf(out, "%s: week %s, by %s on %s\nimport: %s\n", verb, week.Start.Format(time.DateOnly),
		accepted.OperatorID, accepted.At.UTC().Format("2006-01-02 15:04 UTC"), job)
	return err
}

// checkWorkbooks says what the import would do with files that are on this
// computer. It opens no database and no address. Without the week before, a new
// fuel counts as rows that cannot be used.
func checkWorkbooks(files []string, out io.Writer) error {
	parser := anp.Parser{Limits: anp.DefaultLimits()}
	held := 0
	for _, file := range files {
		raw, err := readWorkbook(file, parser.Limits.MaxCompressedBytes)
		if err != nil {
			return err
		}
		check := officialjobs.CheckWorkbook(parser, raw)
		var b strings.Builder
		week := "without a week in the title"
		if !check.Start.IsZero() {
			week = "week " + check.Start.Format(time.DateOnly)
		}
		fmt.Fprintf(&b, "%s: %s\n", file, week)
		fmt.Fprintf(&b, "  can be used  %d rows%s\n", check.Rows, tally(check.Fuels))
		fmt.Fprintf(&b, "  cannot       %d reasons%s\n", len(check.Aside), tally(check.Aside))
		fmt.Fprintf(&b, "  admitted     %d rules%s\n", len(check.Admitted), tally(check.Admitted))
		fmt.Fprintf(&b, "  new fuels    %d%s\n", len(check.NewFuels), tally(check.NewFuels))
		fmt.Fprintf(&b, "  unknown      %d columns, %d rows with a city that is not known\n", check.UnknownColumns, check.UnknownCities)
		if len(check.Findings) == 0 {
			fmt.Fprint(&b, "  the file itself has nothing against it\n")
		} else {
			held++
		}
		for _, finding := range check.Findings {
			fmt.Fprintf(&b, "  held         %s\n", finding)
		}
		if _, err := io.WriteString(out, b.String()); err != nil {
			return err
		}
	}
	if held > 0 {
		return fmt.Errorf("%d of %d files would be held", held, len(files))
	}
	return nil
}

func readWorkbook(file string, limit int64) ([]byte, error) {
	open, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = open.Close() }()
	return io.ReadAll(io.LimitReader(open, limit+1))
}

func tally[N int | int64](counts map[string]N) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(&b, ", %s %d", name, counts[name])
	}
	return b.String()
}
