package com.anpfuel.data.worker

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.CoroutineWorker
import androidx.work.WorkerParameters
import com.anpfuel.application.usecase.sync.AutoDownloadLatestWeekOutcome
import com.anpfuel.application.usecase.sync.AutoDownloadLatestWeekUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesUseCase
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.WeekSelectionBeforeSyncRule
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import kotlinx.coroutines.CancellationException

/**
 * UC-001 background worker — discovers, downloads, and imports ANP price tables.
 */
@HiltWorker
class SyncWorker @AssistedInject constructor(
    @Assisted appContext: Context,
    @Assisted params: WorkerParameters,
    private val syncPriceTablesUseCase: SyncPriceTablesUseCase,
    private val autoDownloadLatestWeekUseCase: AutoDownloadLatestWeekUseCase,
    private val userPreferencesRepository: UserPreferencesRepository,
) : CoroutineWorker(appContext, params) {

    override suspend fun doWork(): Result {
        val source = resolveSource()
        return try {
            val syncResult = when (val autoOutcome = autoDownloadLatestWeekUseCase(source)) {
                is AutoDownloadLatestWeekOutcome.Disabled -> {
                    // BR-018: a null target would silently import the latest survey during scheduled work.
                    if (source == SyncRequestSource.MANUAL) {
                        syncPriceTablesUseCase(source)
                    } else {
                        val policy = userPreferencesRepository.getPreferences()
                        if (policy.autoDownloadLatestWeek || WeekSelectionBeforeSyncRule.requiresWeekSelection(
                                policy.activeSurveyWeek, policy.autoDownloadLatestWeek,
                            )
                        ) return Result.success()
                        syncPriceTablesUseCase(source, targetSurveyWeek = policy.activeSurveyWeek)
                    }
                }
                is AutoDownloadLatestWeekOutcome.UpToDate -> {
                    return Result.success()
                }
                is AutoDownloadLatestWeekOutcome.Success -> autoOutcome.syncResult
                is AutoDownloadLatestWeekOutcome.Failed -> {
                    return Result.failure()
                }
            }
            when (syncResult.outcome) {
                SyncJobOutcome.FAILED -> Result.failure()
                SyncJobOutcome.SUCCESS,
                SyncJobOutcome.PARTIAL,
                -> {
                    SyncWorkScheduler.enqueueRetentionCleanup(applicationContext)
                    Result.success()
                }
                SyncJobOutcome.NO_NEW_DATA -> Result.success()
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: DomainException) {
            Result.failure()
        } catch (_: Exception) {
            Result.retry()
        }
    }

    private fun resolveSource(): SyncRequestSource =
        when (inputData.getString(KEY_SOURCE)) {
            SOURCE_MANUAL -> SyncRequestSource.MANUAL
            SOURCE_FIRST_LAUNCH -> SyncRequestSource.FIRST_LAUNCH
            else -> SyncRequestSource.SCHEDULED
        }

    companion object {
        const val KEY_SOURCE = "sync_source"
        const val SOURCE_SCHEDULED = "scheduled"
        const val SOURCE_MANUAL = "manual"
        const val SOURCE_FIRST_LAUNCH = "first_launch"

        internal fun createForTest(
            context: Context,
            params: WorkerParameters,
            syncPriceTablesUseCase: SyncPriceTablesUseCase,
            autoDownloadLatestWeekUseCase: AutoDownloadLatestWeekUseCase,
            userPreferencesRepository: UserPreferencesRepository,
        ): SyncWorker = SyncWorker(
            context,
            params,
            syncPriceTablesUseCase,
            autoDownloadLatestWeekUseCase,
            userPreferencesRepository,
        )
    }
}
