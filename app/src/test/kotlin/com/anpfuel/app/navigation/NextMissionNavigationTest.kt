package com.anpfuel.app.navigation

import androidx.navigation.NavHostController
import androidx.navigation.NavOptionsBuilder
import io.mockk.mockk
import io.mockk.verifySequence
import org.junit.jupiter.api.Test

/** B-BR-COIN-22. */
class NextMissionNavigationTest {
    @Test
    fun `after a price the missions map has Comunidade as its parent`() {
        val controller = mockk<NavHostController>(relaxUnitFun = true)

        controller.openNextMission("station")

        verifySequence {
            controller.navigate(Routes.COMMUNITY, any<NavOptionsBuilder.() -> Unit>())
            controller.navigate(Routes.missionsMap("station"))
        }
    }
}
