package com.anpfuel.application.usecase.sync

import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.application.usecase.settings.ApplyStationDetailRetentionUseCase
import com.anpfuel.domain.event.DomainEvent
import com.anpfuel.domain.event.PriceTableDiscovered
import com.anpfuel.domain.event.PriceTableDownloaded
import com.anpfuel.domain.event.PriceTableImportFailed
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobCompleted
import com.anpfuel.domain.event.SyncJobCompletedPayload
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.event.SyncRequested
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.repository.DomainEventPublisher
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.PriceTableSyncGateway
import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.AutoDownloadLatestWeekRule
import com.anpfuel.domain.state.SyncJobState
import com.anpfuel.domain.sync.PriceTableSyncPlanner
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ensureActive

data class SyncPriceTablesResult(
    val outcome: SyncJobOutcome,
    val error: AppError? = null,
    val events: List<DomainEvent> = emptyList(),
)

fun interface SurveyWeekActivation {
    suspend fun commit()
}

class SyncPriceTablesUseCase(
    private val syncJobRepository: SyncJobRepository,
    private val priceTableRepository: PriceTableRepository,
    private val priceTableSyncGateway: PriceTableSyncGateway,
    private val userPreferencesRepository: UserPreferencesRepository,
    private val eventPublisher: DomainEventPublisher,
    private val applyStationDetailRetentionUseCase: ApplyStationDetailRetentionUseCase,
    private val syncExecutionLock: SyncExecutionLock,
) {

    /** Use the same lock as imports so a week that was just removed cannot be activated from a stale list. */
    internal suspend fun activateDownloaded(
        week: SurveyWeek,
        downloaded: GetDownloadedSurveyWeeksUseCase,
        activation: SurveyWeekActivation,
    ): Boolean = syncExecutionLock.withJob(syncJobRepository) {
        if (week !in downloaded()) return@withJob false
        activation.commit()
        true
    }

    suspend operator fun invoke(
        source: SyncRequestSource,
        targetSurveyWeek: SurveyWeek? = null,
        preDiscoveredWeekTables: List<PriceTable>? = null,
        // Commit the verified choice under the sync lock before completion can schedule vehicle alerts.
        onSummaryReady: SurveyWeekActivation? = null,
    ): SyncPriceTablesResult = syncExecutionLock.withJob(syncJobRepository) {
        invokeInternal(
            source = source,
            targetSurveyWeek = targetSurveyWeek,
            preDiscoveredWeekTables = preDiscoveredWeekTables,
            onSummaryReady = onSummaryReady,
        )
    }

    /** The stations of [week] are on the phone, or a sync downloads them: the driver can leave them out. */
    suspend fun mayHaveStations(week: SurveyWeek): Boolean =
        userPreferencesRepository.getPreferences().syncStationDetail ||
            priceTableRepository.findPriceSurveyByWeek(week)?.hasStationData == true

    private suspend fun invokeInternal(
        source: SyncRequestSource,
        targetSurveyWeek: SurveyWeek?,
        preDiscoveredWeekTables: List<PriceTable>?,
        onSummaryReady: SurveyWeekActivation?,
    ): SyncPriceTablesResult {
        val events = mutableListOf<DomainEvent>()

        suspend fun publish(event: DomainEvent) {
            events += event
            eventPublisher.publish(event)
        }

        publish(
            SyncRequested.create(
                payload = SyncRequested.Payload(source = source),
            ),
        )

        transitionTo(SyncJobState.DISCOVERING)

        return try {
            val discovered = preDiscoveredWeekTables ?: priceTableSyncGateway.discoverPriceTables()
            val preferences = userPreferencesRepository.getPreferences()
            val effectiveTargetWeek = targetSurveyWeek ?: if (
                AutoDownloadLatestWeekRule.shouldResolveSyncTargetFromCatalogLatest(
                    autoDownloadLatestWeek = preferences.autoDownloadLatestWeek,
                    explicitTargetSurveyWeek = targetSurveyWeek,
                )
            ) {
                null
            } else {
                preferences.activeSurveyWeek
            }
            val weekTables = resolveWeekTables(discovered, effectiveTargetWeek)
            weekTables.forEach { table ->
                publish(
                    PriceTableDiscovered.create(
                        payload = PriceTableDiscovered.Payload(
                            url = table.sourceUrl,
                            tableType = table.tableType,
                            surveyWeek = table.surveyWeek,
                        ),
                    ),
                )
            }

            val candidateTables = PriceTableSyncPlanner.resolveTablesForSync(
                weekTables = weekTables,
                syncStationDetail = preferences.syncStationDetail,
            )
            val pendingTables = candidateTables.filter { isPendingImport(it) }

            // B-BR-APP-SURVEY-04: one saved file is enough to show the chosen week, which is the newest one of the
            // list. Only the normal import check can establish that a file and its checksum exist, and it also counts
            // the stations that the driver left out after they were saved.
            val chosenWeekEnd = weekTables.maxOfOrNull { it.surveyWeek.endDate }
            val activation = onSummaryReady?.takeIf {
                weekTables.any { it.surveyWeek.endDate == chosenWeekEnd && !isPendingImport(it) }
            }
            if (pendingTables.isEmpty()) {
                activation?.commit()
                completeWithNoNewData(events, weekActivated = activation != null)
            } else {
                syncPendingTables(pendingTables, events, onSummaryReady, chosenWeekSaved = activation != null)
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (error: DomainException) {
            throw error
        } catch (error: Throwable) {
            failSync(error, events)
        }
    }

    private fun resolveWeekTables(
        discovered: List<PriceTable>,
        targetSurveyWeek: SurveyWeek?,
    ): List<PriceTable> {
        if (targetSurveyWeek != null) {
            val weekTables = PriceTableSyncPlanner.selectWeekTables(discovered, targetSurveyWeek)
            if (weekTables.isEmpty()) {
                throw DomainException(
                    "Target survey week not found in ANP listing: $targetSurveyWeek",
                )
            }
            return weekTables
        }
        return PriceTableSyncPlanner.selectLatestTables(discovered)
    }

    private suspend fun syncPendingTables(
        pendingTables: List<PriceTable>,
        events: MutableList<DomainEvent>,
        onSummaryReady: SurveyWeekActivation?,
        chosenWeekSaved: Boolean,
    ): SyncPriceTablesResult {
        transitionTo(SyncJobState.DOWNLOADING)

        // One file that cannot be downloaded does not hold the other one.
        var lastFailure: Throwable? = null
        val downloadedTables = pendingTables.mapNotNull { table ->
            try {
                val downloaded = priceTableSyncGateway.downloadMatchingTable(table)
                publishDownloaded(downloaded, events)
                downloaded
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                rememberUnreachable(table, error)
                lastFailure = error
                null
            }
        }
        if (downloadedTables.isEmpty() && !chosenWeekSaved) lastFailure?.let { throw it }

        transitionTo(SyncJobState.PARSING)
        transitionTo(SyncJobState.IMPORTING)

        var imported = 0
        var summaryImported = false
        var stationImported = false
        var lastError: AppError? = lastFailure?.let(AppErrorResolver::fromThrowable)

        for (table in downloadedTables) {
            try {
                val payload = importTable(table)
                priceTableRepository.recordConfirmedImport(table, payload)
                imported++
                when (table.tableType) {
                    PriceTableType.WEEKLY_SUMMARY -> summaryImported = true
                    PriceTableType.STATION_DETAIL -> stationImported = true
                }
                publishImported(table, payload, events)
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                lastError = AppErrorResolver.fromThrowable(error)
                publishImportFailed(table, error, events)
            }
        }

        if (stationImported) {
            applyStationDetailRetentionUseCase()
        }

        val outcome = when {
            imported == pendingTables.size -> SyncJobOutcome.SUCCESS
            imported > 0 || chosenWeekSaved -> SyncJobOutcome.PARTIAL
            else -> SyncJobOutcome.FAILED
        }

        val activation = if (outcome == SyncJobOutcome.FAILED) null else onSummaryReady
        activation?.commit()
        return completeSync(outcome, lastError, events, weekImportedOrActivated = summaryImported || activation != null)
    }

    /** B-BR-APP-SURVEY-05: without a checksum the file is still to come, and the screens can say which week it is of. */
    private suspend fun rememberUnreachable(table: PriceTable, error: Throwable) {
        if (AppErrorResolver.fromThrowable(error) != AppError.SyncNetworkError) return
        if (priceTableRepository.findPriceTableByUrl(table.sourceUrl) == null) {
            priceTableRepository.saveDiscoveredPriceTable(table.copy(checksum = null))
        }
    }

    /** Only a file that was read and refused gets its checksum here: an import that stopped before says nothing of it. */
    private suspend fun importTable(table: PriceTable): PriceTableImported.Payload = try {
        when (table.tableType) {
            PriceTableType.WEEKLY_SUMMARY -> priceTableSyncGateway.importWeeklySummary(table)
            PriceTableType.STATION_DETAIL -> priceTableSyncGateway.importStationDetail(table)
        }
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (error: Throwable) {
        if (AppErrorResolver.fromThrowable(error) == AppError.SyncParseError) {
            priceTableRepository.saveDiscoveredPriceTable(table)
        }
        throw error
    }

    private suspend fun completeWithNoNewData(
        events: MutableList<DomainEvent>,
        weekActivated: Boolean,
    ): SyncPriceTablesResult {
        transitionTo(SyncJobState.COMPLETED)
        val completed = SyncJobCompleted.create(
            payload = SyncJobCompletedPayload(
                finalState = SyncJobState.COMPLETED,
                outcome = SyncJobOutcome.NO_NEW_DATA,
                detail = AppError.SyncNoNewData.code,
                weekImportedOrActivated = weekActivated,
            ),
        )
        events += completed
        eventPublisher.publish(completed)
        transitionTo(SyncJobState.IDLE)

        return SyncPriceTablesResult(
            outcome = SyncJobOutcome.NO_NEW_DATA,
            error = AppError.SyncNoNewData,
            events = events.toList(),
        )
    }

    private suspend fun failSync(
        error: Throwable,
        events: MutableList<DomainEvent>,
    ): SyncPriceTablesResult {
        val appError = AppErrorResolver.fromThrowable(error)
        transitionTo(SyncJobState.FAILED)
        val completed = SyncJobCompleted.create(
            payload = SyncJobCompletedPayload(
                finalState = SyncJobState.FAILED,
                outcome = SyncJobOutcome.FAILED,
                detail = appError.code,
            ),
        )
        events += completed
        eventPublisher.publish(completed)
        transitionTo(SyncJobState.IDLE)

        return SyncPriceTablesResult(
            outcome = SyncJobOutcome.FAILED,
            error = appError,
            events = events.toList(),
        )
    }

    private suspend fun completeSync(
        outcome: SyncJobOutcome,
        error: AppError?,
        events: MutableList<DomainEvent>,
        weekImportedOrActivated: Boolean,
    ): SyncPriceTablesResult {
        transitionTo(SyncJobState.COMPLETED)
        val completed = SyncJobCompleted.create(
            payload = SyncJobCompletedPayload(
                finalState = SyncJobState.COMPLETED,
                outcome = outcome,
                detail = error?.code,
                weekImportedOrActivated = weekImportedOrActivated,
            ),
        )
        events += completed
        try {
            eventPublisher.publish(completed)
        } finally {
            transitionTo(SyncJobState.IDLE)
        }

        return SyncPriceTablesResult(
            outcome = outcome,
            error = error,
            events = events.toList(),
        )
    }

    private suspend fun publishDownloaded(
        table: PriceTable,
        events: MutableList<DomainEvent>,
    ) {
        val event = PriceTableDownloaded.create(
            payload = PriceTableDownloaded.Payload(
                surveyWeekId = DomainId.forSurveyWeek(table.surveyWeek),
                tableType = table.tableType,
                localPath = table.sourceUrl.substringAfterLast('/'),
                sourceUrl = table.sourceUrl,
            ),
        )
        events += event
        eventPublisher.publish(event)
    }

    private suspend fun publishImported(
        table: PriceTable,
        payload: PriceTableImported.Payload,
        events: MutableList<DomainEvent>,
    ) {
        val event = PriceTableImported.create(payload = payload)
        events += event
        eventPublisher.publish(event)
    }

    private suspend fun publishImportFailed(
        table: PriceTable,
        error: Throwable,
        events: MutableList<DomainEvent>,
    ) {
        val event = PriceTableImportFailed.create(
            payload = PriceTableImportFailed.Payload(
                surveyWeekId = DomainId.forSurveyWeek(table.surveyWeek),
                tableType = table.tableType,
                detail = error.message ?: error.javaClass.simpleName,
            ),
        )
        events += event
        eventPublisher.publish(event)
    }

    private suspend fun isPendingImport(table: PriceTable): Boolean {
        val survey = priceTableRepository.findPriceSurveyByWeek(table.surveyWeek)
        val alreadyImported = when (table.tableType) {
            PriceTableType.WEEKLY_SUMMARY -> survey?.hasSummaryData == true
            PriceTableType.STATION_DETAIL -> survey?.hasStationData == true
        }
        if (!alreadyImported) {
            return true
        }

        val stored = priceTableRepository.findPriceTableByUrl(table.sourceUrl) ?: return true
        return stored.checksum.isNullOrBlank() || !stored.matchesWorkbook(table)
    }

    private suspend fun transitionTo(target: SyncJobState) {
        val next = syncJobRepository.getCurrentState().transitionTo(target)
        syncJobRepository.saveState(next)
    }
}

private fun PriceTable.matchesWorkbook(expected: PriceTable): Boolean =
    surveyWeek == expected.surveyWeek && tableType == expected.tableType && sourceUrl == expected.sourceUrl

internal suspend fun PriceTableSyncGateway.downloadMatchingTable(expected: PriceTable): PriceTable =
    downloadPriceTable(expected).also {
        require(it.matchesWorkbook(expected)) { "Downloaded table differs from the selected workbook" }
    }

/**
 * A checksum says that this very file was judged: stored whole here, or read and refused by [SyncPriceTablesUseCase].
 * The survey week says which of the two, so a receipt for another file records nothing.
 */
internal suspend fun PriceTableRepository.recordConfirmedImport(table: PriceTable, receipt: PriceTableImported.Payload) {
    kotlinx.coroutines.currentCoroutineContext().ensureActive()
    require(
        receipt.surveyWeekId == DomainId.forSurveyWeek(table.surveyWeek) &&
            receipt.tableType == table.tableType && receipt.rowCount > 0,
    ) { "Import receipt does not match the selected workbook" }
    saveDiscoveredPriceTable(table)
}
