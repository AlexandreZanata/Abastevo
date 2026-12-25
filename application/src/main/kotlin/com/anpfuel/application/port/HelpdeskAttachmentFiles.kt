package com.anpfuel.application.port

import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskFile
import java.io.OutputStream

/** The private copies of helpdesk files on this device; they never enter a backup. */
interface HelpdeskAttachmentFiles {
    /**
     * Copies a picked picture or video into an accepted format within the limits, without its metadata.
     * Throws [com.anpfuel.domain.helpdesk.HelpdeskAttachmentRefused].
     */
    suspend fun prepare(contentUri: String): HelpdeskAttachment

    /** Where the screen recorder writes its next file. */
    fun newRecording(): String

    /** The same for the screen recording this app made. */
    suspend fun prepareRecording(path: String): HelpdeskAttachment

    suspend fun part(attachment: HelpdeskAttachment, offset: Long, length: Int): ByteArray

    /** A copy of a server file for viewing; [discard] it afterwards. */
    suspend fun download(file: HelpdeskFile, fetch: suspend (OutputStream) -> Unit): String

    suspend fun discard(path: String)

    /** Removes everything this device holds for the helpdesk. */
    suspend fun clear()
}
