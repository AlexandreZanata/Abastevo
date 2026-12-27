package com.anpfuel.app.ui.settings

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class MapEngineCreditsTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test fun creditsExposePackagedNoticeAndSourceOfflineAtDoubleFontSize() {
        val activity = compose.activity
        val notice = activity.assets.open("licenses/CoMaps-NOTICE.txt").bufferedReader().use { it.readText() }
        assertTrue(notice.contains("CoMaps Contributors"))
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, 2f)) {
                AnpFuelTheme(darkTheme = true) { MapEngineCreditsRow() }
            }
        }
        compose.onNodeWithTag("map-engine-credits").assertIsDisplayed().performClick()
        compose.onNodeWithText(activity.getString(R.string.map_attribution)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(MAP_ENGINE_SOURCE).performScrollTo().assertIsDisplayed()
        compose.waitUntil(10_000) {
            runCatching { compose.onNodeWithText(notice).fetchSemanticsNode() }.isSuccess
        }
        compose.onNodeWithText(notice).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(activity.getString(R.string.action_dismiss)).assertIsDisplayed().performClick()
        compose.onNodeWithTag("map-engine-notice").assertDoesNotExist()
    }
}
