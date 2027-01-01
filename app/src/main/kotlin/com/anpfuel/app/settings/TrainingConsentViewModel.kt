package com.anpfuel.app.settings

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.privacy.TrainingConsentCaller
import com.anpfuel.application.usecase.privacy.TrainingConsentOutcome
import com.anpfuel.application.usecase.privacy.TrainingConsentUseCase
import com.anpfuel.domain.repository.TrainingConsentPurpose
import com.anpfuel.domain.repository.TrainingConsentRejectKind
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * CS11B training-consent settings state (B-BR-CS06, BUC-CS05).
 *
 * Guests see [TrainingConsentUiState.Guest] with the free-login explanation and no
 * network IO. [prepare] syncs any pending offline revocation first
 * and then renders the exact server state; the toggle grants (ON)
 * or revokes (OFF) and reloads the server state so the switch never
 * shows a claim the server does not hold. A second tap while
 * [TrainingConsentUiState.Updating] is ignored (single flight).
 * UI decisions are serialized on Main; IO returns to that dispatcher before
 * generation checks. Account changes/logout and newer refreshes invalidate
 * earlier results, including old update completion/single-flight release.
 * Pending states stay explicit with [retry]; terminal rejection
 * carries a fixed kind label and a sanitized message. Repeat
 * foreground entries within [STATUS_CACHE_TTL_MILLIS] reuse the last
 * confirmed server snapshot instead of polling again (429 guard);
 * decisions, retry and non-Content states always hit the network.
 */
sealed interface TrainingConsentUiState {
    data object Guest : TrainingConsentUiState
    data object Loading : TrainingConsentUiState
    data class Content(
        val granted: Boolean,
        val state: String?,
        val termsVersion: String?,
        val termsDigest: String?,
        val revision: Long,
        val pendingRevocation: Boolean,
        val needsRegrant: Boolean,
        /** Server decision instant (RFC 3339); shown with the terms version when granted. */
        val decidedAt: String? = null,
        val purpose: TrainingConsentPurpose? = null,
    ) : TrainingConsentUiState
    data object Updating : TrainingConsentUiState
    data object Offline : TrainingConsentUiState
    data object Pending : TrainingConsentUiState
    data class Rejected(
        val kind: TrainingConsentRejectKind,
        val message: String,
    ) : TrainingConsentUiState
}

