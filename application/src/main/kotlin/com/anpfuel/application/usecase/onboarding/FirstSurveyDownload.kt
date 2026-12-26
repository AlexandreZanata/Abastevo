package com.anpfuel.application.usecase.onboarding

import com.anpfuel.application.error.AppError
import com.anpfuel.application.error.AppErrorResolver
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

enum class FirstSurveyPhase {
    /** Nothing was asked for, or the driver skipped it. */
    IDLE,
    DISCOVERING,

    /** BR-018: automatic updates are off, so nothing downloads before a week is chosen. */
    NEEDS_CHOICE,
    IMPORTING,
    READY,
    FAILED,
}

data class FirstSurveyState(
    val phase: FirstSurveyPhase = FirstSurveyPhase.IDLE,
    val catalog: List<SurveyWeekCatalogEntry> = emptyList(),
    val selected: SurveyWeekCatalogEntry? = null,
    val selectionMode: SurveyWeekSelectionMode = SurveyWeekSelectionMode.LATEST,
    val error: AppError? = null,
) {
    val isRunning: Boolean
        get() = phase == FirstSurveyPhase.DISCOVERING || phase == FirstSurveyPhase.IMPORTING

    /** A city waits for these phases instead of being saved against another week. */
    val holdsCityChoice: Boolean
        get() = isRunning || phase == FirstSurveyPhase.FAILED
}

/**
 * UC-002, BR-020 — Downloads the first survey while the driver chooses a city.
 *
 * It lives longer than any screen on purpose: the first city picker opens over
 * Home with onboarding already removed (BUC-NAV-05). One survey is downloaded at
 * a time, and a week chosen by the driver replaces the one in progress.
 */
class FirstSurveyDownload(
    private val discoverSurveyWeekCatalogUseCase: DiscoverSurveyWeekCatalogUseCase,
    private val onboardingSelectWeekAndSyncUseCase: OnboardingSelectWeekAndSyncUseCase,
    private val userPreferencesRepository: UserPreferencesRepository,
    private val scope: CoroutineScope,
) {
    private val _state = MutableStateFlow(FirstSurveyState())
    val state: StateFlow<FirstSurveyState> = _state.asStateFlow()

    private var job: Job? = null
    private var generation = 0

    /** Finds the newest survey and downloads it. Drops whatever an earlier first run left. */
    fun start() = replaceWith(FirstSurveyState(FirstSurveyPhase.DISCOVERING)) { publish ->
        when (val outcome = discoverSurveyWeekCatalogUseCase()) {
            is DiscoverSurveyWeekCatalogOutcome.Failure ->
                publish(FirstSurveyState(FirstSurveyPhase.FAILED, error = outcome.error))

            is DiscoverSurveyWeekCatalogOutcome.Success -> {
                // The first screen shows averages, so a week that has only the stations cannot be the first one.
                val catalog = outcome.catalog.filter { it.summaryUrl != null }
                val found = FirstSurveyState(FirstSurveyPhase.NEEDS_CHOICE, catalog = catalog)
                when {
                    catalog.isEmpty() -> publish(found.failed(AppError.SyncParseError))
                    userPreferencesRepository.getPreferences().autoDownloadLatestWeek ->
                        importWeek(found.importing(catalog.first(), SurveyWeekSelectionMode.LATEST), publish)
                    else -> publish(found)
                }
            }
        }
    }

    /** Downloads [entry] instead. Choosing the week already in hand changes nothing. */
    fun select(entry: SurveyWeekCatalogEntry) {
        val current = state.value
        if (entry !in current.catalog) return
        if (entry == current.selected && current.phase != FirstSurveyPhase.FAILED) return
        val mode = if (entry == current.catalog.first()) SurveyWeekSelectionMode.LATEST else SurveyWeekSelectionMode.SPECIFIC
        val next = current.importing(entry, mode)
        replaceWith(next) { publish -> importWeek(next, publish) }
    }

    /** Repeats the same week, or the catalog request when no week was known yet. */
    fun retry() {
        val current = state.value
        if (current.phase != FirstSurveyPhase.FAILED) return
        val selected = current.selected ?: return start()
        val next = current.importing(selected, current.selectionMode)
        replaceWith(next) { publish -> importWeek(next, publish) }
    }

    /** Skipping, or choosing a week elsewhere, ends the first download without recording an import. */
    fun cancel() {
        synchronized(this) {
            generation++
            job?.cancel()
            _state.value = FirstSurveyState()
        }
    }

    suspend fun awaitSettled(): FirstSurveyState = state.first { !it.isRunning }

    private suspend fun importWeek(target: FirstSurveyState, publish: (FirstSurveyState) -> Unit) {
        publish(target)
        val result = onboardingSelectWeekAndSyncUseCase(
            catalogEntry = checkNotNull(target.selected),
            selectionMode = target.selectionMode,
        )
        publish(
            when (result) {
                is OnboardingSelectWeekAndSyncResult.SyncFailed -> target.failed(result.error)
                is OnboardingSelectWeekAndSyncResult.Completed -> when (result.onboardingResult) {
                    CompleteOnboardingResult.Completed,
                    CompleteOnboardingResult.AlreadyCompleted,
                    -> target.copy(phase = FirstSurveyPhase.READY)

                    CompleteOnboardingResult.NotReady,
                    CompleteOnboardingResult.Skipped,
                    -> target.failed(result.syncResult.error ?: AppError.SyncNetworkError)
                }
            },
        )
    }

    private fun replaceWith(
        initial: FirstSurveyState,
        block: suspend (publish: (FirstSurveyState) -> Unit) -> Unit,
    ) {
        synchronized(this) {
            val previous = job
            val ticket = ++generation
            previous?.cancel()
            _state.value = initial
            job = scope.launch {
                // The replaced week must be finished with before another one is written.
                previous?.cancelAndJoin()
                try {
                    block { next -> publishIfCurrent(ticket, next) }
                } catch (cancelled: CancellationException) {
                    // Our own cancellation propagates; an interrupted dependency can be retried.
                    currentCoroutineContext().ensureActive()
                    publishIfCurrent(ticket, state.value.failed(AppError.SyncNetworkError))
                } catch (error: Exception) {
                    publishIfCurrent(ticket, state.value.failed(AppErrorResolver.fromThrowable(error)))
                }
            }
        }
    }

    private fun publishIfCurrent(ticket: Int, next: FirstSurveyState) {
        synchronized(this) { if (ticket == generation) _state.value = next }
    }

    private fun FirstSurveyState.importing(entry: SurveyWeekCatalogEntry, mode: SurveyWeekSelectionMode) =
        copy(phase = FirstSurveyPhase.IMPORTING, selected = entry, selectionMode = mode, error = null)

    private fun FirstSurveyState.failed(reason: AppError) =
        copy(phase = FirstSurveyPhase.FAILED, error = reason)
}
