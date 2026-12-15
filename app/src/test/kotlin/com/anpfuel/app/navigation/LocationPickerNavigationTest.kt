package com.anpfuel.app.navigation

import androidx.navigation.NavHostController
import androidx.navigation.NavOptionsBuilder
import io.mockk.mockk
import io.mockk.verifySequence
import org.junit.jupiter.api.Test

class LocationPickerNavigationTest {
    @Test
    fun `manual location after onboarding always has Home as its parent`() {
        val controller = mockk<NavHostController>(relaxUnitFun = true)

        controller.openFirstCityPicker()

        verifySequence {
            controller.navigate(Routes.HOME, any<NavOptionsBuilder.() -> Unit>())
            controller.navigate(Routes.LOCATION, any<NavOptionsBuilder.() -> Unit>())
        }
    }
}
