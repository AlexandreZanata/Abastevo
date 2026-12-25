package com.anpfuel.app.ui.helpdesk

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecorderControl
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingState
import com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingStatus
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
    /** A file of the message is no longer on the server; the next send uploads it again. */
    data object FilesExpired : DraftProblem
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

    /** There is something in this draft, or about it, that has to stay in view. */
    val hasContent: Boolean get() = body.isNotEmpty() || files.isNotEmpty() || busy || problem != null

    /** The report ended before this was sent: it cannot be, but it can still be read and copied. */
    fun unsentOn(closed: Boolean): Boolean = closed && !sending && (body.isNotBlank() || files.isNotEmpty())

    /** The same send token while nothing changed, so a repeated send returns the first result. */
    fun tokenFor(content: List<String>): HelpdeskDraftState =
        if (sendToken != null && sendContent == content) this
        else copy(sendToken = UUID.randomUUID().toString(), sendContent = content)
}

/**
 * Drafts outlive their screens: a person leaves to reproduce a problem or to record it. They stay in
 * memory for the account that wrote them. When another account signs in on this device they are
 * dropped, with their file copies, any screen recording and the small copies of report pictures; a
 * session that only ended keeps them for the same account.
 */
@Singleton
class HelpdeskDrafts internal constructor(
    private val sessions: AuthSessionStore,
    private val files: HelpdeskAttachmentFiles,
    private val recorder: ScreenRecorderControl,
    private val io: CoroutineDispatcher,
    private val thumbnails: HelpdeskThumbnails? = null,
) {
    @Inject constructor(
        sessions: AuthSessionStore,
        files: HelpdeskAttachmentFiles,
        recorder: ScreenRecorderControl,
        thumbnails: HelpdeskThumbnails,
    ) : this(sessions, files, recorder, Dispatchers.IO, thumbnails)

    private var account: String? = null
    private val drafts = HashMap<String, MutableStateFlow<HelpdeskDraftState>>()

    /** Changes each time the drafts are dropped, so that work started before can tell. */
    @Volatile
    var round = 0
        private set

    @Synchronized
    fun of(key: String): MutableStateFlow<HelpdeskDraftState> =
        drafts.getOrPut(key) { MutableStateFlow(HelpdeskDraftState()) }

    /** Drops what another account left here and returns the account signed in now, if any. */
    suspend fun keepForCurrentAccount(): String? {
        val current = withContext(io) { sessions.load()?.accountId }
        val left = synchronized(this) {
            if (current == null || current == account) emptyList()
            else (if (account == null) emptyList() else forget()).also { account = current }
        }
        left.forEach { files.discard(it) }
        return current
    }

    /** False when the drafts of [since] were dropped: nothing of them may be sent now. */
    suspend fun unchangedSince(since: Int): Boolean {
        keepForCurrentAccount()
        return round == since
    }

    /**
     * Drops every draft, screen recording and picture copy in memory, and stops a running recording.
     * Returns the file copies they held, for the caller to remove.
     */
    @Synchronized
    fun forget(): List<String> {
        round++
        account = null
        thumbnails?.clear()
        val held = drafts.values.flatMap { draft -> draft.value.files.map { it.attachment.path } }
        drafts.values.forEach { it.value = HelpdeskDraftState() }
        val recorded = ScreenRecordingState.forget()
        recorder.end(running = recorded is ScreenRecordingStatus.Recording)
        return if (recorded is ScreenRecordingStatus.Finished) held + recorded.path else held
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
     * message, with the reason in the draft, or when [owned] says that the draft is no longer this
     * account's; server failures are thrown. [owned] is asked before each file and before the end.
     */
    suspend fun upload(owned: suspend () -> Boolean): List<String>? {
        for (file in draft.value.files) {
            if (!owned()) return null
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
                // Copies dropped with their draft cannot be read either; that is nobody's problem.
                return if (owned()) stopped(DraftProblem.Rejected(HelpdeskRefusal.UNREADABLE)) else null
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
        return if (owned()) draft.value.files.mapNotNull { it.fileId } else null
    }

    /** A file the message could not use is sent again under a new name. */
    fun failed(error: HelpdeskException) {
        draft.update { state ->
            when {
                // The server deletes a file nothing used after a day, and then does not find it.
                error.error == HelpdeskError.NOT_FOUND && state.files.isNotEmpty() -> state.copy(
                    problem = DraftProblem.FilesExpired,
                    files = state.files.map { if (it.state == DraftFileState.SENT) it.restarted() else it },
                )
                error.error == HelpdeskError.CONFLICT -> state.copy(
                    problem = DraftProblem.Server(error.error),
                    files = state.files.map { it.restarted() },
                )
                else -> state.copy(problem = DraftProblem.Server(error.error))
            }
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
