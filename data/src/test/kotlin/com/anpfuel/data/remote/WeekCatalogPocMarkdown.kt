package com.anpfuel.data.remote

import java.time.LocalDate

internal fun formatWeekCatalogPocMarkdown(
    comparison: WeekCatalogComparison,
    validatedOn: LocalDate = LocalDate.now(),
): String = buildString {
    appendLine("# Week catalog POC results")
    appendLine()
    appendLine("> Snapshot checked on $validatedOn")
    appendLine("> Phase 12.2.5 checks a saved ANP listing.")
    appendLine()
    appendLine("## Gate 12.2.5 checklist")
    appendLine()
    appendLine("| Criterion | Result | Evidence |")
    appendLine("|-----------|--------|----------|")
    appendLine(
        "| Live listing HTTP 200 | **Not measured** | Local HTML file only |",
    )
    appendLine(
        "| Catalog ≥ 50 weeks (Gate 12.2) | **${if (comparison.catalogEntryCount >= 50) "Pass" else "Fail"}** | " +
            "${comparison.catalogEntryCount} `SurveyWeekCatalogEntry` rows |",
    )
    appendLine(
        "| Catalog matches complete visible week blocks | **" +
            "${if (comparison.catalogEntryCount == comparison.completeVisibleWeekBlockCount) "Pass" else "Fail"}** | " +
            "catalog=${comparison.catalogEntryCount}, complete blocks=${comparison.completeVisibleWeekBlockCount} |",
    )
    appendLine(
        "| Catalog ≤ visible week headers | **" +
            "${if (comparison.catalogEntryCount <= comparison.visibleWeekHeaderCount) "Pass" else "Fail"}** | " +
            "visible headers=${comparison.visibleWeekHeaderCount} |",
    )
    appendLine()
    appendLine("## Counts in the saved listing")
    appendLine()
    appendLine("| Metric | Count |")
    appendLine("|--------|------:|")
    appendLine("| Visible week headers on listing page | ${comparison.visibleWeekHeaderCount} |")
    appendLine("| Complete visible week blocks (summary + station links) | ${comparison.completeVisibleWeekBlockCount} |")
    appendLine("| Discovered `SurveyWeekCatalogEntry` | ${comparison.catalogEntryCount} |")
    appendLine()
    appendLine("## Reproduce with a local listing")
    appendLine()
    appendLine("```bash")
    appendLine("ANP_LIVE_POC=true ANP_LIVE_HTML_PATH=/path/to/listing.html \\")
    appendLine("  ANP_LIVE_POC_OUTPUT=/path/to/report.md \\")
    appendLine("  ./gradlew :data:testDebugUnitTest --rerun \\")
    appendLine("  --tests com.anpfuel.data.remote.AnpListingLiveCatalogValidationTest")
    appendLine("```")
}
