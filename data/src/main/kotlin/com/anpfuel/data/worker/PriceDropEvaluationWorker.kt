package com.anpfuel.data.worker

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.CoroutineWorker
import androidx.work.WorkerParameters
import com.anpfuel.application.usecase.alert.EvaluatePriceDropAlertsUseCase
import com.anpfuel.application.usecase.notification.EvaluateWeeklyLocalAlertsUseCase
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive

/**
 * UC-014 — Evaluates price drop alerts after weekly import completes, then
 * the B-BR-NOTIF-05 weekly local alerts (new week, city average drop).
 */
@HiltWorker
class PriceDropEvaluationWorker @AssistedInject constructor(
    @Assisted appContext: Context,
    @Assisted params: WorkerParameters,
    private val evaluatePriceDropAlertsUseCase: EvaluatePriceDropAlertsUseCase,
    private val weeklyLocalAlerts: EvaluateWeeklyLocalAlertsUseCase? = null,
) : CoroutineWorker(appContext, params) {

    override suspend fun doWork(): Result {
        // The vehicle history and weekly inbox already deduplicate successful deliveries on retry.
        val vehiclesDone = evaluate { evaluatePriceDropAlertsUseCase() }
        val weeklyDone = evaluate { weeklyLocalAlerts?.invoke() }
        if ((!vehiclesDone || !weeklyDone) && runAttemptCount < MAX_RETRIES) return Result.retry()
        // Failure would also block evaluations already queued behind this one.
        return Result.success()
    }

    private suspend fun evaluate(action: suspend () -> Unit): Boolean {
        currentCoroutineContext().ensureActive()
        return try {
            action()
            true
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            false
        }
    }

    companion object {
        private const val MAX_RETRIES = 2

        internal fun createForTest(
            context: Context,
            params: WorkerParameters,
            evaluatePriceDropAlertsUseCase: EvaluatePriceDropAlertsUseCase,
        ): PriceDropEvaluationWorker = PriceDropEvaluationWorker(
            context,
            params,
            evaluatePriceDropAlertsUseCase,
        )
    }
}
