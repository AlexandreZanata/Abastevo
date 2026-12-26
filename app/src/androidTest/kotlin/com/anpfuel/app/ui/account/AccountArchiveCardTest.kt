package com.anpfuel.app.ui.account

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.activity.ComponentActivity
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
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AccountArchiveCardTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun accountChecksBeforeOfferingAnExplicitRequestAndNeverAutoDownloads() {
        val calls = AtomicInteger()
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
            ): ArchiveState = error("Unexpected download")
        }
        val archive = AccountArchive(gateway) {
            PortableAuth.Session("family", "synthetic", "test-access", "test-refresh", 1000, 2000)
        }
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) { AccountArchiveCard("synthetic", archive) }
        }
        fun item(res: Int) = compose.onNodeWithText(compose.activity.getString(res))
        fun await(res: Int) {
            compose.waitUntil(10_000) { runCatching { item(res).assertIsDisplayed() }.isSuccess }
        }
        await(R.string.account_archive_request)
        item(R.string.account_archive_request).performClick()
        await(R.string.account_archive_pending)
        item(R.string.account_archive_request).assertDoesNotExist()
        item(R.string.account_archive_check).performClick()
        await(R.string.account_archive_save)
        item(R.string.account_archive_check).performClick()
        compose.waitUntil(10_000) { runCatching { item(R.string.account_archive_title).assertDoesNotExist() }.isSuccess }
        assertEquals(4, calls.get())
    }
}
