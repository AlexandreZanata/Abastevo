package com.anpfuel.domain.repository

import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.valueobject.SurveyWeek

/**
 * Port for local user preferences (UC-003, UC-008, BR-012).
 */
interface UserPreferencesRepository {

    suspend fun getPreferences(): UserPreferences

    suspend fun savePreferences(preferences: UserPreferences)

    /**
     * Finishes the first run without touching other choices. Returns false when
     * [expectedWeek] is given and is no longer the active week. Implementations with
     * durable preferences must override with an atomic conditional update.
     */
    suspend fun completeOnboarding(expectedWeek: SurveyWeek?): Boolean {
        val current = getPreferences()
        if (expectedWeek != null && current.activeSurveyWeek != expectedWeek) return false
        if (!current.onboardingCompleted) savePreferences(current.copy(onboardingCompleted = true))
        return true
    }

    /**
     * Changes only the active week. The first survey is selected while the driver answers
     * other questions, so implementations with durable preferences must override atomically.
     */
    suspend fun selectSurveyWeek(week: SurveyWeek): UserPreferences {
        val updated = getPreferences().copy(activeSurveyWeek = week)
        savePreferences(updated)
        return updated
    }

    /** Closes only the location question; durable implementations must override atomically. */
    suspend fun completeLocationPrompt() =
        savePreferences(getPreferences().copy(locationPromptCompleted = true))

    /** Implementations with durable preferences must override with an atomic conditional update. */
    suspend fun markPublicCityCatalogSynced(expected: UserPreferences, atMillis: Long): Boolean {
        val current = getPreferences()
        if (!current.syncPublicCityCatalog || current.publicCityCatalogGeneration != expected.publicCityCatalogGeneration ||
            current.preferredState != expected.preferredState || current.preferredMunicipality != expected.preferredMunicipality ||
            current.autoSyncOnWifi != expected.autoSyncOnWifi) return false
        savePreferences(current.copy(publicCityCatalogLastSyncedAtMillis = atMillis))
        return true
    }

    suspend fun clearPublicCityCatalogSyncMarker() {
        val current = getPreferences()
        savePreferences(current.copy(publicCityCatalogLastSyncedAtMillis = null, publicCityCatalogGeneration = current.publicCityCatalogGeneration + 1))
    }

}
