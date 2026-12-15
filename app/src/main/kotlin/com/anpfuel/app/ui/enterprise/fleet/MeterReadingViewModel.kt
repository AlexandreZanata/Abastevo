package com.anpfuel.app.ui.enterprise.fleet

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.fleet.MeterReadingFlow
import com.anpfuel.application.enterprise.sync.EnterpriseDeliveryActivity
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.fleet.EnterpriseAssetChoice
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import javax.inject.Named
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch

/** Readings taken apart from a trip (EDR-405); gestures carry the epoch and generation they rendered. */
@HiltViewModel
class MeterReadingViewModel @Inject constructor(
    private val flow: MeterReadingFlow,
    @Named("enterpriseConnectivity") private val network: NetworkConnectivityGateway,
    private val fence: EnterpriseSessionFence,
    activity: EnterpriseDeliveryActivity,
) : ViewModel() {
    val state = flow.state
    private val connected = MutableStateFlow(false)
    @Volatile private var closed = false

    init {
        viewModelScope.launch { network.observeIsConnected().catch { emit(false) }.collect { connected.value = it } }
        viewModelScope.launch { fence.epochs.collect { flow.invalidateIfStale() } }
        // A finished delivery may have stored new receipts: re-read the protected queue (local only).
        viewModelScope.launch {
            activity.changes.drop(1).collect {
                val current = state.value
                if (!closed && current.context != null && !current.busy && current.epoch == fence.epoch) flow.reload(fence.epoch, current.generation)
            }
        }
    }

    private fun action(renderedEpoch: Long, generation: Long, online: Boolean = false, work: suspend () -> Unit) {
        val current = state.value
        if (closed || renderedEpoch != fence.epoch || generation != current.generation || current.epoch != renderedEpoch || current.busy ||
            online && !connected.value) return
        viewModelScope.launch { if (!closed) work() }
    }

    /** Reads the protected readings of the selected organization; never a network call. */
    fun open(context: EnterpriseContextSummary, renderedEpoch: Long) {
        if (closed || renderedEpoch != fence.epoch) return
        viewModelScope.launch { flow.open(context, renderedEpoch) }
    }
    fun record(choice: EnterpriseAssetChoice, meterId: String, raw: String, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.record(choice, meterId, raw, renderedEpoch, generation) }
    fun sendNow(renderedEpoch: Long, generation: Long) = action(renderedEpoch, generation, online = true) { flow.sendNow(renderedEpoch, generation) }
    fun withdraw() { if (!closed) flow.withdraw() }
    fun invalidateIfStale() { if (!closed) flow.invalidateIfStale() }

    override fun onCleared() {
        closed = true
        flow.close()
        super.onCleared()
    }
}
