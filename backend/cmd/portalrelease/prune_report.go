package main

import (
	"fmt"
	"io"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

// writePruneReport prints one line per kept and removed folder, then the
// totals, so an operator can review a dry run before applying it.
func writePruneReport(w io.Writer, report portalgen.PruneReport) {
	if report.DryRun {
		fmt.Fprintln(w, "dry run: nothing was changed; rerun with --apply to remove the folders below")
	}
	for _, kept := range report.Kept {
		fmt.Fprintf(w, "keep %s %s promoted_at=%s\n", kept.Reason, kept.ContentSHA256, kept.PromotedAt)
	}
	verb := "removed"
	if report.DryRun {
		verb = "would-remove"
	}
	for _, entry := range report.Removed {
		if !report.Measured {
			fmt.Fprintf(w, "%s %s %s promoted_at=%s\n", verb, entry.Reason, entry.Name, orDash(entry.PromotedAt))
			continue
		}
		fmt.Fprintf(w, "%s %s %s promoted_at=%s files=%d bytes=%d freed_inodes=%d freed_bytes=%d\n",
			verb, entry.Reason, entry.Name, orDash(entry.PromotedAt),
			entry.Usage.Files, entry.Usage.Bytes, entry.Usage.FreedInodes, entry.Usage.FreedBytes)
	}
	for _, name := range report.Untouched {
		fmt.Fprintf(w, "untouched %s\n", name)
	}
	fmt.Fprintf(w, "state: drop %d entries, keep %d withdrawn tombstones\n", report.DroppedStateEntries, report.Tombstones)
	if report.Deferred > 0 {
		fmt.Fprintf(w, "deferred: %d stale folders left for the next run (--max-releases)\n", report.Deferred)
	}
	if !report.Measured {
		fmt.Fprintf(w, "total: folders=%d (files not measured: --measure=false; compare df -i / before and after)\n", len(report.Removed))
		return
	}
	fmt.Fprintf(w, "total: folders=%d files=%d bytes=%d (%s) freed_inodes=%d freed_bytes=%d (%s)\n",
		len(report.Removed), report.Total.Files, report.Total.Bytes, gib(report.Total.Bytes),
		report.Total.FreedInodes, report.Total.FreedBytes, gib(report.Total.FreedBytes))
}

func orDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func gib(bytes int64) string {
	return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
}
