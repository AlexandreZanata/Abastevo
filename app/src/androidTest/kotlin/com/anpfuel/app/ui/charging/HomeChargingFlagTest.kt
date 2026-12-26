package com.anpfuel.app.ui.charging

import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.energy.EnergyDistributor
import com.anpfuel.domain.energy.EnergyFlag
import com.anpfuel.domain.energy.HomeEnergyChoice
import com.anpfuel.domain.energy.HomeEnergyReference
import com.anpfuel.domain.vehicleeconomy.DatedReference
import java.time.YearMonth
import java.util.Locale
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-ROAD-10: the flag of a past month is shown with a warning. */
@RunWith(AndroidJUnit4::class)
class HomeChargingFlagTest {

    @get:Rule
    val compose = createComposeRule()

    private val warning = InstrumentationRegistry.getInstrumentation().targetContext.getString(R.string.home_charging_old_flag)

    @Test
    fun theFlagOfAPastMonthSaysSo() {
        show(YearMonth.now().minusMonths(2))
        compose.onNodeWithText(warning).performScrollTo().assertExists()
    }

    @Test
    fun theFlagOfThisMonthSaysNothing() {
        show(YearMonth.now())
        compose.onNodeWithText(warning).assertDoesNotExist()
    }

    private fun show(month: YearMonth) {
        val distributor = EnergyDistributor("one", "Energia", null, 8_906, null, null, null)
        val state = HomeChargingUiState(
            loading = false,
            vehicleName = "EV",
            batteryWh = 38_000,
            reference = DatedReference(HomeEnergyReference(EnergyFlag("Amarela", month.toString(), 189), listOf(distributor)), 0L),
            choice = HomeEnergyChoice(distributor.id, null),
        )
        compose.setContent { AnpFuelTheme { HomeChargingContent(state, Locale.US, {}, {}, {}) } }
    }
}
