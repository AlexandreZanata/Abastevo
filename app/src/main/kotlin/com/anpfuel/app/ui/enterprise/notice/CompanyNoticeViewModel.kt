package com.anpfuel.app.ui.enterprise.notice

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision.Record
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import javax.inject.Named
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

/** B-BR-EMP-844: presentation owner of the own notices; a gesture carries the epoch and generation that it rendered. */
@HiltViewModel
class CompanyNoticeViewModel @Inject constructor(
    private val flow: CompanyNoticeFlow,
    @Named("enterpriseConnectivity") private val network: NetworkConnectivityGateway,
    private val fence: EnterpriseSessionFence,
) : ViewModel() {
    val state = flow.state
    val returnsEnabled get() = flow.returnsEnabled
    private val mutableConnected = MutableStateFlow(false)
    val connected = mutableConnected.asStateFlow()
    @Volatile private var closed = false

    private var opening = 0L

    init {
        viewModelScope.launch { network.observeIsConnected().catch { emit(false) }.collect { mutableConnected.value = it } }
        viewModelScope.launch { fence.epochs.collect { flow.invalidateIfStale() } }
    }

    suspend fun badge(context: EnterpriseContextSummary, renderedEpoch: Long) {
        if (!closed && renderedEpoch == fence.epoch) flow.badge(context, renderedEpoch)
    }

    fun open(context: EnterpriseContextSummary, renderedEpoch: Long) {
        if (closed || renderedEpoch != fence.epoch) return
        // A cancelled menu count can change the flow generation while this opening checks connectivity.
        val initial = ++opening
        val background = fence.backgroundEpoch
        viewModelScope.launch {
            val online = runCatching { network.observeIsConnected().first() }.getOrDefault(false)
            if (!closed && opening == initial && fence.epoch == renderedEpoch && fence.backgroundEpoch == background) {
                flow.open(context, online, renderedEpoch)
            }
        }
    }
    fun refresh(unreadOnly: Boolean, renderedEpoch: Long, generation: Long) = online(renderedEpoch, generation) { flow.refresh(unreadOnly, renderedEpoch, generation) }
    fun more(renderedEpoch: Long, generation: Long) = online(renderedEpoch, generation) { flow.more(renderedEpoch, generation) }
    fun markRead(notice: String, renderedEpoch: Long, generation: Long) = online(renderedEpoch, generation) { flow.markRead(notice, renderedEpoch, generation) }

    fun returns(kind: Record, notice: String?, more: Boolean, renderedEpoch: Long, generation: Long) =
        online(renderedEpoch, generation) { flow.returns(kind, notice, more, renderedEpoch, generation) }
    fun review(id: String, renderedEpoch: Long, generation: Long) =
        online(renderedEpoch, generation) { flow.review(id, renderedEpoch, generation) }

    private fun online(renderedEpoch: Long, generation: Long, work: suspend () -> Unit) {
        fun current() = !closed && connected.value && renderedEpoch == fence.epoch && generation == state.value.generation && !state.value.busy
        if (current()) viewModelScope.launch { if (current()) work() }
    }
    fun withdraw() { opening++; if (!closed) flow.withdraw() }
    fun invalidateIfStale() { if (!closed) flow.invalidateIfStale() }

    override fun onCleared() {
        closed = true
        flow.close()
        super.onCleared()
    }
}
