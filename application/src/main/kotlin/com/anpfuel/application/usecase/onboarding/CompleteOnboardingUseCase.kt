package com.anpfuel.application.usecase.onboarding

import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.OnboardingCompletionRule
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive

sealed class CompleteOnboardingResult {
    data object Completed : CompleteOnboardingResult()
    data object AlreadyCompleted : CompleteOnboardingResult()
    data object NotReady : CompleteOnboardingResult()
    data object Skipped : CompleteOnboardingResult()
}

class CompleteOnboardingUseCase(
    private val userPreferencesRepository: UserPreferencesRepository,
    private val priceTableRepository: PriceTableRepository,
) {

    /** True until the first week is on the phone. */
    suspend fun isPending(): Boolean = !userPreferencesRepository.getPreferences().onboardingCompleted

    suspend fun completeAfterSync(
        syncResult: SyncPriceTablesResult,
        selectedWeek: SurveyWeek? = null,
    ): CompleteOnboardingResult {
        val preferences = userPreferencesRepository.getPreferences()
        if (preferences.onboardingCompleted) {
            return CompleteOnboardingResult.AlreadyCompleted
        }

        val hasImportedSummary = if (selectedWeek != null) {
            if (preferences.activeSurveyWeek != selectedWeek) return CompleteOnboardingResult.NotReady
            val survey = priceTableRepository.findPriceSurveyByWeek(selectedWeek)
            survey != null && survey.surveyWeek == selectedWeek && survey.hasSummaryData
        } else {
            priceTableRepository.getImportedPriceSurveys().any { it.hasSummaryData }
        }
        if (!OnboardingCompletionRule.canMarkComplete(syncResult.outcome, hasImportedSummary)) {
            return CompleteOnboardingResult.NotReady
        }

        currentCoroutineContext().ensureActive()
        // A city or another week may have been selected while the local summary was read.
        return if (userPreferencesRepository.completeOnboarding(selectedWeek)) {
            CompleteOnboardingResult.Completed
        } else {
            CompleteOnboardingResult.NotReady
        }
    }

    suspend fun skipSync(): CompleteOnboardingResult {
        val preferences = userPreferencesRepository.getPreferences()
        if (preferences.onboardingCompleted) {
            return CompleteOnboardingResult.AlreadyCompleted
        }

        return CompleteOnboardingResult.Skipped
    }
}
