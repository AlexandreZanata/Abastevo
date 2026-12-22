package com.anpfuel.app.ui.notifications

import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.weather.WeatherAlertSwitch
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
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-10. */
@OptIn(ExperimentalCoroutinesApi::class)
class WeatherAlertViewModelTest {

    private class MemorySwitch : WeatherAlertSwitch {
        val calls = mutableListOf<Boolean>()
        override fun isOn() = calls.lastOrNull() ?: false
        override fun set(on: Boolean) { calls += on }
    }

    private val dispatcher = StandardTestDispatcher()
    private val switch = MemorySwitch()
    private val preferences = mockk<UserPreferencesRepository>()

    @BeforeEach fun setUp() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun tearDown() { Dispatchers.resetMain() }

    @Test
    fun `stays off until the person turns it on`() = runTest(dispatcher) {
        coEvery { preferences.getPreferences() } returns
            UserPreferences(preferredState = BrazilianState.fromAbbreviation("PR"), preferredMunicipality = "CURITIBA")
        val model = WeatherAlertViewModel(switch, preferences)
        model.refresh()
        advanceUntilIdle()

        assertFalse(model.state.value.on)
        assertTrue(model.state.value.hasCity)
        assertTrue(switch.calls.isEmpty())

        model.set(true)
        assertTrue(model.state.value.on)
        model.set(false)
        assertEquals(listOf(true, false), switch.calls)
    }

    @Test
    fun `says when no city was chosen`() = runTest(dispatcher) {
        coEvery { preferences.getPreferences() } returns UserPreferences()
        val model = WeatherAlertViewModel(switch, preferences)
        model.refresh()
        advanceUntilIdle()

        assertFalse(model.state.value.hasCity)
    }
}
