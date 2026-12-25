package com.anpfuel.app.ui.profile

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * B-BR-HELP-01 — Perfil offers help reports only after the server answered for this account: the operator can turn them
 * off, and an entry that leads to an error helps nobody. One answer is enough; without one it asks again later.
 */
@HiltViewModel
class HelpdeskEntryViewModel @Inject constructor(
    private val gateway: HelpdeskGateway,
    private val sessions: AuthSessionStore,
) : ViewModel() {

    private val _open = MutableStateFlow(false)
    val open: StateFlow<Boolean> = _open.asStateFlow()

    private var accountId: String? = null
    private var question: Job? = null
    private var refusedAtMillis: Long? = null

    fun refresh(nowMillis: Long = System.currentTimeMillis()) {
        val account = sessions.load()?.accountId
        if (account != accountId) {
            accountId = account
            question?.cancel()
            refusedAtMillis = null
            _open.value = false
        }
        if (account == null || _open.value || question?.isActive == true) return
        refusedAtMillis?.let { if (nowMillis - it in 0 until ASK_AGAIN_MILLIS) return }
        question = viewModelScope.launch {
            try {
                gateway.reports(null)
                if (sessions.load()?.accountId == account) _open.value = true
            } catch (_: HelpdeskException) {
                refusedAtMillis = nowMillis
            }
        }
    }

    private companion object {
        const val ASK_AGAIN_MILLIS = 10 * 60_000L
    }
}
