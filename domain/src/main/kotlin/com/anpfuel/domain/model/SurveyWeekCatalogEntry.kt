package com.anpfuel.domain.model

import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate

/**
 * One week of the ANP page. The averages (summary) and the stations are two files, and ANP may publish one before
 * the other, so a week needs only one of them (B-BR-APP-SURVEY-04).
 */
data class SurveyWeekCatalogEntry(
    val surveyWeek: SurveyWeek,
    val summaryUrl: String?,
    val stationUrl: String?,
    val publishedAt: LocalDate? = null,
    val operationalNote: String? = null,
) {
    init {
        require(summaryUrl != null || stationUrl != null) { "a week needs at least one file" }
        require(summaryUrl == null || summaryUrl.isNotBlank()) { "summaryUrl must not be blank" }
        require(stationUrl == null || stationUrl.isNotBlank()) { "stationUrl must not be blank" }
        operationalNote?.let { note ->
            if (note.isBlank()) {
                throw DomainException("operationalNote must not be blank when provided")
            }
        }
    }

    companion object {
        fun create(
            surveyWeek: SurveyWeek,
            summaryUrl: String?,
            stationUrl: String?,
            publishedAt: LocalDate? = null,
            operationalNote: String? = null,
        ): SurveyWeekCatalogEntry = SurveyWeekCatalogEntry(
            surveyWeek = surveyWeek,
            summaryUrl = summaryUrl,
            stationUrl = stationUrl,
            publishedAt = publishedAt,
            operationalNote = operationalNote,
        )
    }
}
