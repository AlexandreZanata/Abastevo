package com.anpfuel.application.usecase.sync

import com.anpfuel.application.error.AppError
import com.anpfuel.application.mapper.SurveyWeekCatalogMapper
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.sync.PriceTableSyncPlanner
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode

/**
 * UC-009 / BR-020 — Auto-select catalog latest week and sync when preference is enabled.
 */
sealed class AutoDownloadLatestWeekOutcome {
    data object Disabled : AutoDownloadLatestWeekOutcome()

    data object UpToDate : AutoDownloadLatestWeekOutcome()

    data class Success(
        val syncResult: SyncPriceTablesResult,
    ) : AutoDownloadLatestWeekOutcome()

    data class Failed(
        val error: AppError,
    ) : AutoDownloadLatestWeekOutcome()
}

class AutoDownloadLatestWeekUseCase(
    private val userPreferencesRepository: UserPreferencesRepository,
    private val priceTableRepository: PriceTableRepository,
    private val discoverSurveyWeekCatalogUseCase: DiscoverSurveyWeekCatalogUseCase,
    private val selectWeekAndSyncUseCase: SelectWeekAndSyncUseCase,
    private val onCachedWeekActivated: () -> Unit = {},
) {

    suspend operator fun invoke(
        source: SyncRequestSource = SyncRequestSource.SCHEDULED,
    ): AutoDownloadLatestWeekOutcome {
        val preferences = userPreferencesRepository.getPreferences()
        if (!preferences.autoDownloadLatestWeek) {
            return AutoDownloadLatestWeekOutcome.Disabled
        }

        return when (val catalogOutcome = discoverSurveyWeekCatalogUseCase()) {
            is DiscoverSurveyWeekCatalogOutcome.Failure -> {
                AutoDownloadLatestWeekOutcome.Failed(catalogOutcome.error)
            }

            is DiscoverSurveyWeekCatalogOutcome.Success -> {
                val files = PriceTableSyncPlanner.resolveTablesForSync(
                    weekTables = PriceTableSyncPlanner.selectLatestTables(
                        catalogOutcome.catalog.flatMap(SurveyWeekCatalogMapper::toPriceTables),
                    ),
                    syncStationDetail = preferences.syncStationDetail,
                )
                val latestWeek = files.maxByOrNull { it.surveyWeek.endDate }?.surveyWeek
                    ?: return AutoDownloadLatestWeekOutcome.Failed(AppError.SyncParseError)
                val latestEntry = catalogOutcome.catalog.first { it.surveyWeek == latestWeek }
                if (preferences.activeSurveyWeek == latestWeek && files.none { isMissing(it) }) {
                    return AutoDownloadLatestWeekOutcome.UpToDate
                }

                when (
                    val syncResult = selectWeekAndSyncUseCase(
                        catalogEntry = latestEntry,
                        selectionMode = SurveyWeekSelectionMode.LATEST,
                        source = source,
                        files = files.takeIf { listed -> listed.any { it.surveyWeek != latestWeek } },
                    )
                ) {
                    is SelectWeekAndSyncResult.Failed -> {
                        AutoDownloadLatestWeekOutcome.Failed(syncResult.error)
                    }

                    is SelectWeekAndSyncResult.Success -> {
                        if (syncResult.syncResult.broughtNothing(weekWasActive = preferences.activeSurveyWeek == latestWeek)) {
                            AutoDownloadLatestWeekOutcome.Failed(
                                syncResult.syncResult.error ?: AppError.SyncNetworkError,
                            )
                        } else {
                            // Home may have imported this summary while vehicle alerts still used an older week.
                            if (syncResult.syncResult.outcome == SyncJobOutcome.NO_NEW_DATA &&
                                preferences.activeSurveyWeek != latestWeek
                            ) {
                                onCachedWeekActivated()
                            }
                            AutoDownloadLatestWeekOutcome.Success(syncResult.syncResult)
                        }
                    }
                }
            }
        }
    }

    /** A partial sync of a week that was already active, without one stored file, changed nothing for the driver. */
    private fun SyncPriceTablesResult.broughtNothing(weekWasActive: Boolean): Boolean =
        outcome == SyncJobOutcome.FAILED ||
            (outcome == SyncJobOutcome.PARTIAL && weekWasActive && events.none { it is PriceTableImported })

    /**
     * True when a listed file is not on the phone: ANP may publish the stations days after the averages. A station file
     * that was refused once is not downloaded again by itself.
     */
    private suspend fun isMissing(file: PriceTable): Boolean {
        val survey = priceTableRepository.findPriceSurveyByWeek(file.surveyWeek)
        return when (file.tableType) {
            PriceTableType.WEEKLY_SUMMARY -> survey?.hasSummaryData != true
            PriceTableType.STATION_DETAIL -> survey?.hasStationData != true &&
                priceTableRepository.findPriceTableByUrl(file.sourceUrl)?.checksum == null
        }
    }
}
