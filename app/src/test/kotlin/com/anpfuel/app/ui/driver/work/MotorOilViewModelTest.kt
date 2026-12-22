package com.anpfuel.app.ui.driver.work

import com.anpfuel.domain.motoroil.MotorOilBrand
import com.anpfuel.domain.motoroil.MotorOilReport
import com.anpfuel.domain.motoroil.MotorOilYear
import com.anpfuel.domain.vehicleeconomy.DatedReference
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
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

/** B-BR-ROAD-11 screen behavior. */
@OptIn(ExperimentalCoroutinesApi::class)
class MotorOilViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val source = mockk<ReferenceSource<MotorOilReport>>()
    private val report = MotorOilReport(listOf(MotorOilYear(2025, 10, 1)), listOf(MotorOilBrand("Alfa", null, 10, 1, 2025)), emptyList())

    @BeforeEach fun setUp() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun tearDown() { Dispatchers.resetMain() }

    @Test
    fun `shows the newest copy it can get`() = runTest(dispatcher) {
        coEvery { source.local() } returns DatedReference(report, 1L)
        coEvery { source.refresh() } returnsMany listOf(null, DatedReference(report, 2L))
        val model = MotorOilViewModel(source)
        model.load()
        advanceUntilIdle()
        assertEquals(1L, model.state.value.report?.checkedAtMillis)

        model.load()
        advanceUntilIdle()
        assertEquals(2L, model.state.value.report?.checkedAtMillis)
    }

    @Test
    fun `a first read without internet can be retried`() = runTest(dispatcher) {
        coEvery { source.local() } returns null
        coEvery { source.refresh() } returnsMany listOf(null, DatedReference(report, 2L))
        val model = MotorOilViewModel(source)
        model.load()
        advanceUntilIdle()
        assertEquals(MotorOilUiState(loading = false, report = null), model.state.value)

        model.load()
        advanceUntilIdle()
        assertEquals(report, model.state.value.report?.value)
    }
}
