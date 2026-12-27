package com.anpfuel.app.ui.weekpicker

import com.anpfuel.application.usecase.price.GetShownSurveyWeekUseCase
import com.anpfuel.application.usecase.price.ShownSurveyWeek
import com.anpfuel.application.usecase.readiness.DataReadinessResult
import com.anpfuel.application.usecase.readiness.GetDataReadinessUseCase
import com.anpfuel.domain.state.DataReadinessState
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ActiveSurveyWeekViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val stored = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val shownWeek = mockk<GetShownSurveyWeekUseCase>()
    private val readiness = mockk<GetDataReadinessUseCase>()

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    /** The chip said the dates of the refused week above the prices of the last good one. */
    @Test
    fun theChipHasTheDatesOfThePricesOnTheScreen() = runTest(dispatcher) {
        coEvery { shownWeek() } returns ShownSurveyWeek(stored)
        coEvery { readiness() } returns DataReadinessResult(DataReadinessState.STALE, stored, null, true)

        val viewModel = ActiveSurveyWeekViewModel(shownWeek, readiness)
        viewModel.load()
        advanceUntilIdle()

        assertEquals(ActiveSurveyWeekUiState(stored, isLatest = true, isStale = true, isLoaded = true), viewModel.uiState.value)
    }
}
