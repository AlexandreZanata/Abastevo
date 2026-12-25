package com.anpfuel.domain.helpdesk

import java.io.OutputStream

/** Why the server, or the way to it, did not do what was asked. */
enum class HelpdeskError {
    SIGNED_OUT,
    NOT_FOUND,
    CONFLICT,
    OPEN_LIMIT,
    TOO_LARGE,
    RATE_LIMITED,
    STORAGE_FULL,
    LINK_EXPIRED,
    UNAVAILABLE,
    OFFLINE,
    INVALID,
}

class HelpdeskException(val error: HelpdeskError, val retryAfterSeconds: Long? = null) :
    Exception("helpdesk.${error.name.lowercase().replace('_', '-')}")

class HelpdeskAttachmentRefused(val reason: HelpdeskRefusal) : Exception("helpdesk.attachment-refused")

/** The account routes of the helpdesk. Every call fails with [HelpdeskException]. */
interface HelpdeskGateway {
    suspend fun reports(cursor: String?): HelpdeskReportPage

    suspend fun open(report: HelpdeskNewReport): HelpdeskReport

    /** Reading also clears the unread mark. */
    suspend fun read(reportId: String): HelpdeskReport

    suspend fun reply(reportId: String, reply: HelpdeskReply): HelpdeskReport

    suspend fun close(reportId: String): HelpdeskReport

    /** The same token and declaration answer the same file, so an interrupted upload resumes. */
    suspend fun reserve(declaration: HelpdeskFileDeclaration): HelpdeskUpload

    suspend fun sendPart(url: String, bytes: ByteArray)

    suspend fun complete(fileId: String): HelpdeskFile

    suspend fun status(fileId: String): HelpdeskFile

    /** Writes a processed file into [target] through a fresh short link. */
    suspend fun download(fileId: String, target: OutputStream)

    /** The small copy behind [HelpdeskFile.thumbnailUrl], at most [HelpdeskRules.MAX_THUMBNAIL_BYTES]. */
    suspend fun thumbnail(url: String): ByteArray

    /** A single-use code that opens the reports on a computer (B-BR-HELP-08). */
    suspend fun webCode(): HelpdeskWebCode
}

/** The two ways to look at the same reports. It changes how they are drawn, never what they hold. */
enum class HelpdeskView { CONVERSA, PROTOCOLO }

/** The view last chosen on this device; [HelpdeskView.CONVERSA] until the person chooses. */
interface HelpdeskViewStore {
    fun load(): HelpdeskView

    fun save(view: HelpdeskView)
}
