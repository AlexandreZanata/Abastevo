package com.anpfuel.app.ui.account

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AssistantConnectionsCardTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private fun show(hasKey: Boolean, open: (String) -> Unit) {
        val browser = object : UriHandler {
            override fun openUri(uri: String) = open(uri)
        }
        compose.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(
                LocalUriHandler provides browser,
                LocalDensity provides Density(density.density, 2f),
            ) {
                AnpFuelTheme(darkTheme = true, dynamicColor = false) {
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        AssistantConnectionsCard(hasLocalKey = hasKey)
                    }
                }
            }
        }
    }

    @Test fun keyInstructionsUseActualLabelsAndOnlyTapsOpenTheBrowser() {
        val opened = mutableListOf<String>()
        show(hasKey = true) { opened += it }
        compose.runOnIdle { assertTrue(opened.isEmpty()) }
        val hint = compose.onNodeWithTag("assistants-key-hint").performScrollTo().assertIsDisplayed()
        for (label in listOf(R.string.nav_profile, R.string.profile_action_manage_account,
            R.string.profile_backup_title, R.string.profile_backup_show)) {
            hint.assertTextContains(compose.activity.getString(label), substring = true)
        }
        compose.onNodeWithTag("assistants-guide").performScrollTo().assertIsDisplayed().performClick()
        compose.onNodeWithTag("assistants-manage").performScrollTo().assertIsDisplayed().performClick()
        compose.runOnIdle {
            assertEquals(listOf("https://abastevo.com.br/ia/", "https://www.abastevo.com.br/conectar/"), opened)
        }
    }

    @Test fun accountWithoutSavedKeyCanReadTheGuideAndRetryARestrictedBrowser() {
        var attempts = 0
        show(hasKey = false) {
            attempts++
            if (attempts == 1) throw SecurityException("hidden")
        }
        compose.onNodeWithTag("assistants-key-hint").performScrollTo()
            .assertTextContains(compose.activity.getString(R.string.account_assistants_key_missing))
        compose.onNodeWithTag("assistants-guide").performScrollTo().performClick()
        compose.onNodeWithTag("assistants-error").performScrollTo().assertIsDisplayed()
            .assertTextContains("https://abastevo.com.br/ia/", substring = true)
        compose.onNodeWithTag("assistants-guide").performScrollTo().performClick()
        compose.onNodeWithTag("assistants-error").assertDoesNotExist()
        compose.runOnIdle { assertEquals(2, attempts) }
    }
}
