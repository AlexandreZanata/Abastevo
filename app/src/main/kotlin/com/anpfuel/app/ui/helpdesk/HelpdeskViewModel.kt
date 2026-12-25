package com.anpfuel.app.ui.helpdesk

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import com.anpfuel.domain.helpdesk.HelpdeskWebCode
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** The single-use code for the computer; it is only kept while it is on the screen. */
data class ComputerCodeState(
    val loading: Boolean = false,
    val code: HelpdeskWebCode? = null,
    val error: HelpdeskError? = null,
)

data class HelpdeskListState(
    val loading: Boolean = true,
    /** The server has answered the list for this account. */
    val answered: Boolean = false,
    val signedOut: Boolean = false,
    val items: List<HelpdeskReportSummary> = emptyList(),
    val nextCursor: String? = null,
    val openCount: Int = 0,
    val openLimit: Int = 0,
    val loadingMore: Boolean = false,
    val error: HelpdeskError? = null,
    val computer: ComputerCodeState? = null,
) {
    val atOpenLimit: Boolean get() = openLimit > 0 && openCount >= openLimit

    /**
     * A new report is offered only while the server answers for the reports, so that nobody writes one
     * that it would refuse: they may be switched off or out of reach.
     */
    val offersNewReport: Boolean get() = answered && !signedOut && error == null
}

/** The person's reports (B-BR-HELP-01) and the code to answer them on a computer (B-BR-HELP-08). */
@HiltViewModel
class HelpdeskViewModel @Inject constructor(
    private val gateway: HelpdeskGateway,
    private val drafts: HelpdeskDrafts,
) : ViewModel() {

    private val _state = MutableStateFlow(HelpdeskListState())
    val state: StateFlow<HelpdeskListState> = _state.asStateFlow()
    private var loading: Job? = null
    private var code: Job? = null
    private var listedFor: String? = null

    fun refresh() {
        loading?.cancel()
        loading = viewModelScope.launch {
            val account = drafts.keepForCurrentAccount()
            if (account != listedFor) {
                // Another account never sees this one's reports or its code for the computer.
                code?.cancel()
                _state.value = HelpdeskListState()
                listedFor = account
            }
            _state.update { it.copy(loading = it.items.isEmpty(), loadingMore = false, error = null) }
            try {
                val page = gateway.reports(null)
                _state.update {
                    it.copy(
                        loading = false,
                        answered = true,
                        signedOut = false,
                        items = page.items,
                        nextCursor = page.nextCursor,
                        openCount = page.openCount,
                        openLimit = page.openLimit,
                    )
                }
            } catch (failure: HelpdeskException) {
                if (failure.error == HelpdeskError.SIGNED_OUT) {
                    _state.value = HelpdeskListState(loading = false, signedOut = true)
                } else {
                    _state.update { it.copy(loading = false, signedOut = false, error = failure.error) }
                }
            }
        }
    }

    fun loadMore() {
        val cursor = _state.value.nextCursor ?: return
        if (_state.value.loadingMore || _state.value.loading) return
        loading = viewModelScope.launch {
            _state.update { it.copy(loadingMore = true, error = null) }
            try {
                val page = gateway.reports(cursor)
                _state.update { state ->
                    state.copy(
                        loadingMore = false,
                        items = (state.items + page.items).distinctBy { it.id },
                        nextCursor = page.nextCursor,
                        openCount = page.openCount,
                        openLimit = page.openLimit,
                    )
                }
            } catch (failure: HelpdeskException) {
                _state.update { it.copy(loadingMore = false, error = failure.error) }
            }
        }
    }

    fun requestComputerCode() {
        if (_state.value.computer?.loading == true) return
        _state.update { it.copy(computer = ComputerCodeState(loading = true)) }
        code = viewModelScope.launch {
            val result = try {
                ComputerCodeState(code = gateway.webCode())
            } catch (failure: HelpdeskException) {
                ComputerCodeState(error = failure.error)
            }
            _state.update { it.copy(computer = result) }
        }
    }

    fun dismissComputerCode() {
        code?.cancel()
        _state.update { it.copy(computer = null) }
    }
}
