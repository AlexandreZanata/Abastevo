package com.anpfuel.application.usecase.helpdesk

import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.domain.helpdesk.HelpdeskAttachment
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileDeclaration
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskUploadPart
import kotlinx.coroutines.delay

/** How far one file got: the bytes the server has, then whether it is being processed. */
data class HelpdeskUploadProgress(val sentBytes: Long, val processing: Boolean = false)

/**
 * Sends a prepared file in parts and waits for processing (B-BR-HELP-05). Running it again with the
 * same token resumes: the server says which parts it already has.
 */
class UploadHelpdeskAttachment(
    private val gateway: HelpdeskGateway,
    private val files: HelpdeskAttachmentFiles,
) {
    /** The file as READY or REFUSED, or still UPLOADED when processing takes longer than the wait. */
    suspend operator fun invoke(
        attachment: HelpdeskAttachment,
        clientToken: String,
        onProgress: (HelpdeskUploadProgress) -> Unit = {},
    ): HelpdeskFile {
        val declaration = HelpdeskFileDeclaration(clientToken, attachment.kind, attachment.bytes, attachment.sha256)
        var upload = gateway.reserve(declaration)
        var file: HelpdeskFile? = null
        var renewals = 0
        while (file == null && upload.state == HelpdeskFileState.RESERVED) {
            val pending = HelpdeskRules.partsToSend(upload, attachment.bytes)
            var sent = attachment.bytes - pending.sumOf { it.length.toLong() }
            onProgress(HelpdeskUploadProgress(sent))
            var renew = false
            var progressed = false
            for (part in pending) {
                if (!send(attachment, part)) {
                    renew = true
                    break
                }
                progressed = true
                sent += part.length
                onProgress(HelpdeskUploadProgress(sent))
            }
            if (!renew) {
                try {
                    file = gateway.complete(upload.fileId)
                } catch (error: HelpdeskException) {
                    if (error.error != HelpdeskError.CONFLICT) throw error
                    renew = true
                }
            }
            if (renew) {
                // Fresh addresses, as often as each round still moves the file forward.
                renewals = if (progressed) 0 else renewals + 1
                if (renewals > MAX_RENEWALS) throw HelpdeskException(HelpdeskError.UNAVAILABLE)
                upload = gateway.reserve(declaration)
            }
        }
        var result = file ?: gateway.status(upload.fileId)
        var checks = 0
        while (result.state == HelpdeskFileState.UPLOADED && checks < PROCESSING_CHECKS) {
            onProgress(HelpdeskUploadProgress(attachment.bytes, processing = true))
            delay(PROCESSING_CHECK_MILLIS)
            result = gateway.status(result.id)
            checks++
        }
        return result
    }

    /** False when the address stopped working and a new reservation answer is needed. */
    private suspend fun send(attachment: HelpdeskAttachment, part: HelpdeskUploadPart): Boolean {
        val bytes = files.part(attachment, part.index.toLong() * HelpdeskRules.PART_BYTES, part.length)
        var waits = 0
        while (true) {
            try {
                gateway.sendPart(checkNotNull(part.url), bytes)
                return true
            } catch (error: HelpdeskException) {
                when {
                    error.error == HelpdeskError.LINK_EXPIRED || error.error == HelpdeskError.CONFLICT -> return false
                    // All upload places are taken: the server says when to try again.
                    error.error == HelpdeskError.UNAVAILABLE && error.retryAfterSeconds != null && waits < BUSY_WAITS -> {
                        waits++
                        delay(error.retryAfterSeconds!!.coerceIn(1, MAX_BUSY_WAIT_SECONDS) * 1_000)
                    }
                    else -> throw error
                }
            }
        }
    }

    companion object {
        const val PROCESSING_CHECKS = 40
        const val PROCESSING_CHECK_MILLIS = 3_000L
        private const val MAX_RENEWALS = 2
        private const val BUSY_WAITS = 5
        private const val MAX_BUSY_WAIT_SECONDS = 30L
    }
}
