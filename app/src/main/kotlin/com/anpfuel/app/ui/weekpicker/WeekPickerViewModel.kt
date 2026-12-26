package com.anpfuel.app.ui.weekpicker

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingResult
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekResult
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.GetDownloadedSurveyWeeksUseCase
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncResult
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncUseCase
import com.anpfuel.data.worker.tryEnqueuePriceDropEvaluation
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.IOException
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

sealed interface WeekPickerNavigation {
    data object Completed : WeekPickerNavigation
}

@HiltViewModel
class WeekPickerViewModel @Inject constructor(
    private val discoverSurveyWeekCatalogUseCase: DiscoverSurveyWeekCatalogUseCase,
    private val selectWeekAndSyncUseCase: SelectWeekAndSyncUseCase,
    private val downloadSurveyWeekUseCase: DownloadSurveyWeekUseCase,
    private val getDownloadedSurveyWeeksUseCase: GetDownloadedSurveyWeeksUseCase,
    /** Recheck vehicle alerts when a selection uses a previously imported week. */
    private val syncWorkScheduler: com.anpfuel.data.worker.SyncWorkScheduler? = null,
    private val completeOnboardingUseCase: CompleteOnboardingUseCase? = null,
    private val firstSurvey: FirstSurveyDownload? = null,
) : ViewModel() {

    private val _uiState = MutableStateFlow(WeekPickerUiState(isLoadingCatalog = true))
    val uiState: StateFlow<WeekPickerUiState> = _uiState.asStateFlow()

    // A rotation can replace the collector just as the selected summary becomes available.
    private val navigationChannel = Channel<WeekPickerNavigation>(Channel.CONFLATED)
    val navigation: Flow<WeekPickerNavigation> = navigationChannel.receiveAsFlow()

    private var syncJob: Job? = null

    init {
        loadCatalog()
    }

    fun loadCatalog() {
        if (_uiState.value.isSyncing) {
            return
        }

        _uiState.update { it.copy(isLoadingCatalog = true, catalogError = null) }
        viewModelScope.launch {
            val downloadedWeeks = runCatching { getDownloadedSurveyWeeksUseCase() }
                .getOrDefault(_uiState.value.downloadedWeeks)
            when (val outcome = discoverSurveyWeekCatalogUseCase()) {
                is DiscoverSurveyWeekCatalogOutcome.Success -> {
                    // B-BR-APP-SURVEY-04: the first week has averages, because the first screen shows them.
                    val isFirst = completeOnboardingUseCase?.isPending() == true
                    _uiState.update {
                        it.copy(
                            catalog = outcome.catalog.filter { entry -> !isFirst || entry.summaryUrl != null },
                            downloadedWeeks = downloadedWeeks,
                            isLoadingCatalog = false,
                            catalogError = null,
                        )
                    }
                }

                is DiscoverSurveyWeekCatalogOutcome.Failure -> {
                    _uiState.update {
                        it.copy(
                            isLoadingCatalog = false,
                            catalogError = outcome.error,
                        )
                    }
                }
            }
        }
    }

    fun useLatestWeek() {
        val latestEntry = _uiState.value.catalog.firstOrNull() ?: return
        selectWeek(latestEntry, SurveyWeekSelectionMode.LATEST)
    }

    fun onWeekRowTapped(entry: SurveyWeekCatalogEntry) {
        if (_uiState.value.isSyncing) {
            return
        }

        val catalog = _uiState.value.catalog
        val mode = if (WeekPickerSelectionPolicy.isLatestCatalogEntry(catalog, entry)) {
            SurveyWeekSelectionMode.LATEST
        } else {
            SurveyWeekSelectionMode.SPECIFIC
        }
        selectWeek(entry, mode)
    }

    fun cancelSync() {
        syncJob?.cancel()
        // Explicit dismissal must not deliver this city's result to the next picker.
        navigationChannel.tryReceive()
        _uiState.update { if (it.isSyncing) it else it.clearPending() }
    }

    fun retrySync() {
        val entry = _uiState.value.pendingWeekSelection ?: return
        if (_uiState.value.pendingDownloadOnly) {
            downloadWeek(entry)
            return
        }
        val mode = _uiState.value.pendingSelectionMode ?: SurveyWeekSelectionMode.LATEST
        selectWeek(entry, mode)
    }

    /**
     * Downloads a week in place without changing the active survey week, so
     * several weeks can be downloaded in a row from the same list.
     */
    fun downloadWeek(entry: SurveyWeekCatalogEntry) {
        if (_uiState.value.isSyncing) {
            return
        }

        val catalog = _uiState.value.catalog
        val mode = if (WeekPickerSelectionPolicy.isLatestCatalogEntry(catalog, entry)) {
            SurveyWeekSelectionMode.LATEST
        } else {
            SurveyWeekSelectionMode.SPECIFIC
        }
        launchSync(entry = entry, selectionMode = mode, persistSelection = false)
    }

    private fun selectWeek(
        entry: SurveyWeekCatalogEntry,
        selectionMode: SurveyWeekSelectionMode,
    ) {
        launchSync(entry = entry, selectionMode = selectionMode, persistSelection = true)
    }

    private fun launchSync(
        entry: SurveyWeekCatalogEntry,
        selectionMode: SurveyWeekSelectionMode,
        persistSelection: Boolean,
    ) {
        if (_uiState.value.isSyncing || syncJob?.isActive == true) {
            return
        }

        // B-BR-FIRST-01: a week chosen here replaces the first download, running or failed.
        if (persistSelection) firstSurvey?.cancel()
        syncJob = viewModelScope.launch {
            _uiState.update {
                it.copy(
                    isSyncing = true,
                    syncError = null,
                    pendingWeekSelection = entry,
                    pendingSelectionMode = selectionMode,
                    pendingDownloadOnly = !persistSelection,
                )
            }

            try {
                if (persistSelection) {
                    when (
                        val result = selectWeekAndSyncUseCase(
                            catalogEntry = entry,
                            selectionMode = selectionMode,
                        )
                    ) {
                        is SelectWeekAndSyncResult.Failed -> handleSyncFailed(result.error)
                        is SelectWeekAndSyncResult.Success -> {
                            ensureActive()
                            val completion = completeOnboardingUseCase?.completeAfterSync(result.syncResult, entry.surveyWeek)
                            ensureActive()
                            if (completion == CompleteOnboardingResult.NotReady || completion == CompleteOnboardingResult.Skipped) {
                                handleSyncFailed(result.syncResult.error ?: AppError.SyncNetworkError)
                                return@launch
                            }
                            refreshDownloadedWeeks(result.syncResult.outcome)
                            navigationChannel.send(WeekPickerNavigation.Completed)
                        }
                    }
                } else {
                    when (val result = downloadSurveyWeekUseCase(catalogEntry = entry)) {
                        is DownloadSurveyWeekResult.Failed -> handleSyncFailed(result.error)
                        is DownloadSurveyWeekResult.Success -> {
                            refreshDownloadedWeeks(result.syncResult.outcome)
                        }
                    }
                }
            } catch (cancelled: CancellationException) {
                // Cancellation of this picker propagates. An interrupted dependency can be retried.
                ensureActive()
                handleSyncFailed(AppError.SyncNetworkError)
            } catch (error: IOException) {
                handleSyncFailed(AppErrorResolver.fromThrowable(error))
            } finally {
                syncJob = null
                _uiState.update { if (it.isSyncing) it.clearPending() else it }
            }
        }
    }

    private fun WeekPickerUiState.clearPending() = copy(
        isSyncing = false,
        syncError = null,
        pendingWeekSelection = null,
        pendingSelectionMode = null,
        pendingDownloadOnly = false,
    )

    private suspend fun handleSyncFailed(error: AppError) {
        currentCoroutineContext().ensureActive()
        _uiState.update { it.copy(isSyncing = false, syncError = error) }
    }

    private suspend fun refreshDownloadedWeeks(outcome: SyncJobOutcome) {
        // The weekly sync publisher already scheduled evaluation for new imports.
        if (outcome == SyncJobOutcome.NO_NEW_DATA) syncWorkScheduler?.tryEnqueuePriceDropEvaluation()
        val downloadedWeeks = runCatching { getDownloadedSurveyWeeksUseCase() }
            .getOrDefault(_uiState.value.downloadedWeeks)
        currentCoroutineContext().ensureActive()
        _uiState.update { it.copy(downloadedWeeks = downloadedWeeks) }
    }
}
