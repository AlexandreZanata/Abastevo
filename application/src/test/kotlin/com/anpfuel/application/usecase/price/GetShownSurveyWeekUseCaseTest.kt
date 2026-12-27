package com.anpfuel.application.usecase.price

import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.NewerSurveyWeek
import com.anpfuel.domain.state.SyncJobState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.Instant

/** B-BR-APP-SURVEY-05: the dates on the screen are the ones of the prices on the screen. */
class GetShownSurveyWeekUseCaseTest {

    private val stored = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val chosen = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
    private val preferences = mockk<UserPreferencesRepository>()
    private val tables = mockk<PriceTableRepository>()
    private val sync = mockk<SyncJobRepository>()
    private val useCase = GetShownSurveyWeekUseCase(preferences, tables, sync)

    init {
        coEvery { preferences.getPreferences() } returns UserPreferences(activeSurveyWeek = chosen)
        coEvery { tables.getImportedPriceSurveys() } returns
            listOf(PriceSurvey.restore(DomainId.forSurveyWeek(stored), stored, Instant.EPOCH, null))
        coEvery { tables.getDownloadedPriceTables() } returns emptyList()
        coEvery { sync.getCurrentState() } returns SyncJobState.IDLE
    }

    @Test
    fun aChosenWeekThatIsNotStoredLeavesTheLastGoodOne() = runTest {
        assertEquals(
            ShownSurveyWeek(stored, mapWeek = stored, newer = NewerSurveyWeek(chosen, NewerSurveyWeek.Reason.UNREADABLE)),
            useCase(),
        )
    }

    @Test
    fun nothingFailedWhileTheFileIsOnItsWay() = runTest {
        coEvery { sync.getCurrentState() } returns SyncJobState.IMPORTING

        assertEquals(stored, useCase().week)
        assertNull(useCase().newer)
    }

    @Test
    fun theChosenWeekShowsBeforeTheFirstOneIsStored() = runTest {
        coEvery { tables.getImportedPriceSurveys() } returns emptyList()

        assertEquals(ShownSurveyWeek(chosen), useCase())
    }
}
