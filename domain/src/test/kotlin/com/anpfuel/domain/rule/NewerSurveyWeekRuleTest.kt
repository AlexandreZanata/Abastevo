package com.anpfuel.domain.rule

import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.rule.NewerSurveyWeek.Reason
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.Instant

/** B-BR-APP-SURVEY-05 */
class NewerSurveyWeekRuleTest {

    private val older = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
    private val shown = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val newest = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
    private val stored = listOf(survey(shown), survey(older))

    @Test
    fun aRefusedFileTellsItsWeekWhileTheLastGoodOneStays() {
        val found = NewerSurveyWeekRule.find(newest, stored, listOf(summary(newest), summary(shown)))

        assertEquals(NewerSurveyWeek(newest, Reason.UNREADABLE), found)
        assertEquals(shown, ActiveSurveyWeekRule.resolveDisplayWeek(newest, stored))
    }

    @Test
    fun aNewerWeekThatTheConnectionDidNotBringIsToldWhileTheChoiceStays() {
        val found = NewerSurveyWeekRule.find(shown, stored, listOf(summary(newest).copy(checksum = null), summary(shown)))

        assertEquals(NewerSurveyWeek(newest, Reason.UNREADABLE), found)
    }

    @Test
    fun aChosenNewestWeekWithoutAnyFileIsTold() {
        assertEquals(NewerSurveyWeek(newest, Reason.UNREADABLE), NewerSurveyWeekRule.find(newest, stored, emptyList()))
    }

    @Test
    fun aWeekWithOnlyItsStationsIsToldAndARefusedAverageComesFirst() {
        val surveys = stored + survey(newest, averages = false)

        assertEquals(NewerSurveyWeek(newest, Reason.ONLY_STATIONS), NewerSurveyWeekRule.find(newest, surveys, emptyList()))
        assertEquals(NewerSurveyWeek(newest, Reason.UNREADABLE), NewerSurveyWeekRule.find(newest, surveys, listOf(summary(newest))))
    }

    @Test
    fun nothingIsToldAboutAStoredOrOlderWeek() {
        val refusedOlder = SurveyWeek.fromIsoDates("2026-05-24", "2026-05-30")

        assertNull(NewerSurveyWeekRule.find(shown, stored, listOf(summary(shown), summary(refusedOlder))))
        assertNull(NewerSurveyWeekRule.find(refusedOlder, stored, emptyList()))
        assertNull(NewerSurveyWeekRule.find(null, stored, listOf(summary(newest).copy(tableType = PriceTableType.STATION_DETAIL))))
    }

    @Test
    fun nothingIsToldWhenTheDriverWentBackOrNothingIsStored() {
        assertNull(NewerSurveyWeekRule.find(older, stored, listOf(summary(newest))))
        assertNull(NewerSurveyWeekRule.find(newest, emptyList(), listOf(summary(newest))))
    }

    @Test
    fun theMapAsksForAWeekThatThePhoneHas() {
        assertEquals(shown, ActiveSurveyWeekRule.resolveMapWeek(newest, stored))
        assertEquals(older, ActiveSurveyWeekRule.resolveMapWeek(older, stored))
        assertEquals(newest, ActiveSurveyWeekRule.resolveMapWeek(newest, stored + survey(newest, averages = false)))
        assertEquals(newest, ActiveSurveyWeekRule.resolveMapWeek(newest, emptyList()))
    }

    private fun survey(week: SurveyWeek, averages: Boolean = true) = PriceSurvey.restore(
        id = DomainId.forSurveyWeek(week),
        surveyWeek = week,
        summaryImportedAt = Instant.EPOCH.takeIf { averages },
        stationImportedAt = Instant.EPOCH,
    )

    private fun summary(week: SurveyWeek) = PriceTable.create(
        id = DomainId.forSurveyWeek(week),
        surveyWeek = week,
        tableType = PriceTableType.WEEKLY_SUMMARY,
        sourceUrl = "https://example.com/resumo_${week.startDate}.xlsx",
        checksum = "a".repeat(64),
    )
}
