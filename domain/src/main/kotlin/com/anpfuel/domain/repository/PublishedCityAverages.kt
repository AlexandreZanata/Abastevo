package com.anpfuel.domain.repository

import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.SurveyWeek

/**
 * B-BR-APP-SURVEY-07 — the averages of a city that the server works out from the station prices of ANP. They are not the
 * averages that ANP publishes, so a screen that shows them says so.
 */
fun interface PublishedCityAverages {
    /** Empty when the newest survey of the server is not [week], the city is unknown, or the server does not answer. */
    suspend fun of(week: SurveyWeek, state: BrazilianState, municipality: String): List<AveragePrice>
}
