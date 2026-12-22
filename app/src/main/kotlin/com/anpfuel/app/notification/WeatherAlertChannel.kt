package com.anpfuel.app.notification

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.os.Build
import com.anpfuel.app.R

/** B-BR-NOTIF-10: INMET alerts have their own Android channel, so they can be silenced apart from prices. */
object WeatherAlertChannel {
    const val ID = "weather_alerts"

    /** Also refreshes the label Android stores, in the language of [context]. */
    fun register(context: Context) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val channel = NotificationChannel(
            ID,
            context.getString(R.string.weather_channel_name),
            NotificationManager.IMPORTANCE_DEFAULT,
        ).apply { description = context.getString(R.string.weather_channel_description) }
        context.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
    }
}
