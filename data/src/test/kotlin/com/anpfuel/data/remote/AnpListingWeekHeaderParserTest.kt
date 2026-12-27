package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class AnpListingWeekHeaderParserTest {

    @Test
    fun parsesGovBrWeekSectionHeader() {
        val week = AnpListingWeekHeaderParser.parseWeekHeader("07/06/2026 a 13/06/2026")

        assertEquals(SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"), week)
    }

    /** B-BR-ANP-DATE-01 */
    @Test
    fun sevenDaysFromAnotherWeekdayAreTheWeekOfTheirMiddleDay() {
        val weeks = mapOf(
            "17/11/2025 a 23/11/2025" to SurveyWeek.fromIsoDates("2025-11-16", "2025-11-22"),
            "24/11/2025 a 30/11/2025" to SurveyWeek.fromIsoDates("2025-11-23", "2025-11-29"),
            "15/11/2025 a 21/11/2025" to SurveyWeek.fromIsoDates("2025-11-16", "2025-11-22"),
            // Not seven days: nothing says which other days ANP meant.
            "26/12/2022 a 30/12/2022" to SurveyWeek.fromIsoDates("2022-12-26", "2022-12-30"),
        )
        for ((heading, week) in weeks) assertEquals(week, AnpListingWeekHeaderParser.parseWeekHeader(heading), heading)
    }

    @Test
    fun ignoresNonHeaderText() {
        assertNull(AnpListingWeekHeaderParser.parseWeekHeader("Preços médios semanais"))
    }

    @Test
    fun rejectsInvalidDateRange() {
        assertNull(AnpListingWeekHeaderParser.parseWeekHeader("32/13/2026 a 40/01/2026"))
    }
}
