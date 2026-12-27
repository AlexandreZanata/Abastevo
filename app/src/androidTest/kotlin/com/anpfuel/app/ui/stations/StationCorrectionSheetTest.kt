package com.anpfuel.app.ui.stations

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import kotlinx.coroutines.CompletableDeferred
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** "Suggest a correction": one choice, one value, one send at a time. */
@RunWith(AndroidJUnit4::class)
class StationCorrectionSheetTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private data class Sent(val key: String, val field: String, val value: String)

    private val sent = mutableListOf<Sent>()
    private var answer = CompletableDeferred(CorrectionSubmission.Sent)
    private var dismissed = 0

    private fun render(municipality: String? = "5107925") {
        val station = ServerStation.create(
            stationId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
            displayName = "Posto Exemplo",
            locationQuality = StationLocationQuality.UNKNOWN,
            latitude = null,
            longitude = null,
            cnpjNormalized = null,
            municipalityCode = municipality,
            state = "MT",
            currentRevisionId = null,
        )
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) {
                StationCorrectionSheet(station, onDismiss = { dismissed++ }, onSignIn = {}) { _, key, field, value ->
                    sent += Sent(key, field, value.toString())
                    answer.await()
                }
            }
        }
    }

    private fun text(id: Int): String = compose.activity.getString(id)
    private fun option(id: Int) = compose.onNodeWithText(text(id))
    private fun send() = compose.onNodeWithTag("correction-send")
    private fun type(value: String) = compose.onNodeWithTag("correction-value").performScrollTo().performTextInput(value)

    @Test fun aNameIsSentOnlyOnceItIsTyped() {
        render()
        send().assertIsNotEnabled()
        type("  Posto Via Brasil  ")
        send().assertIsEnabled().performClick()
        compose.onNodeWithText(text(R.string.station_correction_sent)).assertExists()
        assertEquals("display_name", sent.single().field)
        assertEquals("""{"value":"Posto Via Brasil"}""", sent.single().value)
    }

    @Test fun moreThanTheLimitCannotBeSent() {
        render()
        type("x".repeat(161))
        send().assertIsNotEnabled()
        compose.onNodeWithText("161/160", useUnmergedTree = true).assertExists()
    }

    @Test fun changingTheChoiceClearsTheValueAndStartsANewSubmission() {
        answer = CompletableDeferred(CorrectionSubmission.Failed)
        render()
        type("Posto Via Brasil")
        send().performClick()
        option(R.string.station_correction_address).performScrollTo().performClick()
        send().assertIsNotEnabled()
        type("Avenida Brasil, 2125")
        send().performClick()
        assertEquals(listOf("display_name", "address"), sent.map { it.field })
        assertNotEquals(sent[0].key, sent[1].key)
    }

    @Test fun aRetryOfTheSameSuggestionKeepsItsIdentifier() {
        answer = CompletableDeferred(CorrectionSubmission.Failed)
        render()
        type("Posto Via Brasil")
        send().performClick()
        compose.onNodeWithText(text(R.string.station_correction_failed)).assertExists()
        send().performClick()
        assertEquals(sent[0].key, sent[1].key)
    }

    @Test fun aClosureHasNoTextFieldAndAsksForConfirmation() {
        render()
        option(R.string.station_correction_closed).performScrollTo().performClick()
        compose.onNodeWithTag("correction-value").assertDoesNotExist()
        send().assertIsNotEnabled()
        compose.onNodeWithTag("correction-closed-confirm").performScrollTo().performClick()
        send().assertIsEnabled().performClick()
        assertEquals("""{"status":"permanently_closed"}""", sent.single().value)
    }

    @Test fun nothingElseCanBeSentOrClosedWhileSending() {
        answer = CompletableDeferred()
        render()
        type("Posto Via Brasil")
        send().performClick()
        send().assertIsNotEnabled()
        compose.onNodeWithContentDescription(text(R.string.feed_close)).assertIsNotEnabled()
        assertEquals(1, sent.size)
        answer.complete(CorrectionSubmission.Sent)
        compose.onNodeWithText(text(R.string.station_correction_sent)).assertExists()
    }

    @Test fun theCloseButtonDismisses() {
        render()
        compose.onNodeWithContentDescription(text(R.string.feed_close)).performClick()
        compose.waitForIdle()
        assertEquals(1, dismissed)
    }

    @Test fun anAddressNeedsAStationWithACity() {
        render(municipality = null)
        option(R.string.station_correction_address).assertDoesNotExist()
    }
}
