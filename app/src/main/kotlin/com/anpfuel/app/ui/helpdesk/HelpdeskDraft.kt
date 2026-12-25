package com.anpfuel.app.ui.helpdesk

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskAttachmentRefused
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import com.anpfuel.domain.helpdesk.HelpdeskRules
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

enum class DraftFileState { WAITING, SENDING, PROCESSING, SENT, REFUSED }

data class DraftFile(
    /** Names the reservation, so that sending again resumes it. */
    val token: String,
    val attachment: HelpdeskAttachment,
    val state: DraftFileState = DraftFileState.WAITING,
    val fileId: String? = null,
    val sentBytes: Long = 0,
) {
    val percent: Int get() = (sentBytes * 100 / attachment.bytes.coerceAtLeast(1)).toInt().coerceIn(0, 100)
}

/** Why a file was not added or the last send stopped. */
sealed interface DraftProblem {
    data class Rejected(val reason: HelpdeskRefusal) : DraftProblem
    data object FileRefused : DraftProblem
    data object StillProcessing : DraftProblem
    data object TooManyFiles : DraftProblem
    data class Server(val error: HelpdeskError) : DraftProblem
}

/** A report or a reply that was not sent yet. */
data class HelpdeskDraftState(
    val category: HelpdeskCategory? = null,
    val subject: String = "",
    val body: String = "",
    val files: List<DraftFile> = emptyList(),
    val preparing: Boolean = false,
    val sending: Boolean = false,
    val problem: DraftProblem? = null,
    val sendToken: String? = null,
    val sendContent: List<String>? = null,
) {
    val busy: Boolean get() = preparing || sending

    /** The same send token while nothing changed, so a repeated send returns the first result. */
    fun tokenFor(content: List<String>): HelpdeskDraftState =
        if (sendToken != null && sendContent == content) this
        else copy(sendToken = UUID.randomUUID().toString(), sendContent = content)
}

/**
 * Drafts outlive their screens: a person leaves to reproduce a problem or to record it. They stay in
 * memory and are dropped when another account signs in.
 */
@Singleton
class HelpdeskDrafts internal constructor(
    private val sessions: AuthSessionStore,
    private val io: CoroutineDispatcher,
) {
    @Inject constructor(sessions: AuthSessionStore) : this(sessions, Dispatchers.IO)

    private var account: String? = null
    private val drafts = HashMap<String, MutableStateFlow<HelpdeskDraftState>>()

    @Synchronized
    fun of(key: String): MutableStateFlow<HelpdeskDraftState> =
        drafts.getOrPut(key) { MutableStateFlow(HelpdeskDraftState()) }

    suspend fun keepForCurrentAccount() {
        val current = withContext(io) { sessions.load()?.accountId }
        synchronized(this) {
            if (current != account) {
                if (account != null) drafts.values.forEach { it.value = HelpdeskDraftState() }
                account = current
            }
        }
    }
}

