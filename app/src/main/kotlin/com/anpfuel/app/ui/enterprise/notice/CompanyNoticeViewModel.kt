package com.anpfuel.app.ui.enterprise.notice

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.port.NetworkConnectivityGateway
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
    private val mutableConnected = MutableStateFlow(false)
    val connected = mutableConnected.asStateFlow()
    @Volatile private var closed = false

    init {
        viewModelScope.launch { network.observeIsConnected().catch { emit(false) }.collect { mutableConnected.value = it } }
        viewModelScope.launch { fence.epochs.collect { flow.invalidateIfStale() } }
    }

    fun open(context: EnterpriseContextSummary, renderedEpoch: Long) {
        if (closed || renderedEpoch != fence.epoch) return
        viewModelScope.launch {
            val online = runCatching { network.observeIsConnected().first() }.getOrDefault(false)
            if (!closed) flow.open(context, online, renderedEpoch)
        }
    }
    fun refresh(unreadOnly: Boolean, renderedEpoch: Long, generation: Long) = online(renderedEpoch, generation) { flow.refresh(unreadOnly, renderedEpoch, generation) }
    fun more(renderedEpoch: Long, generation: Long) = online(renderedEpoch, generation) { flow.more(renderedEpoch, generation) }
    fun markRead(notice: String, renderedEpoch: Long, generation: Long) = online(renderedEpoch, generation) { flow.markRead(notice, renderedEpoch, generation) }

    private fun online(renderedEpoch: Long, generation: Long, work: suspend () -> Unit) {
        fun current() = !closed && connected.value && renderedEpoch == fence.epoch && generation == state.value.generation && !state.value.busy
        if (current()) viewModelScope.launch { if (current()) work() }
    }
    fun withdraw() { if (!closed) flow.withdraw() }
    fun invalidateIfStale() { if (!closed) flow.invalidateIfStale() }

    override fun onCleared() {
        closed = true
        flow.close()
        super.onCleared()
    }
}
