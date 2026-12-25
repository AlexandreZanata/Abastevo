package com.anpfuel.app.ui.helpdesk

import com.anpfuel.app.ui.helpdesk.recording.ScreenRecorderControl
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskAttachmentRefused
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileDeclaration
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskRefusal
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import com.anpfuel.domain.helpdesk.HelpdeskUpload
import com.anpfuel.domain.portable.PortableAuth
import java.io.OutputStream

internal val DEVICE = HelpdeskDiagnostics("3.1.99", "Android 16 (API 36)", "Example Phone")

internal fun summary(id: String = "f0000000-0000-4000-8000-000000000001", status: HelpdeskStatus = HelpdeskStatus.WAITING_SUPPORT) =
    HelpdeskReportSummary(id, 12, HelpdeskCategory.MAP, "The map stays blank", status, false, 1_000, 2_000)

internal fun report(
    status: HelpdeskStatus = HelpdeskStatus.WAITING_SUPPORT,
    files: List<HelpdeskFile> = emptyList(),
) = HelpdeskReport(
    summary(status = status),
    DEVICE,
    closedAtMillis = null,
    messages = listOf(HelpdeskMessage("m1", HelpdeskAuthor.OWNER, "It stays blank.", 1_000, files)),
)

internal fun serverFile(id: String, state: HelpdeskFileState = HelpdeskFileState.READY) =
    HelpdeskFile(id, HelpdeskFileKind.PICTURE, state, 100, 10, 10, 0)

/** The device's private files: every picked address becomes a small picture of its own. */
internal class FakeFiles : HelpdeskAttachmentFiles {
    val discarded = mutableListOf<String>()
    var refusal: HelpdeskRefusal? = null
    var cleared = 0

    private fun attachment(path: String, kind: HelpdeskFileKind) =
        HelpdeskAttachment(path, kind, bytes = 100, sha256 = path.hashCode().toString(), width = 10, height = 10, durationMillis = 0)

    override suspend fun prepare(contentUri: String): HelpdeskAttachment {
        refusal?.let { throw HelpdeskAttachmentRefused(it) }
        return attachment("/private/${contentUri.substringAfterLast('/')}.jpg", HelpdeskFileKind.PICTURE)
    }

    override fun newRecording() = "/private/screen.mp4"

    override suspend fun prepareRecording(path: String) = attachment(path, HelpdeskFileKind.RECORDING)

    override suspend fun part(attachment: HelpdeskAttachment, offset: Long, length: Int) = ByteArray(length)

    override suspend fun download(file: HelpdeskFile, fetch: suspend (OutputStream) -> Unit): String {
        fetch(OutputStream.nullOutputStream())
        return "/private/view-${file.id}"
    }

    override suspend fun discard(path: String) {
        discarded += path
    }

    override suspend fun clear() {
        cleared++
    }
}

/** The recording service, as far as ending it goes: each entry says whether it was recording. */
internal class FakeRecorder : ScreenRecorderControl {
    val ended = mutableListOf<Boolean>()

    override fun end(running: Boolean) {
        ended += running
    }
}

/** A server that finds every declared file complete, in the state [fileState]. */
internal class ReadyUploads {
    val declarations = mutableListOf<HelpdeskFileDeclaration>()
    var fileState = HelpdeskFileState.READY

    fun reserve(declaration: HelpdeskFileDeclaration): HelpdeskUpload {
        declarations += declaration
        return HelpdeskUpload("server-${declaration.sha256}", HelpdeskFileState.UPLOADED, emptyList())
    }

    fun status(fileId: String) = serverFile(fileId, fileState)
}

internal class FakeSessions(var account: String? = "account-1") : AuthSessionStore {
    override fun load(): PortableAuth.Session? = account?.let {
        PortableAuth.Session("family", it, "tok-access", "tok-refresh", Long.MAX_VALUE, Long.MAX_VALUE)
    }

    override fun save(session: PortableAuth.Session) = Unit

    override fun clear() {
        account = null
    }
}
