package com.anpfuel.app.ui.contributors

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.isDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performScrollToKey
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.typeWithoutKeyboard
import com.anpfuel.domain.contributor.ProfileEdit
import com.anpfuel.domain.contributor.ProfileRead
import com.anpfuel.domain.contributor.ProfileVisibility
import com.anpfuel.domain.contributor.StoredProfile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-CTB profile form content (no ViewModel, no network). */
@RunWith(AndroidJUnit4::class)
class ProfileEditScreenTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private fun render(
        state: ProfileUiState,
        onSave: (ProfileEdit) -> Unit = {},
    ) {
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                ProfileContent(
                    state = state,
                    onSave = onSave,
                    onRetry = {},
                    onNavigateBack = {},
                )
            }
        }
    }

    @Test fun existingProfilePrefillsName() {
        render(
            ProfileUiState(
                loading = false,
                read = ProfileRead(
                    StoredProfile("Ana", emptyList(), ProfileVisibility.PUBLIC, true, false),
                    roles = listOf("Suporte"),
                ),
            ),
        )
        compose.onNodeWithText("Ana").assertIsDisplayed()
        // The roles follow the consent controls and can be below the fold.
        compose.onNode(hasScrollToIndexAction()).performScrollToKey("roles-list")
        compose.onNodeWithText("Suporte").assertIsDisplayed()
    }

    private fun field(tag: String): androidx.compose.ui.test.SemanticsNodeInteraction {
        // The IME changes the viewport. Ask the lazy list to compose the field before locating it.
        val key = when (tag) {
            PROFILE_VISIBILITY_SWITCH_TAG -> "visibility"
            PROFILE_CONSENT_CHECK_TAG -> "consent"
            PROFILE_SAVE_BUTTON_TAG -> "save"
            else -> error("Unregistered profile field")
        }
        // The system IME can still resize the list after Compose becomes idle.
        // Reapply the scroll until the actual control is visible, without retrying the click.
        compose.waitUntil("Visible profile field: $tag", 5_000L) {
            compose.onNode(hasScrollToIndexAction()).performScrollToKey(key)
            compose.onNodeWithTag(tag).isDisplayed()
        }
        return compose.onNodeWithTag(tag).assertIsDisplayed()
    }

    private fun turnOn(tag: String) {
        field(tag).assertIsOff().performClick()
        // A keyboard resize can recycle this lazy item. Read its current semantics.
        field(tag).assertIsOn()
    }

    @Test fun publicWithoutConsentNeverSaves() {
        var saved: ProfileEdit? = null
        render(ProfileUiState(loading = false, read = ProfileRead(null, emptyList())), onSave = { saved = it })
        compose.onNodeWithTag(PROFILE_NAME_FIELD_TAG).typeWithoutKeyboard("Ana")
        turnOn(PROFILE_VISIBILITY_SWITCH_TAG)
        field(PROFILE_CONSENT_CHECK_TAG).assertIsOff()
        field(PROFILE_SAVE_BUTTON_TAG).performClick()
        val error = compose.activity.getString(R.string.profile_consent_error)
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(error))
        compose.onNodeWithText(error).assertIsDisplayed()
        assertNull(saved)
    }

    @Test fun consentedSaveCapturesEdit() {
        var saved: ProfileEdit? = null
        render(ProfileUiState(loading = false, read = ProfileRead(null, emptyList())), onSave = { saved = it })
        compose.onNodeWithTag(PROFILE_NAME_FIELD_TAG).typeWithoutKeyboard("Ana")
        turnOn(PROFILE_VISIBILITY_SWITCH_TAG)
        turnOn(PROFILE_CONSENT_CHECK_TAG)
        field(PROFILE_SAVE_BUTTON_TAG).performClick()
        val edit = saved ?: throw AssertionError("expected save")
        assertEquals("Ana", edit.displayName)
        assertEquals(ProfileVisibility.PUBLIC, edit.visibility)
        assertEquals(true, edit.publicConsent)
    }
}
