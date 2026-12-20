package com.anpfuel.app.notification

import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.hilt.work.HiltWorker
import androidx.work.*
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.ledger.GetMonthlyIndicatorsUseCase
import com.anpfuel.data.notification.PriceDropNotificationChannel
import com.anpfuel.domain.repository.AveragePriceRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.CitySavingsRule
import com.anpfuel.domain.rule.DriverEfficiency
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.GeographicScope
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.time.LocalDate
import java.time.YearMonth
import java.time.ZoneId
import java.util.UUID
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

@Singleton
class DriverReminders @Inject constructor(
    @ApplicationContext private val context: Context,
    private val sessions: AuthSessionStore,
    private val permissions: NotificationPermissionHandler,
    private val prices: AveragePriceRepository,
    private val preferences: UserPreferencesRepository,
    private val monthly: GetMonthlyIndicatorsUseCase,
    private val channel: PriceDropNotificationChannel,
) {
    private val prefs = context.getSharedPreferences("driver-reminders", Context.MODE_PRIVATE)
    private val manager = context.getSystemService(NotificationManager::class.java)

    fun owner(): String = UUID.nameUUIDFromBytes((sessions.load()?.accountId ?: "local").toByteArray()).toString()
    fun spending(key: String) = prefs.getBoolean("report-$key", false)
    fun car(key: String) = DriverEfficiency.parse(
        prefs.getString("ethanol-$key", null).orEmpty(), prefs.getString("gasoline-$key", null).orEmpty(),
    )

    @Synchronized
    fun save(key: String, report: Boolean, car: DriverEfficiency?): Boolean {
        if (owner() != key) return false
        if (report || car != null) {
            if (permissions.weeklyAlertAccess(context) != WeeklyAlertAccess.READY) return false
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(
                "driver-reminders", ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequestBuilder<DriverReminderWorker>(1, TimeUnit.DAYS).build(),
            )
        }
        prefs.edit().putBoolean("report-$key", report)
            .putString("ethanol-$key", car?.ethanol?.toPlainString())
            .putString("gasoline-$key", car?.gasoline?.toPlainString()).apply()
        if (!report) manager?.cancel("month-$key", 1)
        if (car == null) manager?.cancel("survey-$key", 1)
        return true
    }

    suspend fun evaluate() = withContext(Dispatchers.IO) {
        val key = owner()
        val vehicle = car(key)
        if ((!spending(key) && vehicle == null) || permissions.weeklyAlertAccess(context) != WeeklyAlertAccess.READY) return@withContext
        val zone = ZoneId.systemDefault()
        val today = LocalDate.now(zone)
        val period = YearMonth.from(today).minusMonths(1)
        if (spending(key) && prefs.getString("month-$key", "").orEmpty() < period.toString() &&
            monthly(null, period.year, period.monthValue, zone.id).any { it.purchaseCentavos > 0 }
        ) post(key, "month-$key", period.toString(), R.string.reminder_expense) { spending(key) }

        if (vehicle == null || key != owner()) return@withContext
        val week = prices.getLatestImportedSurveyWeek() ?: return@withContext
        if (!DriverEfficiency.eligible(today, week.endDate, prefs.getString("survey-$key", null))) return@withContext
        val pref = preferences.getPreferences()
        val state = pref.preferredState ?: return@withContext
        val city = pref.preferredMunicipality?.takeIf { it.isNotBlank() } ?: return@withContext
        val rows = prices.getPricesByMunicipality(state, city, week).filter {
            it.state == state && it.surveyWeek == week && it.geographicScope == GeographicScope.MUNICIPALITY &&
                MunicipalitySearchTextNormalizer.normalize(it.municipality) == MunicipalitySearchTextNormalizer.normalize(city)
        }
        fun average(fuel: FuelProduct) = rows.singleOrNull { it.fuelProduct == fuel }
            ?.takeIf { (it.stationCount ?: 0) >= CitySavingsRule.MINIMUM_STATIONS }?.average?.value
        val ethanol = average(FuelProduct.ETHANOL) ?: return@withContext
        val gasoline = average(FuelProduct.GASOLINE_REGULAR) ?: return@withContext
        val current = preferences.getPreferences()
        if (current.preferredMunicipality == city && current.preferredState == state && vehicle.ethanolWins(ethanol, gasoline)) {
            post(key, "survey-$key", week.endDate.toString(), R.string.reminder_winner) {
                car(key)?.let { it.ethanol == vehicle.ethanol && it.gasoline == vehicle.gasoline } == true
            }
        }
    }

    @Synchronized
    private fun post(key: String, tag: String, period: String, label: Int, enabled: () -> Boolean) {
        val notifications = manager ?: return
        if (owner() != key || !enabled() || prefs.getString(tag, "").orEmpty() >= period ||
            permissions.weeklyAlertAccess(context) != WeeklyAlertAccess.READY
        ) return
        channel.ensureChannelCreated()
        val tap = PendingIntent.getActivity(context, 12, Intent(context, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val text = context.getString(label)
        notifications.notify(tag, 1, NotificationCompat.Builder(context, PriceDropNotificationChannel.CHANNEL_ID)
            .setSmallIcon(android.R.drawable.ic_dialog_info).setContentTitle(context.getString(R.string.app_name))
            .setStyle(NotificationCompat.BigTextStyle().bigText(text)).setContentText(text)
            .setContentIntent(tap).setAutoCancel(true).setVisibility(NotificationCompat.VISIBILITY_PRIVATE).build())
        prefs.edit().putString(tag, period).commit()
    }
}

@HiltWorker
class DriverReminderWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted params: WorkerParameters,
    private val reminders: DriverReminders,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result = try {
        reminders.evaluate()
        Result.success()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        if (runAttemptCount < 2) Result.retry() else Result.failure()
    }
}
