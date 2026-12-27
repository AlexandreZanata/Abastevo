package com.anpfuel.domain.rule

import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek

/** A week after the averages on the screen, and why its averages are not the ones shown. */
data class NewerSurveyWeek(val week: SurveyWeek, val reason: Reason) {
    enum class Reason {
        /** Its file could not be downloaded or used. */
        UNREADABLE,

        /** Only the station prices of the week are on the phone. */
        ONLY_STATIONS,
    }
}

/** B-BR-APP-SURVEY-05 — what the driver is told while the last good week stays on the screen. */
object NewerSurveyWeekRule {

    /**
     * [requested] are the files that were asked for: stored, refused or, without a checksum, not downloaded. Nothing is
     * said when the driver went back to an older week, nor before the first week is stored.
     */
    fun find(
        activeSurveyWeek: SurveyWeek?,
        importedSurveys: List<PriceSurvey>,
        requested: List<PriceTable>,
    ): NewerSurveyWeek? {
        val shown = DefaultSurveyWeekRule.selectDefault(importedSurveys) ?: return null
        if (ActiveSurveyWeekRule.resolveDisplayWeek(activeSurveyWeek, importedSurveys) != shown) return null

        val unreadable = requested.filter { it.tableType == PriceTableType.WEEKLY_SUMMARY }
            .map { NewerSurveyWeek(it.surveyWeek, NewerSurveyWeek.Reason.UNREADABLE) }
        val onlyStations = importedSurveys.filterNot { it.hasSummaryData }
            .map { NewerSurveyWeek(it.surveyWeek, NewerSurveyWeek.Reason.ONLY_STATIONS) }
        val neverArrived = listOfNotNull(activeSurveyWeek)
            .map { NewerSurveyWeek(it, NewerSurveyWeek.Reason.UNREADABLE) }
        // For one week the first reason counts.
        return (unreadable + onlyStations + neverArrived)
            .filter { it.week.endDate > shown.endDate }
            .maxByOrNull { it.week.endDate }
    }
}
