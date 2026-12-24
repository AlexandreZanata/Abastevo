package com.anpfuel.data.worker

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequest
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequest
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.anpfuel.application.usecase.notification.CheckPriceRadarsUseCase
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.PriceRadarWork
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import kotlinx.coroutines.CancellationException

/** B-BR-NOTIF-11 — looks for prices within the radars of the account, and soon again when a reading failed. */
@HiltWorker
class PriceRadarWorker @AssistedInject constructor(
    @Assisted appContext: Context,
    @Assisted params: WorkerParameters,
    private val check: CheckPriceRadarsUseCase,
) : CoroutineWorker(appContext, params) {

    override suspend fun doWork(): Result {
        val complete = try {
            check()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            false
        }
        return resultOf(complete, runAttemptCount)
    }

    companion object {
        private const val MOST_ATTEMPTS = 3

        /** What was already told is remembered, so another attempt never tells it twice. */
        internal fun resultOf(complete: Boolean, earlierAttempts: Int): Result =
            if (complete || earlierAttempts + 1 >= MOST_ATTEMPTS) Result.success() else Result.retry()

        /** Saving a radar already checks once, so the first period starts after it. */
        internal fun periodic(): PeriodicWorkRequest =
            PeriodicWorkRequestBuilder<PriceRadarWorker>(PriceRadarRule.PERIOD_HOURS, TimeUnit.HOURS)
                .setInitialDelay(PriceRadarRule.PERIOD_HOURS, TimeUnit.HOURS)
                .setConstraints(
                    Constraints.Builder()
                        .setRequiredNetworkType(NetworkType.CONNECTED)
                        .setRequiresBatteryNotLow(true)
                        .build(),
                )
                .build()

        internal fun once(): OneTimeWorkRequest =
            OneTimeWorkRequestBuilder<PriceRadarWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .build()
    }
}

class PriceRadarScheduler @Inject constructor(@ApplicationContext private val context: Context) : PriceRadarWork {

    override fun start() {
        WorkManager.getInstance(context)
            .enqueueUniquePeriodicWork(PERIODIC, ExistingPeriodicWorkPolicy.KEEP, PriceRadarWorker.periodic())
    }

    override fun stop() {
        WorkManager.getInstance(context).cancelUniqueWork(PERIODIC)
    }

    override fun checkSoon() {
        // A check that is running may have read the radars before this save, so the new one waits for it.
        WorkManager.getInstance(context).enqueueUniqueWork(ONCE, ExistingWorkPolicy.APPEND_OR_REPLACE, PriceRadarWorker.once())
    }

    private companion object {
        const val PERIODIC = "price-radars"
        const val ONCE = "price-radars-now"
    }
}