@HiltViewModel
class TrainingConsentViewModel @Inject constructor(
    private val useCase: TrainingConsentUseCase,
) : ViewModel() {

    /** Test seam for the IO context (unit tests inject the test dispatcher). */
    internal var ioDispatcher: kotlinx.coroutines.CoroutineDispatcher =
        kotlinx.coroutines.Dispatchers.IO

    /** Test seam for the status-snapshot clock (unit tests control time). */
    internal var clock: () -> Long = System::currentTimeMillis

    private var cachedCaller: TrainingConsentCaller? = null
    private var cachedAtMillis: Long = 0

    private val _state =
        MutableStateFlow<TrainingConsentUiState>(TrainingConsentUiState.Loading)
    val state: StateFlow<TrainingConsentUiState> = _state.asStateFlow()

    private val _preparedCaller = MutableStateFlow<TrainingConsentCaller?>(null)
    internal val preparedCaller = _preparedCaller.asStateFlow()
    private val caller get() = _preparedCaller.value
    private var updating = false
    private var revoking = false
    private var generation = 0L

    fun prepare(accountId: String, scope: com.anpfuel.domain.model.ContributionScope? = null) {
        generation += 1
        updating = false
        revoking = false
        if (accountId.isBlank()) {
            cachedCaller = null
            _state.value = TrainingConsentUiState.Guest
            _preparedCaller.value = null
            return
        }
        val next = TrainingConsentCaller(accountId, scope)
        if (next == cachedCaller && _state.value is TrainingConsentUiState.Content &&
            clock() - cachedAtMillis < STATUS_CACHE_TTL_MILLIS) {
            _preparedCaller.value = next
            return
        }
        cachedCaller = null
        _state.value = TrainingConsentUiState.Loading
        _preparedCaller.value = next
        refresh()
    }

    fun refresh() {
        val current = caller ?: return
        if (_state.value is TrainingConsentUiState.Updating) return
        val request = ++generation
        _state.value = TrainingConsentUiState.Loading
        viewModelScope.launch {
            val outcome = withContext(ioDispatcher) { useCase.syncPending(current) }
            if (generation != request) return@launch
            val next = when (outcome) {
                is TrainingConsentOutcome.Guest ->
                    TrainingConsentUiState.Guest
                is TrainingConsentOutcome.Offline ->
                    TrainingConsentUiState.Offline
                is TrainingConsentOutcome.RevocationPending ->
                    TrainingConsentUiState.Pending
                is TrainingConsentOutcome.Status ->
                    contentOf(outcome.status.granted, outcome.status.state,
                        outcome.status.termsVersion, outcome.status.termsDigest,
                        outcome.status.revision, outcome.pendingRevocation,
                        outcome.status.needsRegrant, outcome.status.decidedAt, outcome.status.purpose)
                is TrainingConsentOutcome.Granted ->
                    contentOf(true, outcome.receipt.state, outcome.receipt.termsVersion,
                        null, outcome.receipt.revision, false, false, purpose = outcome.receipt.purpose)
                is TrainingConsentOutcome.Revoked ->
                    contentOf(false, outcome.receipt.state, outcome.receipt.termsVersion,
                        null, outcome.receipt.revision, false, false, purpose = outcome.receipt.purpose)
                is TrainingConsentOutcome.Rejected ->
                    TrainingConsentUiState.Rejected(outcome.kind, outcome.message)
            }
            if (next is TrainingConsentUiState.Content) {
                cachedCaller = current
                cachedAtMillis = clock()
            } else {
                cachedCaller = null
            }
            _state.value = next
        }
    }

    fun setEnabled(enabled: Boolean, termsVersion: String, termsDigest: String) {
        val current = caller ?: return
        if (updating && (enabled || revoking)) return
        val request = ++generation
        updating = true
        revoking = !enabled
        _state.value = TrainingConsentUiState.Updating
        viewModelScope.launch {
            try {
                val outcome = withContext(ioDispatcher) {
                    if (enabled) useCase.grant(current, termsVersion, termsDigest)
                    else useCase.revoke(current)
                }
                if (generation != request) return@launch
                val next = when (outcome) {
                    is TrainingConsentOutcome.Guest ->
                        TrainingConsentUiState.Guest
                    is TrainingConsentOutcome.Offline ->
                        TrainingConsentUiState.Offline
                    is TrainingConsentOutcome.RevocationPending ->
                        TrainingConsentUiState.Pending
                    is TrainingConsentOutcome.Granted,
                    is TrainingConsentOutcome.Revoked,
                    is TrainingConsentOutcome.Status,
                    -> withContext(ioDispatcher) { reload(current) }
                    is TrainingConsentOutcome.Rejected ->
                        TrainingConsentUiState.Rejected(outcome.kind, outcome.message)
                }
                if (generation == request) {
                    if (next is TrainingConsentUiState.Content) {
                        cachedCaller = current
                        cachedAtMillis = clock()
                    } else {
                        cachedCaller = null
                    }
                    _state.value = next
                }
            } finally {
                if (generation == request) { updating = false; revoking = false }
            }
        }
    }

    fun retry() {
        refresh()
    }

    private suspend fun reload(current: TrainingConsentCaller): TrainingConsentUiState {
        return when (val outcome = useCase.syncPending(current)) {
            is TrainingConsentOutcome.Status ->
                contentOf(outcome.status.granted, outcome.status.state,
                    outcome.status.termsVersion, outcome.status.termsDigest,
                    outcome.status.revision, outcome.pendingRevocation,
                    outcome.status.needsRegrant, outcome.status.decidedAt, outcome.status.purpose)
            is TrainingConsentOutcome.Offline ->
                TrainingConsentUiState.Offline
            is TrainingConsentOutcome.RevocationPending ->
                TrainingConsentUiState.Pending
            is TrainingConsentOutcome.Rejected ->
                TrainingConsentUiState.Rejected(outcome.kind, outcome.message)
            else ->
                TrainingConsentUiState.Rejected(
                    TrainingConsentRejectKind.TRANSPORT,
                    "consent update failed",
                )
        }
    }

    private fun contentOf(
        granted: Boolean,
        state: String?,
        termsVersion: String?,
        termsDigest: String?,
        revision: Long,
        pendingRevocation: Boolean,
        needsRegrant: Boolean,
        decidedAt: String? = null,
        purpose: TrainingConsentPurpose? = null,
    ) = TrainingConsentUiState.Content(
        granted = granted,
        state = state,
        termsVersion = termsVersion,
        termsDigest = termsDigest,
        revision = revision,
        pendingRevocation = pendingRevocation,
        needsRegrant = needsRegrant,
        decidedAt = decidedAt,
        purpose = purpose,
    )

    companion object {
        /** Repeat foreground entries reuse the confirmed snapshot within this window. */
        const val STATUS_CACHE_TTL_MILLIS = 60_000L
    }
}
