package com.anpfuel.app.ui.notifications

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import com.anpfuel.app.R
import com.anpfuel.app.notification.WeeklyAlertAccess
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class WeeklyAlertAccessTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val taps = mutableListOf<WeeklyAlertAccess>()
    private val access = mutableStateOf(WeeklyAlertAccess.REQUEST_PERMISSION)
    private val missing = mutableStateOf(false)
    private var opened: String? = null
    private var settingsOpens = 0
    private fun text(id: Int) = compose.activity.getString(id)

    private fun render(items: List<AppNotification> = emptyList()) {
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, 1.5f)) {
                AnpFuelTheme(dynamicColor = false) {
                    NotificationsContent(
                        state = NotificationsUiState(loading = false, items = items),
                        access = access.value,
                        settingsMissing = missing.value,
                        onAccessClick = { taps.add(access.value) },
                        onNavigateBack = {},
                        onMarkAllRead = {},
                        onOpenSettings = { settingsOpens++ },
                        onSignIn = { error("Local alerts do not require sign-in") },
                        onRefresh = {},
                        onOpenItem = { opened = it.id },
                    )
                }
            }
        }
    }

    @Test fun guestChoosesPermissionAndCanUseSettingsAfterRefusal() {
        render()
        compose.onNodeWithText(text(R.string.weekly_alert_intro)).assertIsDisplayed()
        assertEquals(0, taps.size)
        compose.onNodeWithText(text(R.string.weekly_alert_allow)).performScrollTo().performClick()
        compose.runOnIdle { access.value = WeeklyAlertAccess.APP_SETTINGS }
        compose.onNodeWithText(text(R.string.weekly_alert_allow)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.weekly_alert_settings)).performScrollTo().performClick()
        compose.runOnIdle { access.value = WeeklyAlertAccess.READY }
        compose.onNodeWithText(text(R.string.weekly_alert_ready)).assertExists()
        assertEquals(0, settingsOpens)
        assertEquals(listOf(WeeklyAlertAccess.REQUEST_PERMISSION, WeeklyAlertAccess.APP_SETTINGS), taps)
    }

    @Test fun toolbarKeepsAppSettingsSeparateFromAndroidDeliverySettings() {
        render()
        compose.onNodeWithContentDescription(text(R.string.settings_title)).performClick()
        assertEquals(1, settingsOpens)
        assertEquals(0, taps.size)
    }

    @Test fun aNewNoticeShowsJustNowRatherThanZeroMinutes() {
        access.value = WeeklyAlertAccess.READY
        val week = AppNotificationContent.NewSurveyWeek("2026-11-15", "2026-11-21")
        render(listOf(AppNotification("week", AppNotificationSource.LOCAL, week, System.currentTimeMillis(), read = true)))
        compose.onNodeWithText(text(R.string.notifications_just_now)).assertIsDisplayed()
    }

    @Test fun mutedPriceChannelKeepsLocalNoticesReadable() {
        access.value = WeeklyAlertAccess.CHANNEL_SETTINGS
        val week = AppNotificationContent.NewSurveyWeek("2026-11-15", "2026-11-21")
        render(listOf(AppNotification("a", AppNotificationSource.LOCAL, week, 1L, read = true)))
        compose.onNodeWithText(text(R.string.notifications_new_week_title)).performScrollTo().performClick()
        assertEquals("a", opened)
        compose.onNodeWithText(text(R.string.weekly_alert_settings)).performScrollTo().performClick()
        assertEquals(listOf(WeeklyAlertAccess.CHANNEL_SETTINGS), taps)
        compose.runOnIdle { access.value = WeeklyAlertAccess.READY }
        compose.onNodeWithText(text(R.string.weekly_alert_title)).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.notifications_new_week_title)).assertExists()
    }

    @Test fun unsupportedSettingsShowsManualPathInsteadOfDeadButton() {
        access.value = WeeklyAlertAccess.APP_SETTINGS
        missing.value = true
        render()
        compose.onNodeWithText(text(R.string.weekly_alert_settings_missing)).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText(text(R.string.weekly_alert_settings)).assertDoesNotExist()
        assertEquals(0, taps.size)
    }
}
