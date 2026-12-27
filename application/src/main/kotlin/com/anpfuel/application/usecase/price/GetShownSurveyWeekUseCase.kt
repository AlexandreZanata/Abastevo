package com.anpfuel.application.usecase.price

import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.ActiveSurveyWeekRule
import com.anpfuel.domain.rule.NewerSurveyWeek
import com.anpfuel.domain.rule.NewerSurveyWeekRule
import com.anpfuel.domain.valueobject.SurveyWeek

/**
 * The week whose prices are really on the screen (B-BR-APP-SURVEY-05). The chosen week is only a wish until its file is
 * stored, so a screen never puts its dates above the prices of another week.
 */
data class ShownSurveyWeek(
    /** The week of the averages; the chosen one while nothing is stored. */
    val week: SurveyWeek?,
    val mapWeek: SurveyWeek? = week,
    val newer: NewerSurveyWeek? = null,
)

class GetShownSurveyWeekUseCase(
    private val userPreferencesRepository: UserPreferencesRepository,
    private val priceTableRepository: PriceTableRepository,
    private val syncJobRepository: SyncJobRepository,
) {

    suspend operator fun invoke(): ShownSurveyWeek {
        val chosen = userPreferencesRepository.getPreferences().activeSurveyWeek
        val imported = priceTableRepository.getImportedPriceSurveys()
        return ShownSurveyWeek(
            week = ActiveSurveyWeekRule.resolveDisplayWeek(chosen, imported) ?: chosen,
            mapWeek = ActiveSurveyWeekRule.resolveMapWeek(chosen, imported),
            // A file that is on its way did not fail.
            newer = if (syncJobRepository.getCurrentState().isActive) {
                null
            } else {
                NewerSurveyWeekRule.find(chosen, imported, priceTableRepository.getDownloadedPriceTables())
            },
        )
    }
}
