package com.anpfuel.domain.rule

import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-APP-SURVEY-04: averages and stations are two files, so each has its own week to show. */
class StationSurveyWeekTest {

    private val first = SurveyWeek.fromIsoDates("2026-05-24", "2026-05-30")
    private val second = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
    private val third = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")

    @Test
    fun `a week that has only stations is shown in the list of stations`() {
        val imported = listOf(survey(third, averages = false, stations = true), survey(second))

        assertEquals(third, ActiveSurveyWeekRule.resolveStationWeek(third, imported))
        assertEquals(second, ActiveSurveyWeekRule.resolveDisplayWeek(third, imported))
    }

    @Test
    fun `without the stations of the newest week the last ones stay`() {
        val imported = listOf(survey(third, stations = false), survey(second), survey(first))

        assertEquals(second, ActiveSurveyWeekRule.resolveStationWeek(third, imported))
        assertEquals(second, ActiveSurveyWeekRule.resolveStationWeek(null, imported))
        assertEquals(third, ActiveSurveyWeekRule.resolveDisplayWeek(third, imported))
    }

    @Test
    fun `an older week that was chosen is not replaced`() {
        val imported = listOf(survey(third), survey(second, stations = false), survey(first))

        assertEquals(second, ActiveSurveyWeekRule.resolveStationWeek(second, imported))
        assertEquals(first, ActiveSurveyWeekRule.resolveStationWeek(first, imported))
    }

    @Test
    fun `a week that never came in gives way to the last good one`() {
        assertEquals(second, ActiveSurveyWeekRule.resolveStationWeek(third, listOf(survey(second), survey(first))))
        assertEquals(second, ActiveSurveyWeekRule.resolveStationWeek(third, listOf(survey(second, stations = false))))
        assertNull(ActiveSurveyWeekRule.resolveStationWeek(third, emptyList()))
    }

    private fun survey(week: SurveyWeek, averages: Boolean = true, stations: Boolean = true) = PriceSurvey.restore(
        id = DomainId.forSurveyWeek(week),
        surveyWeek = week,
        summaryImportedAt = Instant.EPOCH.takeIf { averages },
        stationImportedAt = Instant.EPOCH.takeIf { stations },
    )
}
