package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

func TestPruneReportSaysWhatADryRunWouldDo(t *testing.T) {
	report := portalgen.PruneReport{
		DryRun:   true,
		Measured: true,
		Kept: []portalgen.KeptRelease{
			{ContentSHA256: "sha256:cc", Reason: portalgen.KeepCurrent, PromotedAt: "2026-12-15T00:00:00Z"},
			{ContentSHA256: "sha256:bb", Reason: portalgen.KeepPrevious, PromotedAt: "2026-12-14T00:00:00Z"},
		},
		Removed: []portalgen.PrunedEntry{
			{Name: "aa", ContentSHA256: "sha256:aa", Reason: portalgen.PruneSuperseded, PromotedAt: "2026-11-10T00:00:00Z",
				Usage: portalgen.ReleaseUsage{Files: 181545, Bytes: 2 << 30, FreedInodes: 190000, FreedBytes: 3 << 30}},
			{Name: ".tmp-aa-1", Reason: portalgen.PruneInterrupted},
		},
		Untouched:           []string{"notes.txt"},
		DroppedStateEntries: 1,
		Tombstones:          2,
		Deferred:            48,
		Total:               portalgen.ReleaseUsage{Files: 181545, Bytes: 2 << 30, FreedInodes: 190000, FreedBytes: 3 << 30},
	}
	var out bytes.Buffer
	writePruneReport(&out, report)
	text := out.String()
	for _, want := range []string{
		"dry run: nothing was changed",
		"keep current sha256:cc",
		"keep previous sha256:bb",
		"would-remove superseded aa promoted_at=2026-11-10T00:00:00Z files=181545",
		"would-remove interrupted .tmp-aa-1 promoted_at=-",
		"untouched notes.txt",
		"state: drop 1 entries, keep 2 withdrawn tombstones",
		"deferred: 48 stale folders left for the next run",
		"total: folders=2 files=181545 bytes=2147483648 (2.0 GiB) freed_inodes=190000 freed_bytes=3221225472 (3.0 GiB)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("report lacks %q:\n%s", want, text)
		}
	}
	report.DryRun = false
	out.Reset()
	writePruneReport(&out, report)
	if strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), "removed superseded aa") {
		t.Fatalf("applied report:\n%s", out.String())
	}
	// Unmeasured reports never print counts that look like zero files.
	report.DryRun, report.Measured, report.Total, report.Removed[0].Usage = true, false, portalgen.ReleaseUsage{}, portalgen.ReleaseUsage{}
	out.Reset()
	writePruneReport(&out, report)
	if strings.Contains(out.String(), "files=") || !strings.Contains(out.String(), "would-remove superseded aa promoted_at=2026-11-10T00:00:00Z\n") ||
		!strings.Contains(out.String(), "total: folders=2 (files not measured") {
		t.Fatalf("unmeasured report:\n%s", out.String())
	}
}
