package com.anpfuel.app.ui.account

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.usecase.privacy.AccountArchive
import com.anpfuel.application.usecase.privacy.ArchiveGateway
import com.anpfuel.application.usecase.privacy.ArchiveState
import com.anpfuel.domain.portable.PortableAuth
import java.io.OutputStream
import java.util.concurrent.atomic.AtomicInteger
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AccountArchiveCardTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun accountChecksBeforeOfferingAnExplicitRequestAndNeverAutoDownloads() {
        verifyArchive(accessibleCheck = false)
    }

    @Test
    fun accessibilityCheckAlsoHidesDisabledArchiveWithoutDownloading() {
        verifyArchive(accessibleCheck = true)
    }

    // B-BR-EXP-12: even an immediate status response replaces the prior card.
    // Off removes all controls and Ready never opens a destination without a user action.
    private fun verifyArchive(accessibleCheck: Boolean) {
        val calls = AtomicInteger()
        val downloads = AtomicInteger()
        val gateway = object : ArchiveGateway {
            override fun check(session: PortableAuth.Session, create: Boolean): ArchiveState =
                when (val step = calls.getAndIncrement()) {
                    0 -> ArchiveState.Available.also { kotlin.check(!create) }
                    1 -> ArchiveState.Pending.also { kotlin.check(create) }
                    2 -> ArchiveState.Ready("id", 2, "digest").also { kotlin.check(!create) }
                    3 -> ArchiveState.Off.also { kotlin.check(!create) }
                    else -> error("Unexpected operation $step")
                }

            override fun download(
                session: PortableAuth.Session,
                file: ArchiveState.Ready,
                open: () -> OutputStream,
                current: () -> Boolean,
            ): ArchiveState {
                downloads.incrementAndGet()
                error("Unexpected download")
            }
        }
        val archive = AccountArchive(gateway) {
            PortableAuth.Session("family", "synthetic", "test-access", "test-refresh", 1000, 2000)
        }
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) {
                // The real account page hosts the card in a scrolling column inside the safe area.
                Column(Modifier.fillMaxSize().safeDrawingPadding().verticalScroll(rememberScrollState())) {
                    AccountArchiveCard("synthetic", archive)
                }
            }
        }

        fun label(res: Int) = compose.activity.getString(res)
        fun item(res: Int) = compose.onNodeWithText(label(res))
        fun expectStep(number: Int, status: Int) {
            compose.waitUntil("Gateway step $number", 10_000) { calls.get() >= number }
            val text = label(status)
            compose.waitUntil("Archive state after step $number", 10_000) {
                compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty()
            }
            item(status).performScrollTo().assertIsDisplayed()
            assertEquals(number, calls.get())
            assertEquals(0, downloads.get())
        }
        fun button(res: Int): SemanticsNodeInteraction {
            // Ready inserts Save above Check. Resolve the target again after scrolling settles.
            item(res).performScrollTo()
            compose.waitForIdle()
            return item(res).assertIsDisplayed().assertIsEnabled()
        }

        expectStep(1, R.string.account_archive_hint)
        button(R.string.account_archive_request).performClick()
        expectStep(2, R.string.account_archive_pending)
        item(R.string.account_archive_request).assertDoesNotExist()
        item(R.string.account_archive_save).assertDoesNotExist()
        button(R.string.account_archive_check).performClick()
        expectStep(3, R.string.account_archive_ready)
        button(R.string.account_archive_save)
        val check = button(R.string.account_archive_check)
        if (accessibleCheck) {
            check.performSemanticsAction(SemanticsActions.OnClick) { action -> assertTrue(action()) }
        } else {
            check.performClick()
        }
        val title = label(R.string.account_archive_title)
        // Distinguish an undelivered action from a stale card within the same ten seconds.
        val started = android.os.SystemClock.elapsedRealtime()
        compose.waitUntil("Gateway step 4 after Ready", 10_000) { calls.get() >= 4 }
        assertEquals(4, calls.get())
        val remaining = 10_000L - (android.os.SystemClock.elapsedRealtime() - started)
        assertTrue("The fourth check exceeded the budget", remaining > 0)
        compose.waitUntil("Off hides the card after step 4", remaining) {
            compose.onAllNodesWithText(title).fetchSemanticsNodes().isEmpty()
        }
        item(R.string.account_archive_title).assertDoesNotExist()
        assertEquals(0, downloads.get())
        assertEquals(4, calls.get())
    }
}
