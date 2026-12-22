package com.anpfuel.app.startup

import android.Manifest
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.rule.GrantPermissionRule
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.app.support.InstrumentedAppDataSeeder
import com.anpfuel.data.local.preferences.TermsAcceptancePrefsStore
import com.anpfuel.domain.legal.PublishedLegalDocuments
import com.anpfuel.domain.legal.TermsAcceptanceRule
import kotlinx.coroutines.runBlocking
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The real app process, its database and its navigation on a phone without network.
 * The device test workflow runs it before a change reaches the store.
 */
@RunWith(AndroidJUnit4::class)
class AppJourneyDeviceTest {
    /** The contribution asks for the location; the system dialog would cover the app. */
    @get:Rule(order = 0)
    val location: GrantPermissionRule =
        GrantPermissionRule.grant(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)

    @get:Rule(order = 1)
    val compose = createEmptyComposeRule()

    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    @Test
    fun theFirstStartAsksForTheTermsAndThenIntroducesTheApp() {
        ActivityScenario.launch(MainActivity::class.java).use {
            see(hasTestTag("terms-accept"))
            compose.onNodeWithTag("terms-accept").assertIsNotEnabled()
            compose.onNodeWithTag("terms-check").performClick()
            compose.onNodeWithTag("terms-accept").performClick()
            see(hasText(text(R.string.onboarding_take_tour)))
        }
    }

    @Test
    fun aReturningDriverReachesHomeAStationAndTheContributionWithoutNetwork() {
        val terms = TermsAcceptanceRule.accept(PublishedLegalDocuments.CURRENT, ticked = true, nowMillis = System.currentTimeMillis())
        check(TermsAcceptancePrefsStore(context).save(terms)) { "terms acceptance could not be seeded" }
        runBlocking { InstrumentedAppDataSeeder.seedReturningUserWithStation(context, STATION) }

        ActivityScenario.launch(MainActivity::class.java).use { app ->
            val back = { app.onActivity { it.onBackPressedDispatcher.onBackPressed() } }
            open(text(R.string.nav_stations))
            open(STATION)
            see(hasText("RUA MODELO", substring = true, ignoreCase = true))
            back()
            see(hasText(STATION, ignoreCase = true))
            back()
            open(text(R.string.home_hero_contribute))
            see(hasTestTag("station-query"))
        }
    }

    private fun text(id: Int) = context.getString(id)

    private fun open(label: String) {
        val button = hasText(label, ignoreCase = true) and hasClickAction()
        see(button)
        compose.onAllNodes(button).onFirst().performScrollTo().performClick()
    }

    /** A cold process on a slow virtual phone needs seconds; the wait ends as soon as the node is there. */
    private fun see(node: SemanticsMatcher) = compose.waitUntil("${node.description} is shown", 60_000) {
        compose.onAllNodes(node).fetchSemanticsNodes(atLeastOneRootRequired = false).isNotEmpty()
    }

    private companion object {
        const val STATION = "POSTO MODELO"
    }
}
