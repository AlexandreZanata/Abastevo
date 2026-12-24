package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.radar.CitySurveyReader
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.CancellationException

/** What the latest ANP survey has for a city and a fuel. */
sealed interface RadarCoverage {
    data class Found(val stations: Long, val lowestMilliBrl: Long, val survey: SurveyWeek) : RadarCoverage
    data object None : RadarCoverage
    data object Failed : RadarCoverage
}

/** B-BR-NOTIF-11: anybody can see this before a purchase, so it asks for no account and no entitlement. */
class ReadRadarCoverageUseCase(private val surveys: CitySurveyReader) {
    suspend operator fun invoke(city: FeedCity, fuel: FuelProduct): RadarCoverage = try {
        val survey = surveys.latest(city, fuel)
        val lowest = survey.prices.minOfOrNull { it.amountMilliBrl }
        when {
            survey.stationsWithPrice == 0L && lowest == null -> RadarCoverage.None
            survey.stationsWithPrice > 0 && lowest != null -> RadarCoverage.Found(survey.stationsWithPrice, lowest, survey.week)
            else -> RadarCoverage.Failed
        }
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        RadarCoverage.Failed
    }
}