/** Adds, removes and uploads the files of one draft (B-BR-HELP-03, -05). */
class HelpdeskComposer(
    val draft: MutableStateFlow<HelpdeskDraftState>,
    private val files: HelpdeskAttachmentFiles,
    private val uploader: UploadHelpdeskAttachment,
    private val scope: CoroutineScope,
    private val alreadyOnReport: () -> Int = { 0 },
) {
    /** How many more files the next message takes. */
    fun room(): Int = minOf(
        HelpdeskRules.MAX_FILES_PER_MESSAGE,
        HelpdeskRules.MAX_FILES_PER_REPORT - alreadyOnReport(),
    ).minus(draft.value.files.size).coerceAtLeast(0)

    fun add(contentUris: List<String>) = prepare(contentUris.map { uri -> suspend { files.prepare(uri) } })

    /** The screen recording this app made, after the person watched it. */
    fun addRecording(path: String) = prepare(listOf(suspend { files.prepareRecording(path) }))

    fun newRecording(): String = files.newRecording()

    /** A recording the person did not want. */
    fun discard(path: String) {
        scope.launch { files.discard(path) }
    }

    fun remove(token: String) {
        val file = draft.value.files.firstOrNull { it.token == token } ?: return
        if (draft.value.sending) return
        draft.update { it.copy(files = it.files - file, problem = null) }
        scope.launch { files.discard(file.attachment.path) }
    }

    private fun prepare(sources: List<suspend () -> HelpdeskAttachment>) {
        if (sources.isEmpty() || draft.value.busy) return
        draft.update { it.copy(preparing = true, problem = null) }
        scope.launch {
            try {
                for (source in sources) {
                    if (room() == 0) {
                        draft.update { it.copy(problem = DraftProblem.TooManyFiles) }
                        break
                    }
                    try {
                        val attachment = source()
                        draft.update { it.copy(files = it.files + DraftFile(UUID.randomUUID().toString(), attachment)) }
                    } catch (cancelled: CancellationException) {
                        throw cancelled
                    } catch (refused: HelpdeskAttachmentRefused) {
                        draft.update { it.copy(problem = DraftProblem.Rejected(refused.reason)) }
                    } catch (_: Exception) {
                        draft.update { it.copy(problem = DraftProblem.Rejected(HelpdeskRefusal.UNREADABLE)) }
                    }
                }
            } finally {
                draft.update { it.copy(preparing = false) }
            }
        }
    }

    /**
     * Sends what the server does not have yet. Null when a refused or unfinished file stops the
     * message, with the reason in the draft; server failures are thrown.
     */
    suspend fun upload(): List<String>? {
        for (file in draft.value.files) {
            if (file.state == DraftFileState.SENT) continue
            if (file.state == DraftFileState.REFUSED) return stopped(DraftProblem.FileRefused)
            change(file.token) { it.copy(state = DraftFileState.SENDING) }
            val result = try {
                uploader(file.attachment, file.token) { progress ->
                    change(file.token) {
                        it.copy(
                            sentBytes = progress.sentBytes,
                            state = if (progress.processing) DraftFileState.PROCESSING else DraftFileState.SENDING,
                        )
                    }
                }
            } catch (error: HelpdeskException) {
                // A reservation the server no longer has is made again under a new name.
                if (error.error == HelpdeskError.NOT_FOUND) change(file.token) { it.restarted() }
                throw error
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                return stopped(DraftProblem.Rejected(HelpdeskRefusal.UNREADABLE))
            }
            when (result.state) {
                HelpdeskFileState.READY -> change(file.token) {
                    it.copy(state = DraftFileState.SENT, fileId = result.id, sentBytes = it.attachment.bytes)
                }
                HelpdeskFileState.REFUSED -> {
                    change(file.token) { it.copy(state = DraftFileState.REFUSED) }
                    return stopped(DraftProblem.FileRefused)
                }
                HelpdeskFileState.UPLOADED -> {
                    change(file.token) { it.copy(state = DraftFileState.PROCESSING) }
                    return stopped(DraftProblem.StillProcessing)
                }
                HelpdeskFileState.RESERVED, HelpdeskFileState.REMOVED -> {
                    change(file.token) { it.restarted() }
                    return stopped(DraftProblem.Server(HelpdeskError.UNAVAILABLE))
                }
            }
        }
        return draft.value.files.mapNotNull { it.fileId }
    }

    fun failed(error: HelpdeskException) {
        draft.update { state ->
            state.copy(
                problem = DraftProblem.Server(error.error),
                // A file the message could not use is sent again under a new name.
                files = if (error.error == HelpdeskError.CONFLICT) state.files.map { it.restarted() } else state.files,
            )
        }
    }

    /** Ends a send that stopped, however it stopped. */
    fun settle() {
        draft.update { state ->
            state.copy(
                sending = false,
                files = state.files.map {
                    if (it.state == DraftFileState.SENDING) it.copy(state = DraftFileState.WAITING) else it
                },
            )
        }
    }

    /** The message arrived: the local copies are no longer needed. */
    suspend fun sent() {
        val done = draft.value.files
        draft.value = HelpdeskDraftState()
        done.forEach { files.discard(it.attachment.path) }
    }

    private fun DraftFile.restarted(): DraftFile = copy(
        token = UUID.randomUUID().toString(),
        state = DraftFileState.WAITING,
        fileId = null,
        sentBytes = 0,
    )

    private fun stopped(problem: DraftProblem): List<String>? {
        draft.update { it.copy(problem = problem) }
        return null
    }

    private fun change(token: String, edit: (DraftFile) -> DraftFile) {
        draft.update { state -> state.copy(files = state.files.map { if (it.token == token) edit(it) else it }) }
    }
}
