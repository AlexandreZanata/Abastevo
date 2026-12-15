package com.anpfuel.data.notification

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.os.Build
import com.anpfuel.data.R
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

/**
 * UC-014 — Notification channel for local fuel price drop alerts.
 */
@Singleton
class PriceDropNotificationChannel @Inject constructor(
    @ApplicationContext private val context: Context,
) {

    init {
        ensureChannelCreated()
    }

    fun ensureChannelCreated() = register(context)

    companion object {
        const val CHANNEL_ID = "price_drop_alerts"

        /** Refresh the label after an upgrade without replacing the user's channel settings. */
        fun register(context: Context) {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
            val manager = context.getSystemService(NotificationManager::class.java) ?: return
            val name = context.getString(R.string.notification_price_drop_channel_name)
            val description = context.getString(R.string.notification_price_drop_channel_description)
            val current = manager.getNotificationChannel(CHANNEL_ID)
            if (current != null && current.name == name && current.description == description) return
            val channel = current ?: NotificationChannel(CHANNEL_ID, name, NotificationManager.IMPORTANCE_DEFAULT)
            channel.name = name
            channel.description = description
            manager.createNotificationChannel(channel)
        }
    }
}
