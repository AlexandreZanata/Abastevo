package com.anpfuel.data.worker

import android.content.Context
import android.content.SharedPreferences
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequest
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.anpfuel.application.usecase.notification.CheckWeatherAlertsUseCase
import com.anpfuel.domain.weather.WeatherAlertSwitch
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException

/**
 * B-BR-NOTIF-10 — reads INMET alerts for the chosen municipality while the
 * person keeps them on. Failures wait for the next period.
 */
@HiltWorker
class WeatherAlertWorker @AssistedInject constructor(
    @Assisted appContext: Context,
    @Assisted params: WorkerParameters,
    private val check: CheckWeatherAlertsUseCase,
) : CoroutineWorker(appContext, params) {

    override suspend fun doWork(): Result = try {
        check()
        Result.success()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        Result.success()
    }

    companion object {
        internal const val WORK_NAME = "weather-alerts"
        internal const val PERIOD_HOURS = 3L

        internal fun request(): PeriodicWorkRequest =
            PeriodicWorkRequestBuilder<WeatherAlertWorker>(PERIOD_HOURS, TimeUnit.HOURS)
                .setConstraints(
                    Constraints.Builder()
                        .setRequiredNetworkType(NetworkType.CONNECTED)
                        .setRequiresBatteryNotLow(true)
                        .build(),
                )
                .build()
    }
}

/** Off until an explicit tap; no background work exists while it is off. */
@Singleton
class WeatherAlertSwitchStore internal constructor(
    private val read: () -> Boolean,
    private val write: (Boolean) -> Unit,
    private val start: () -> Unit,
    private val stop: () -> Unit,
) : WeatherAlertSwitch {

    @Inject constructor(@ApplicationContext context: Context) : this(
        read = { prefs(context).getBoolean(KEY_ON, false) },
        write = { prefs(context).edit().putBoolean(KEY_ON, it).apply() },
        start = {
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(
                WeatherAlertWorker.WORK_NAME, ExistingPeriodicWorkPolicy.KEEP, WeatherAlertWorker.request(),
            )
        },
        stop = { WorkManager.getInstance(context).cancelUniqueWork(WeatherAlertWorker.WORK_NAME) },
    )

    override fun isOn(): Boolean = read()

    override fun set(on: Boolean) {
        write(on)
        if (on) start() else stop()
    }

    private companion object {
        const val PREFS_NAME = "weather_alerts"
        const val KEY_ON = "on"

        fun prefs(context: Context): SharedPreferences = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    }
}
