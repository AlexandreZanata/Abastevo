package com.anpfuel.app.ui.helpdesk

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskNewReport
import com.anpfuel.domain.helpdesk.HelpdeskRules
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** What travels with a report about this phone and app (B-BR-HELP-02). */
fun interface HelpdeskDeviceInfo {
    fun diagnostics(): HelpdeskDiagnostics
}

fun HelpdeskDraftState.readyToOpen(): Boolean =
    category != null && HelpdeskRules.isSubject(subject) && HelpdeskRules.isBody(body) && !busy

@HiltViewModel
class HelpdeskNewReportViewModel @Inject constructor(
    private val gateway: HelpdeskGateway,
    files: HelpdeskAttachmentFiles,
    uploader: UploadHelpdeskAttachment,
    private val drafts: HelpdeskDrafts,
    device: HelpdeskDeviceInfo,
) : ViewModel() {

    /** Shown before sending and sent unchanged. */
    val diagnostics: HelpdeskDiagnostics = device.diagnostics()

    val composer = HelpdeskComposer(drafts.of(HelpdeskTargets.NEW), files, uploader, viewModelScope)
    val draft: StateFlow<HelpdeskDraftState> = composer.draft.asStateFlow()

    private val _opened = MutableStateFlow<String?>(null)

    /** The report just opened, until the screen has moved to it. */
    val opened: StateFlow<String?> = _opened.asStateFlow()

    init {
        resume()
    }

    /** The screen is shown again, maybe after signing in as somebody else. */
    fun resume() {
        viewModelScope.launch { drafts.keepForCurrentAccount() }
    }

    fun choose(category: HelpdeskCategory) = composer.draft.update { it.copy(category = category, problem = null) }

    fun editSubject(text: String) = composer.draft.update {
        it.copy(subject = HelpdeskRules.clip(text.replace('\n', ' '), HelpdeskRules.MAX_SUBJECT), problem = null)
    }

    fun editBody(text: String) = composer.draft.update {
        it.copy(body = HelpdeskRules.clip(text, HelpdeskRules.MAX_BODY), problem = null)
    }

    fun send() {
        if (!composer.draft.value.readyToOpen()) return
        val round = drafts.round
        composer.draft.update { it.copy(sending = true, problem = null) }
        viewModelScope.launch {
            try {
                val fileIds = composer.upload { drafts.unchangedSince(round) } ?: return@launch
                val state = composer.draft.value
                val category = checkNotNull(state.category)
                val subject = HelpdeskRules.cleanSubject(state.subject)
                val body = HelpdeskRules.cleanBody(state.body)
                val prepared = state.tokenFor(listOf(category.name, subject, body) + fileIds)
                composer.draft.value = prepared
                val report = gateway.open(
                    HelpdeskNewReport(checkNotNull(prepared.sendToken), category, subject, body, diagnostics, fileIds),
                )
                composer.sent()
                _opened.value = report.summary.id
            } catch (error: HelpdeskException) {
                // A draft dropped meanwhile has no file and no message to report about.
                if (drafts.round == round) composer.failed(error)
            } finally {
                composer.settle()
            }
        }
    }

    fun openedHandled() {
        _opened.value = null
    }
}
