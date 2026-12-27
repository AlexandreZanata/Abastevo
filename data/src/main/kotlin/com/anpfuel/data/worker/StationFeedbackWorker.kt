package com.anpfuel.data.worker

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.anpfuel.data.BuildConfig
import com.anpfuel.data.repository.DurableStationFeedback
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException

/** The request contains no account, message, operation or credential. The vault owns all authority. */
@HiltWorker
class StationFeedbackWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted params: WorkerParameters,
    private val feedback: DurableStationFeedback,
) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result = try {
        if (feedback.runOnce()) Result.success() else Result.retry()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        Result.retry()
    }

    companion object {
        val installed get() = BuildConfig.DEBUG && BuildConfig.STATION_FEEDBACK_OFFLINE_ENABLED

        fun schedule(context: Context) {
            if (!installed) return
            val request = OneTimeWorkRequestBuilder<StationFeedbackWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS).build()
            WorkManager.getInstance(context).enqueueUniqueWork("station-feedback-delivery", ExistingWorkPolicy.APPEND_OR_REPLACE, request)
        }
    }
}
