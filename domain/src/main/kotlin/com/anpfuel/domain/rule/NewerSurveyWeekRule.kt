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
     * [downloaded] are the files that reached the phone, stored or not. Nothing is said when the driver went back to an
     * older week, nor before the first week is stored.
     */
    fun find(
        activeSurveyWeek: SurveyWeek?,
        importedSurveys: List<PriceSurvey>,
        downloaded: List<PriceTable>,
    ): NewerSurveyWeek? {
        val shown = DefaultSurveyWeekRule.selectDefault(importedSurveys) ?: return null
        if (ActiveSurveyWeekRule.resolveDisplayWeek(activeSurveyWeek, importedSurveys) != shown) return null

        val refused = downloaded.filter { it.tableType == PriceTableType.WEEKLY_SUMMARY && it.checksum != null }
            .map { NewerSurveyWeek(it.surveyWeek, NewerSurveyWeek.Reason.UNREADABLE) }
        val onlyStations = importedSurveys.filterNot { it.hasSummaryData }
            .map { NewerSurveyWeek(it.surveyWeek, NewerSurveyWeek.Reason.ONLY_STATIONS) }
        val neverArrived = listOfNotNull(activeSurveyWeek)
            .map { NewerSurveyWeek(it, NewerSurveyWeek.Reason.UNREADABLE) }
        // For one week the first reason counts.
        return (refused + onlyStations + neverArrived)
            .filter { it.week.endDate > shown.endDate }
            .maxByOrNull { it.week.endDate }
    }
}
