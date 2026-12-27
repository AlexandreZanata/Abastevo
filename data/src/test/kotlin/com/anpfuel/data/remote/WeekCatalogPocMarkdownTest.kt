package com.anpfuel.data.remote

import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class WeekCatalogPocMarkdownTest {
    @Test fun snapshotCannotCertifyALiveRequest() {
        val report = formatWeekCatalogPocMarkdown(WeekCatalogComparison(51, 50, 50), LocalDate.of(2026, 12, 1))

        assertTrue(report.contains("| Live listing HTTP 200 | **Not measured** |"))
        assertTrue(report.contains("2026-12-01"))
        assertTrue(report.contains("ANP_LIVE_HTML_PATH="))
        assertTrue(report.contains("ANP_LIVE_POC_OUTPUT="))
        assertFalse(report.contains("validate-week-catalog-poc.sh"))
        assertFalse(report.contains("User-Agent"))
        assertEquals(3, report.lines().count { it.contains("**Pass**") })
    }

    @Test fun replayIsOneShellCommandAndRegeneratesTheReportEvenForACachedTest() {
        val report = formatWeekCatalogPocMarkdown(WeekCatalogComparison(50, 50, 50))
        val lines = report.substringAfter("```bash\n").substringBefore("\n```").lines()
        assertEquals(4, lines.size)
        for (line in lines.dropLast(1)) {
            assertEquals(1, line.takeLastWhile { it == '\\' }.length)
        }
        assertTrue(lines[2].contains(":data:testDebugUnitTest --rerun"))
        assertTrue(lines.last().endsWith("AnpListingLiveCatalogValidationTest"))
    }

    @Test fun aLocalReportStillFlagsEachBrokenCatalogRule() {
        for ((counts, rule) in listOf(
            WeekCatalogComparison(49, 49, 49) to "Catalog ≥ 50 weeks",
            WeekCatalogComparison(52, 52, 51) to "Catalog matches complete visible week blocks",
            WeekCatalogComparison(49, 50, 50) to "Catalog ≤ visible week headers",
        )) {
            val report = formatWeekCatalogPocMarkdown(counts)
            assertTrue(report.lines().single { it.startsWith("| $rule") }.contains("**Fail**"))
            assertFalse(report.contains("| Live listing HTTP 200 | **Pass**"))
        }
    }
}
