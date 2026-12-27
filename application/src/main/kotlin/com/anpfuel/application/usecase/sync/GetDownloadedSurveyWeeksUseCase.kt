package com.anpfuel.application.usecase.sync

import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.valueobject.SurveyWeek

/**
 * Returns the survey weeks already downloaded locally (one of the two files is enough),
 * so the week picker can badge them and offer them without a connection. The first screen shows averages, so the first
 * week of a new installation is one [onlyWithAverages] (B-BR-APP-SURVEY-04).
 */
class GetDownloadedSurveyWeeksUseCase(
    private val priceTableRepository: PriceTableRepository,
) {

    suspend operator fun invoke(onlyWithAverages: Boolean = false): Set<SurveyWeek> =
        priceTableRepository.getImportedPriceSurveys()
            .filter { it.hasSummaryData || (it.hasStationData && !onlyWithAverages) }
            .map { it.surveyWeek }
            .toSet()
}
