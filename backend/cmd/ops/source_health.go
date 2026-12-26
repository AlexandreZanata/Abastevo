package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

// writeHealth shows how every source is: the state, since when, the day of its newest
// data and the reason in words.
func writeHealth(listed []sourcehealth.Listed, out io.Writer) error {
	var newest time.Time
	for _, one := range listed {
		if one.Check.CheckedAt.After(newest) {
			newest = one.Check.CheckedAt
		}
	}
	if newest.IsZero() {
		_, err := io.WriteString(out, "sources: no check yet, see docs/operations/source-health.md\n")
		return err
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "source\tstate\tsince\tnewest data\treason")
	for _, one := range listed {
		if !one.Checked {
			_, _ = fmt.Fprintf(table, "%s\t-\t-\t-\tnot checked yet\n", one.Source.ID)
			continue
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", one.Source.ID, one.Check.State, dayOrNone(one.Check.Since),
			dayOrNone(one.Check.EditionOn), healthReason(one, newest))
	}
	_, _ = fmt.Fprintf(table, "checked %s\n", newest.UTC().Format("2006-01-02 15:04 UTC"))
	return table.Flush()
}

func healthReason(one sourcehealth.Listed, newest time.Time) string {
	check := one.Check
	var parts []string
	if check.Reason != "" {
		text := check.Reason + ": " + sourcehealth.Sentence(check.Reason)
		if check.Detail != "" {
			text += " (" + check.Detail + ")"
		}
		parts = append(parts, text)
	}
	if one.Source.HandMade && check.State == sourcehealth.Late {
		parts = append(parts, "it is renewed by hand")
	}
	if check.FailedDays > 0 && check.State != sourcehealth.Unreachable {
		parts = append(parts, fmt.Sprintf("no answer for %d days", check.FailedDays))
	}
	// The check of this source failed on this side since then.
	if !sameDay(check.CheckedAt, newest) {
		parts = append(parts, "checked on "+dayOrNone(check.CheckedAt.UTC()))
	}
	return strings.Join(parts, "; ")
}

func sameDay(a, b time.Time) bool {
	return a.UTC().Truncate(24 * time.Hour).Equal(b.UTC().Truncate(24 * time.Hour))
}

func dayOrNone(day time.Time) string {
	if day.IsZero() {
		return "-"
	}
	return day.Format(time.DateOnly)
}
