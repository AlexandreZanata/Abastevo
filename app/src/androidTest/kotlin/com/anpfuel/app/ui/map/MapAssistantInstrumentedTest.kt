package com.anpfuel.app.ui.map

import android.content.Intent
import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** No installed provider, clipboard access, GPS, or requests to a backend. */
@RunWith(AndroidJUnit4::class)
class MapAssistantInstrumentedTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun explicitNamedTargetsOnlyReceiveReviewedPlainTextAndOtherOpensChooser() {
        val packages = mapOf(
            AssistantTarget.CHATGPT to "com.openai.chatgpt",
            AssistantTarget.GEMINI to "com.google.android.apps.bard",
            AssistantTarget.CLAUDE to "com.anthropic.claude",
        )
        for ((target, packageName) in packages) {
            val intent = target.intent("sample")
            assertEquals(Intent.ACTION_SEND, intent.action)
            assertEquals("text/plain", intent.type)
            assertEquals(packageName, intent.getPackage())
            assertEquals("sample", intent.getStringExtra(Intent.EXTRA_TEXT))
            assertEquals(setOf(Intent.EXTRA_TEXT), intent.extras!!.keySet())
            assertNull(intent.data)
        }
        assertEquals(Intent.ACTION_CHOOSER, AssistantTarget.OTHER.intent("sample").action)
    }

    @Test
    fun missingAppConsumesConsentAndExplicitCopyThenLocalLookupRequiresAPinTap() {
        val pin = MapOverlayMarker(
            "local", 0.0, 0.0, "Posto Aurora", locationQuality = MapStationLocationQuality.REVIEWED,
        )
        val city = "Cidade Exemplo"
        val map = MapDiscoveryUi(municipalityName = city, selectableByUuid = mapOf(pin.uuid to pin))
        val transfers = mutableListOf<Pair<AssistantTarget, String>>()
        val copies = mutableListOf<String>()
        val selections = mutableListOf<MapOverlayMarker>()
        val citySearches = mutableListOf<String>()
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                MapAssistantSheet(
                    ui = map,
                    onShare = { app, message -> transfers.add(app to message); false },
                    onCopy = { copies.add(it) },
                    onSelect = { selections.add(it) },
                    onSearchCity = { citySearches.add(it) },
                    onDismiss = {},
                )
            }
        }
        fun tap(tag: String) = compose.onNodeWithTag(tag).performScrollTo().performClick()
        fun preview() = compose.onNodeWithTag("assistant-preview").fetchSemanticsNode()
            .config[SemanticsProperties.Text].single().text

        compose.onNodeWithTag("assistant-send").assertIsNotEnabled()
        compose.onNodeWithTag("assistant-city").assertIsOff()
        val anonymous = preview()
        assertFalse(anonymous.contains(city))
        tap("assistant-city")
        tap("assistant-CHATGPT")
        val reviewed = preview()
        assertTrue(reviewed.contains(city))
        assertFalse(reviewed.contains(pin.title))
        assertFalse(reviewed.contains("0.0"))
        assertTrue(transfers.isEmpty())
        compose.onNodeWithTag("assistant-send").assertIsEnabled()
        tap("assistant-send")
        compose.onNodeWithTag("assistant-city").assertIsOff()
        assertEquals(anonymous, preview())
        assertEquals(listOf(AssistantTarget.CHATGPT to reviewed), transfers)
        assertTrue(copies.isEmpty())
        tap("assistant-copy")
        fun enterAndSearch(text: String) {
            val input = compose.onNodeWithTag("assistant-reply")
            input.performScrollTo().performTextReplacement(text)
            assertEquals(text, input.fetchSemanticsNode().config[SemanticsProperties.EditableText].text)
            // Request the field change first and synchronize with the UI before
            // tapping the moving sheet. Check both feedback states independently.
            compose.waitForIdle()
            compose.onNodeWithTag("assistant-lookup").performScrollTo().assertIsDisplayed().assertIsEnabled().performClick()
        }
        enterAndSearch("geo:0,0")
        assertEquals(listOf(anonymous), copies)
        val rejected = compose.onNodeWithText(compose.activity.getString(R.string.map_assistant_invalid))
        rejected.assertExists()
        compose.onNodeWithTag("assistant-match-0").assertDoesNotExist()
        enterAndSearch("ABAST: Posto\nAurora")
        rejected.assertExists()
        compose.onNodeWithTag("assistant-search-city").assertDoesNotExist()
        enterAndSearch("ABAST: Posto Distante")
        compose.runOnIdle { assertTrue(citySearches.isEmpty()) }
        tap("assistant-search-city")
        compose.runOnIdle { assertEquals(listOf("Posto Distante"), citySearches) }
        enterAndSearch("ABAST: Posto Aurora.\n")
        rejected.assertDoesNotExist()
        compose.onNodeWithTag("assistant-match-0").assertExists()
        assertTrue(selections.isEmpty())
        tap("assistant-match-0")
        compose.runOnIdle {
            assertEquals(listOf(pin), selections)
            assertEquals(1, transfers.size)
            assertEquals(1, copies.size)
        }
    }
}
