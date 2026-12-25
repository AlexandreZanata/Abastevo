package com.anpfuel.app.ui.profile

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** The last answer of the server for one account. It outlives Perfil, whose view model ends at every change of tab. */
@Singleton
class HelpdeskEntryAnswers @Inject constructor() {
    internal var accountId: String? = null
    internal var open = false
    internal var refusedAtMillis: Long? = null

    internal fun startOver(account: String?) {
        accountId = account
        open = false
        refusedAtMillis = null
    }
}

/**
 * B-BR-HELP-01 — Perfil offers help reports only after the server answered for this account: the operator can turn them
 * off, and an entry that leads to an error helps nobody. One answer is enough; without one it asks again later.
 */
@HiltViewModel
class HelpdeskEntryViewModel @Inject constructor(
    private val gateway: HelpdeskGateway,
    private val sessions: AuthSessionStore,
    private val answers: HelpdeskEntryAnswers,
) : ViewModel() {

    private val _open = MutableStateFlow(false)
    val open: StateFlow<Boolean> = _open.asStateFlow()

    private var question: Job? = null

    fun refresh(nowMillis: Long = System.currentTimeMillis()) {
        val account = sessions.load()?.accountId
        if (account != answers.accountId) {
            question?.cancel()
            answers.startOver(account)
        }
        _open.value = answers.open
        if (account == null || answers.open || question?.isActive == true) return
        answers.refusedAtMillis?.let { if (nowMillis - it in 0 until ASK_AGAIN_MILLIS) return }
        question = viewModelScope.launch {
            val accepted = try {
                gateway.reports(null)
                true
            } catch (_: HelpdeskException) {
                false
            }
            if (sessions.load()?.accountId != account) return@launch
            if (accepted) answers.open = true else answers.refusedAtMillis = nowMillis
            _open.value = accepted
        }
    }

    private companion object {
        const val ASK_AGAIN_MILLIS = 10 * 60_000L
    }
}
