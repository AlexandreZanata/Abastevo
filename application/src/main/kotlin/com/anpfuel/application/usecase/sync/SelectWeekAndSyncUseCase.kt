package com.anpfuel.application.usecase.sync

import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.application.mapper.SurveyWeekCatalogMapper
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode

sealed class SelectWeekAndSyncResult {
    data class Success(
        val syncResult: SyncPriceTablesResult,
    ) : SelectWeekAndSyncResult()

    data class Failed(
        val error: AppError,
    ) : SelectWeekAndSyncResult()
}

/**
 * UC-009 — Persist survey week choice and sync only the selected week (returning users).
 */
class SelectWeekAndSyncUseCase(
    private val selectSurveyWeekUseCase: SelectSurveyWeekUseCase,
    private val syncPriceTablesUseCase: SyncPriceTablesUseCase,
) {

    suspend operator fun invoke(
        catalogEntry: SurveyWeekCatalogEntry,
        selectionMode: SurveyWeekSelectionMode,
        source: SyncRequestSource = SyncRequestSource.MANUAL,
        /** The newest files, when they are not all of this week. Only for the automatic update. */
        files: List<PriceTable>? = null,
    ): SelectWeekAndSyncResult {
        // B-BR-APP-SURVEY-04: a week that brings nothing to the phone does not replace the choice of the driver.
        if (files == null && catalogEntry.summaryUrl == null && !syncPriceTablesUseCase.mayHaveStations(catalogEntry.surveyWeek)) {
            return SelectWeekAndSyncResult.Failed(AppError.StationDetailNotSynced)
        }

        return try {
            selectSurveyWeekUseCase(
                surveyWeek = catalogEntry.surveyWeek,
                selectionMode = selectionMode,
            )

            val syncResult = syncPriceTablesUseCase(
                source = source,
                targetSurveyWeek = catalogEntry.surveyWeek.takeIf { files == null },
                preDiscoveredWeekTables = files ?: SurveyWeekCatalogMapper.toPriceTables(catalogEntry),
            )

            if (syncResult.outcome == SyncJobOutcome.FAILED) {
                SelectWeekAndSyncResult.Failed(
                    error = syncResult.error ?: AppError.SyncNetworkError,
                )
            } else {
                SelectWeekAndSyncResult.Success(syncResult = syncResult)
            }
        } catch (exception: DomainException) {
            SelectWeekAndSyncResult.Failed(
                error = AppErrorResolver.fromThrowable(exception),
            )
        }
    }
}
