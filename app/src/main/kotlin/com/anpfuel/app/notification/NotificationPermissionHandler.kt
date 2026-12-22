package com.anpfuel.app.notification

import android.Manifest
import android.app.Activity
import android.app.NotificationManager
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.ContextCompat
import com.anpfuel.data.notification.PriceDropNotificationChannel
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

internal enum class WeeklyAlertAccess {
    READY, REQUEST_PERMISSION, APP_SETTINGS, CHANNEL_SETTINGS;

    fun openSettings(launch: (String) -> Unit): Boolean {
        if (this == REQUEST_PERMISSION) return false
        fun tryOpen(action: String): Boolean = try {
            launch(action)
            true
        } catch (_: RuntimeException) {
            // Some Android variants omit or restrict specific settings screens.
            false
        }
        return (this == CHANNEL_SETTINGS && tryOpen(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS)) ||
            tryOpen(Settings.ACTION_APP_NOTIFICATION_SETTINGS) ||
            tryOpen(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
    }

    companion object {
        fun resolve(
            sdk: Int,
            permissionGranted: Boolean,
            requestedBefore: Boolean,
            appEnabled: Boolean,
            channelBlocked: Boolean,
            groupBlocked: Boolean,
        ): WeeklyAlertAccess = when {
            // On Android 13+ the app switch is also off before the first prompt.
            sdk >= Build.VERSION_CODES.TIRAMISU && !permissionGranted ->
                if (requestedBefore) APP_SETTINGS else REQUEST_PERMISSION
            !appEnabled || groupBlocked -> APP_SETTINGS
            channelBlocked -> CHANNEL_SETTINGS
            else -> READY
        }
    }
}

/**
 * UC-014 — Runtime notification permission and settings access.
 */
@Singleton
class NotificationPermissionHandler @Inject constructor(
    @ApplicationContext private val context: Context,
) {

    private val requestPreferences
        get() = context.getSharedPreferences("weekly_alert_access", Context.MODE_PRIVATE)

    @Volatile
    private var requestRecorded = false

    internal fun weeklyAlertAccess(launchContext: Context): WeeklyAlertAccess =
        alertAccess(launchContext, PriceDropNotificationChannel.CHANNEL_ID)

    /** What still keeps alerts of [channelId] from reaching the Android shade. */
    internal fun alertAccess(launchContext: Context, channelId: String): WeeklyAlertAccess = try {
        val permission = hasPostNotificationsPermission()
        // Another feature (vehicle, map) can receive a denial before the inbox is opened.
        val deniedElsewhere = Build.VERSION.SDK_INT >= 33 && !permission &&
            launchContext.activity()?.shouldShowRequestPermissionRationale(Manifest.permission.POST_NOTIFICATIONS) == true
        val manager = context.getSystemService(NotificationManager::class.java)
        val channel = manager?.getNotificationChannel(channelId)
        val group = channel?.group
        WeeklyAlertAccess.resolve(
            sdk = Build.VERSION.SDK_INT,
            permissionGranted = permission,
            requestedBefore = !permission && (deniedElsewhere || requestRecorded || requestPreferences.getBoolean(REQUESTED, false)),
            appEnabled = manager?.areNotificationsEnabled() == true,
            channelBlocked = channel?.importance == NotificationManager.IMPORTANCE_NONE,
            groupBlocked = Build.VERSION.SDK_INT >= Build.VERSION_CODES.P && group != null &&
                manager?.getNotificationChannelGroup(group)?.isBlocked == true,
        )
    } catch (_: RuntimeException) {
        WeeklyAlertAccess.APP_SETTINGS
    }

    private tailrec fun Context.activity(): Activity? = when (this) {
        is Activity -> this
        is ContextWrapper -> baseContext.activity()
        else -> null
    }

    internal fun recordNotificationRequest() {
        requestRecorded = true
        try {
            requestPreferences.edit().putBoolean(REQUESTED, true).apply()
        } catch (_: RuntimeException) {
            // Keep the in-memory flag if private preferences are unavailable.
        }
    }

    internal fun openWeeklyAlertSettings(launchContext: Context, access: WeeklyAlertAccess): Boolean =
        openAlertSettings(launchContext, access, PriceDropNotificationChannel.CHANNEL_ID)

    internal fun openAlertSettings(launchContext: Context, access: WeeklyAlertAccess, channelId: String): Boolean {
        if (access == WeeklyAlertAccess.REQUEST_PERMISSION) return false
        // Android stores the channel label across app updates, even if no new alert has arrived.
        try {
            if (channelId == WeatherAlertChannel.ID) {
                WeatherAlertChannel.register(launchContext)
            } else {
                PriceDropNotificationChannel.register(launchContext)
            }
        } catch (_: RuntimeException) {
            // A vendor restriction on channel updates must not prevent opening settings.
        }
        return access.openSettings { action ->
            val intent = Intent(action).apply {
                if (action == Settings.ACTION_APPLICATION_DETAILS_SETTINGS) {
                    data = Uri.fromParts("package", context.packageName, null)
                } else {
                    putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                    if (action == Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS) {
                        putExtra(Settings.EXTRA_CHANNEL_ID, channelId)
                    }
                }
                if (launchContext !is Activity) addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            launchContext.startActivity(intent)
        }
    }

    fun hasPostNotificationsPermission(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return true
        }
        return ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.POST_NOTIFICATIONS,
        ) == PackageManager.PERMISSION_GRANTED
    }

    fun openNotificationSettings(launchContext: Context) {
        val intent = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
            putExtra(Settings.EXTRA_APP_PACKAGE, launchContext.packageName)
        }
        launchContext.startActivity(intent)
    }

    private companion object {
        const val REQUESTED = "notification_requested"
    }
}
