package com.anpfuel.domain.rule

import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.valueobject.SurveyWeek

/**
 * BR-019 — Active survey week overrides BR-006 default when imported locally.
 *
 * B-BR-APP-SURVEY-04 — the averages and the stations are two files, so each has its own week to show.
 */
object ActiveSurveyWeekRule {

    fun resolveDisplayWeek(
        activeSurveyWeek: SurveyWeek?,
        importedSurveys: List<PriceSurvey>,
    ): SurveyWeek? {
        if (activeSurveyWeek != null) {
            val hasImportedSummary = importedSurveys.any {
                it.surveyWeek == activeSurveyWeek && it.hasSummaryData
            }
            if (hasImportedSummary) {
                return activeSurveyWeek
            }
        }
        return DefaultSurveyWeekRule.selectDefault(importedSurveys)
    }

    /**
     * The week of the station prices. A chosen week stays, also without stations, while there is a newer one: the
     * driver went back on purpose. The newest week gives way to the last one that has its stations.
     */
    fun resolveStationWeek(
        activeSurveyWeek: SurveyWeek?,
        importedSurveys: List<PriceSurvey>,
    ): SurveyWeek? {
        val chosen = importedSurveys.firstOrNull { it.surveyWeek == activeSurveyWeek }
        val newest = importedSurveys.maxByOrNull { it.surveyWeek.endDate }
        if (chosen != null && (chosen.hasStationData || chosen != newest)) return chosen.surveyWeek
        return importedSurveys.filter { it.hasStationData }.maxByOrNull { it.surveyWeek.endDate }?.surveyWeek
            ?: resolveDisplayWeek(activeSurveyWeek, importedSurveys)
    }

    /**
     * The week that the map asks the server for. A chosen week without any file on the phone gives way to the one of the
     * averages: when a file cannot be used here, the server may not have the week either.
     */
    fun resolveMapWeek(
        activeSurveyWeek: SurveyWeek?,
        importedSurveys: List<PriceSurvey>,
    ): SurveyWeek? =
        activeSurveyWeek?.takeIf { week -> importedSurveys.any { it.surveyWeek == week } }
            ?: resolveDisplayWeek(activeSurveyWeek, importedSurveys)
            ?: activeSurveyWeek
}
