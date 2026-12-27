package com.anpfuel.domain.rule

import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.AppStartDestination
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.time.Instant

class AppStartDestinationRuleTest {

    private val activeWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val otherWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")

    @Test
    fun routesToOnboardingWhenNotCompleted() {
        val destination = AppStartDestinationRule.resolve(
            onboardingCompleted = false,
            activeSurveyWeek = activeWeek,
            importedSurveys = listOf(importedSurvey(activeWeek)),
            autoDownloadLatestWeek = true,
        )

        assertEquals(AppStartDestination.ONBOARDING, destination)
    }

    @Test
    fun routesToHomeWhenAutoDownloadLatestWeekEnabled() {
        val destination = AppStartDestinationRule.resolve(
            onboardingCompleted = true,
            activeSurveyWeek = null,
            importedSurveys = emptyList(),
            autoDownloadLatestWeek = true,
        )

        assertEquals(AppStartDestination.HOME, destination)
    }

    @Test
    fun routesToWeekPickerWhenActiveSurveyWeekMissingAndAutoDownloadDisabled() {
        val destination = AppStartDestinationRule.resolve(
            onboardingCompleted = true,
            activeSurveyWeek = null,
            importedSurveys = listOf(importedSurvey(otherWeek)),
            autoDownloadLatestWeek = false,
        )

        assertEquals(AppStartDestination.WEEK_PICKER, destination)
    }

    @Test
    fun routesToWeekPickerWhenActiveSurveyWeekNotImportedLocallyAndAutoDownloadDisabled() {
        val destination = AppStartDestinationRule.resolve(
            onboardingCompleted = true,
            activeSurveyWeek = activeWeek,
            importedSurveys = listOf(importedSurvey(otherWeek)),
            autoDownloadLatestWeek = false,
        )

        assertEquals(AppStartDestination.WEEK_PICKER, destination)
    }

    @Test
    fun routesToHomeWhenActiveSurveyWeekImportedLocallyAndAutoDownloadDisabled() {
        val destination = AppStartDestinationRule.resolve(
            onboardingCompleted = true,
            activeSurveyWeek = activeWeek,
            importedSurveys = listOf(importedSurvey(activeWeek)),
            autoDownloadLatestWeek = false,
        )

        assertEquals(AppStartDestination.HOME, destination)
    }

    @Test
    fun aChosenWeekWithOnlyItsStationsOpensHomeBesideTheLastAverages() {
        val onlyStations = PriceSurvey.create(surveyWeek = activeWeek)
        onlyStations.markStationImported(Instant.parse("2026-06-13T12:00:00Z"))
        fun destination(vararg surveys: PriceSurvey) = AppStartDestinationRule.resolve(
            onboardingCompleted = true,
            activeSurveyWeek = activeWeek,
            importedSurveys = surveys.toList(),
            autoDownloadLatestWeek = false,
        )

        assertEquals(AppStartDestination.HOME, destination(onlyStations, importedSurvey(otherWeek)))
        // Home has nothing to show without the averages of some week.
        assertEquals(AppStartDestination.WEEK_PICKER, destination(onlyStations))
        // Old station prices are removed, and the week stays without any file.
        assertEquals(AppStartDestination.WEEK_PICKER, destination(PriceSurvey.create(activeWeek), importedSurvey(otherWeek)))
    }

    private fun importedSurvey(surveyWeek: SurveyWeek): PriceSurvey {
        val survey = PriceSurvey.create(surveyWeek = surveyWeek)
        survey.markSummaryImported(Instant.parse("2026-06-13T12:00:00Z"))
        return survey
    }
}
