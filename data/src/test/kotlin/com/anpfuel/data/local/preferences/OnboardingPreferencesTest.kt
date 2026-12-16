package com.anpfuel.data.local.preferences

import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.Preferences
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingResult
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.data.repository.UserPreferencesRepositoryImpl
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.mockk
import java.io.File
import java.time.Instant
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class OnboardingPreferencesTest {
    @TempDir lateinit var directory: File
    private val selected = SurveyWeek.fromIsoDates("2026-11-15", "2026-11-21")
    private val initial = UserPreferences(activeSurveyWeek = selected, autoDownloadLatestWeek = false)
    private val cached = SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)

    @Test
    fun aNewWeekSelectedAtCommitRejectsTheOldCompletion() = runTest {
        val other = SurveyWeek.fromIsoDates("2026-11-22", "2026-11-28")
        val replacement = initial.copy(activeSurveyWeek = other)
        val (store, complete) = raceWith { it.write(replacement) }

        assertEquals(CompleteOnboardingResult.NotReady, complete.completeAfterSync(cached, selected))
        assertEquals(replacement, store.read())
    }

    @Test
    fun clearingTheWeekAtCommitCannotResurrectIt() = runTest {
        val cleared = initial.copy(activeSurveyWeek = null)
        val (store, complete) = raceWith { it.write(cleared) }

        assertEquals(CompleteOnboardingResult.NotReady, complete.completeAfterSync(cached, selected))
        assertEquals(cleared, store.read())
    }

    @Test
    fun aConcurrentManualChoiceSurvivesBothFirstRunAndPickerConfirmation() = runTest {
        for (expectedWeek in listOf(null, selected)) {
            val choice = initial.copy(
                preferredState = BrazilianState.MATO_GROSSO,
                preferredMunicipality = "Sorriso",
                localeTag = "pt-BR",
                locationPromptCompleted = true,
                syncPublicCityCatalog = true,
                autoSyncOnWifi = false,
            )
            val (store, complete) = raceWith(file = "city-$expectedWeek") {
                it.write(choice)
                it.markPublicCityCatalogSynced(it.read(), atMillis = 2000L)
            }

            assertEquals(CompleteOnboardingResult.Completed, complete.completeAfterSync(cached, expectedWeek))
            assertEquals(
                choice.copy(
                    onboardingCompleted = true,
                    publicCityCatalogGeneration = 1,
                    publicCityCatalogLastSyncedAtMillis = 2000L,
                ),
                store.read(),
            )
        }
    }

    /** The first survey downloads while the driver answers, so both writes may meet in either order. */
    @Test
    fun theWeekAndTheLocationAnswerNeverUndoEachOtherOrTheFinishedFirstRun() = runTest {
        val older = SurveyWeek.fromIsoDates("2026-11-01", "2026-11-07")
        val finished = initial.copy(activeSurveyWeek = older, onboardingCompleted = true)
        val (afterFinish, answering) = repositoryRacing("answer") { it.write(finished) }
        answering.completeLocationPrompt()
        assertEquals(finished.copy(locationPromptCompleted = true), afterFinish.read())

        val answered = initial.copy(locationPromptCompleted = true)
        val (afterAnswer, selecting) = repositoryRacing("select") { it.write(answered) }
        assertEquals(answered.copy(activeSurveyWeek = older), selecting.selectSurveyWeek(older))
        assertEquals(answered.copy(activeSurveyWeek = older), afterAnswer.read())
    }

    /** Insert another writer after all read snapshots but before the actual DataStore transaction. */
    private suspend fun TestScope.raceWith(
        file: String = "week",
        beforeCommit: suspend (UserPreferencesDataStore) -> Unit,
    ): Pair<UserPreferencesDataStore, CompleteOnboardingUseCase> {
        val (store, repository) = repositoryRacing(file, beforeCommit)
        val summary = PriceSurvey.create(selected).apply { markSummaryImported(Instant.EPOCH) }
        val tables = mockk<PriceTableRepository>()
        coEvery { tables.getImportedPriceSurveys() } returns listOf(summary)
        coEvery { tables.findPriceSurveyByWeek(selected) } returns summary
        return store to CompleteOnboardingUseCase(repository, tables)
    }

    private suspend fun TestScope.repositoryRacing(
        file: String,
        beforeCommit: suspend (UserPreferencesDataStore) -> Unit,
    ): Pair<UserPreferencesDataStore, UserPreferencesRepositoryImpl> {
        val dataStore = PreferenceDataStoreFactory.create(scope = backgroundScope) {
            File(directory, "$file.preferences_pb")
        }
        val store = UserPreferencesDataStore(dataStore)
        store.write(initial)
        val interleaved = object : DataStore<Preferences> by dataStore {
            override suspend fun updateData(transform: suspend (t: Preferences) -> Preferences): Preferences {
                beforeCommit(store)
                return dataStore.updateData(transform)
            }
        }
        return store to UserPreferencesRepositoryImpl(UserPreferencesDataStore(interleaved))
    }
}
