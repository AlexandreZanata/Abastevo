package com.anpfuel.app.notification

import android.content.Context
import android.content.SharedPreferences
import android.provider.Settings
import com.anpfuel.app.notification.WeeklyAlertAccess.APP_SETTINGS
import com.anpfuel.app.notification.WeeklyAlertAccess.CHANNEL_SETTINGS
import com.anpfuel.app.notification.WeeklyAlertAccess.READY
import com.anpfuel.app.notification.WeeklyAlertAccess.REQUEST_PERMISSION
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class NotificationPermissionHandlerTest {
    @Test
    fun android13OffersOneRuntimeRequestEvenWhenTheAppSwitchIsOffByDefault() {
        assertEquals(REQUEST_PERMISSION, access(permission = false, appEnabled = false))
        assertEquals(APP_SETTINGS, access(permission = false, requested = true, appEnabled = false))
        assertEquals(READY, access(requested = true))
    }

    @Test
    fun olderAndroidNeverRequestsRuntimePermissionAndStillRespectsSystemSettings() {
        assertEquals(READY, access(sdk = 26, permission = false))
        assertEquals(APP_SETTINGS, access(sdk = 32, permission = false, appEnabled = false))
        assertEquals(CHANNEL_SETTINGS, access(sdk = 26, permission = false, channelBlocked = true))
    }

    @Test
    fun aMutedAppOrGroupTakesPrecedenceOverTheIndividualPriceChannel() {
        assertEquals(APP_SETTINGS, access(appEnabled = false, channelBlocked = true))
        assertEquals(APP_SETTINGS, access(sdk = 28, groupBlocked = true, channelBlocked = true))
        assertEquals(APP_SETTINGS, access(groupBlocked = true))
        assertEquals(CHANNEL_SETTINGS, access(channelBlocked = true))
        assertEquals(READY, access())
    }

    @Test
    fun onlyAnExplicitRequestRecordsAPrivateBoolean() {
        val context = mockk<Context>()
        val preferences = mockk<SharedPreferences>()
        val editor = mockk<SharedPreferences.Editor>(relaxUnitFun = true)
        every { context.getSharedPreferences(any(), Context.MODE_PRIVATE) } returns preferences
        every { preferences.edit() } returns editor
        every { editor.putBoolean(any(), true) } returns editor
        val handler = NotificationPermissionHandler(context)
        verify(exactly = 0) { preferences.edit() }
        handler.recordNotificationRequest()
        verify(exactly = 1) { editor.putBoolean(any(), true) }
        verify(exactly = 1) { editor.apply() }
    }

    @Test
    fun channelSettingsFallBackToAppSettingsAndStopAtFirstSuccess() {
        val attempts = mutableListOf<String>()
        assertTrue(CHANNEL_SETTINGS.openSettings { action ->
            attempts += action
            if (action == Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS) throw SecurityException()
        })
        assertEquals(
            listOf(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS, Settings.ACTION_APP_NOTIFICATION_SETTINGS),
            attempts,
        )
    }

    @Test
    fun appSettingsFallBackToDetailsAndReportFailureIfNothingCanOpen() {
        val attempts = mutableListOf<String>()
        assertFalse(APP_SETTINGS.openSettings { action ->
            attempts += action
            throw IllegalStateException()
        })
        assertEquals(
            listOf(Settings.ACTION_APP_NOTIFICATION_SETTINGS, Settings.ACTION_APPLICATION_DETAILS_SETTINGS),
            attempts,
        )
    }

    @Test
    fun readyOffersAppSettingsButFirstTimeRequestsDoNotLaunchSettings() {
        val attempts = mutableListOf<String>()
        assertTrue(READY.openSettings { attempts += it })
        assertFalse(REQUEST_PERMISSION.openSettings { attempts += it })
        assertEquals(listOf(Settings.ACTION_APP_NOTIFICATION_SETTINGS), attempts)
    }

    private fun access(
        sdk: Int = 33,
        permission: Boolean = true,
        requested: Boolean = false,
        appEnabled: Boolean = true,
        channelBlocked: Boolean = false,
        groupBlocked: Boolean = false,
    ) = WeeklyAlertAccess.resolve(sdk, permission, requested, appEnabled, channelBlocked, groupBlocked)
}
