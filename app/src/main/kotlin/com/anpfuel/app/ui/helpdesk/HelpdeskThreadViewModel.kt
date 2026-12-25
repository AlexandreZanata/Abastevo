package com.anpfuel.app.ui.helpdesk

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.navigation.Routes
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskReply
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A file of the report being looked at; [path] is null while it downloads. */
data class HelpdeskViewing(val kind: HelpdeskFileKind, val path: String? = null, val failed: Boolean = false)

data class HelpdeskThreadState(
    val loading: Boolean = true,
    val report: HelpdeskReport? = null,
    val error: HelpdeskError? = null,
    val closing: Boolean = false,
    val viewing: HelpdeskViewing? = null,
) {
    val closed: Boolean get() = report?.summary?.status == HelpdeskStatus.CLOSED

    val fileCount: Int get() = report?.messages?.sumOf { it.files.size } ?: 0
}

/** One report with its messages, the reply and the close (B-BR-HELP-06, -07). */
@HiltViewModel
class HelpdeskThreadViewModel @Inject constructor(
    savedState: SavedStateHandle,
    private val gateway: HelpdeskGateway,
    private val files: HelpdeskAttachmentFiles,
    uploader: UploadHelpdeskAttachment,
    private val drafts: HelpdeskDrafts,
) : ViewModel() {

    val reportId: String = checkNotNull(savedState[Routes.HELPDESK_REPORT_ARG])

    private val _state = MutableStateFlow(HelpdeskThreadState())
    val state: StateFlow<HelpdeskThreadState> = _state.asStateFlow()

    val composer = HelpdeskComposer(drafts.of(reportId), files, uploader, viewModelScope) { _state.value.fileCount }
    val draft: StateFlow<HelpdeskDraftState> = composer.draft.asStateFlow()

    private var loading: Job? = null
    private var viewer: Job? = null

    /** The account the report on screen was read for; no other one sees it. */
    private var shownTo: String? = null

    init {
        viewModelScope.launch { drafts.keepForCurrentAccount() }
    }

    fun refresh() {
        loading?.cancel()
        loading = viewModelScope.launch {
            val account = drafts.keepForCurrentAccount()
            if (account != shownTo) takeDown()
            shownTo = account
            _state.update { it.copy(loading = it.report == null, error = null) }
            try {
                show(gateway.read(reportId))
            } catch (failure: HelpdeskException) {
                refused(failure.error)
            }
        }
    }

    fun editReply(text: String) = composer.draft.update {
        it.copy(body = HelpdeskRules.clip(text, HelpdeskRules.MAX_BODY), problem = null)
    }

    fun send() {
        val current = composer.draft.value
        if (_state.value.report == null || _state.value.closed || current.busy || !HelpdeskRules.isBody(current.body)) return
        val round = drafts.round
        composer.draft.update { it.copy(sending = true, problem = null) }
        viewModelScope.launch {
            try {
                val fileIds = composer.upload { drafts.unchangedSince(round) }
                if (fileIds == null) {
                    if (drafts.round != round) refresh()
                    return@launch
                }
                val state = composer.draft.value
                val body = HelpdeskRules.cleanBody(state.body)
                val prepared = state.tokenFor(listOf(body) + fileIds)
                composer.draft.value = prepared
                val report = gateway.reply(reportId, HelpdeskReply(checkNotNull(prepared.sendToken), body, fileIds))
                composer.sent()
                loading?.cancel()
                show(report)
            } catch (error: HelpdeskException) {
                // A draft dropped meanwhile has no file and no message to report about.
                if (drafts.round == round) composer.failed(error)
                // A report closed or gone meanwhile, or a session that ended, has to show as such.
                if (error.error in RELOADS) refresh()
            } finally {
                composer.settle()
            }
        }
    }

    fun close() {
        if (_state.value.closing || _state.value.closed) return
        _state.update { it.copy(closing = true, error = null) }
        viewModelScope.launch {
            try {
                val report = gateway.close(reportId)
                loading?.cancel()
                show(report)
            } catch (failure: HelpdeskException) {
                refused(failure.error)
            } finally {
                _state.update { it.copy(closing = false) }
            }
        }
    }

    fun open(file: HelpdeskFile) {
        if (file.state != HelpdeskFileState.READY) return
        dismissViewer()
        _state.update { it.copy(viewing = HelpdeskViewing(file.kind)) }
        viewer = viewModelScope.launch {
            val viewing = try {
                HelpdeskViewing(file.kind, path = files.download(file) { gateway.download(file.id, it) })
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                HelpdeskViewing(file.kind, failed = true)
            }
            _state.update { it.copy(viewing = viewing) }
        }
    }

    fun dismissViewer() {
        viewer?.cancel()
        val path = _state.value.viewing?.path
        _state.update { it.copy(viewing = null) }
        if (path != null) viewModelScope.launch { files.discard(path) }
    }

    private fun show(report: HelpdeskReport) {
        _state.update { it.copy(loading = false, report = report, error = null) }
    }

    private fun refused(error: HelpdeskError) {
        if (error == HelpdeskError.SIGNED_OUT || error == HelpdeskError.NOT_FOUND) takeDown()
        _state.update { it.copy(loading = false, error = error) }
    }

    private fun takeDown() {
        dismissViewer()
        _state.update { it.copy(report = null) }
    }

    private companion object {
        val RELOADS = setOf(HelpdeskError.CONFLICT, HelpdeskError.NOT_FOUND, HelpdeskError.SIGNED_OUT)
    }
}
