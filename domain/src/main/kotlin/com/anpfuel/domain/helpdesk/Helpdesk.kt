package com.anpfuel.domain.helpdesk

/** Problem reports and their attachments (B-BR-HELP-01…10, docs/product/helpdesk.md). */
enum class HelpdeskCategory { APP_ERROR, MAP, PRICES, ACCOUNT, PAYMENT, OTHER }

enum class HelpdeskStatus { WAITING_SUPPORT, WAITING_USER, RESOLVED, CLOSED }

enum class HelpdeskAuthor { OWNER, SUPPORT }

enum class HelpdeskFileKind { PICTURE, RECORDING }

enum class HelpdeskFileState { RESERVED, UPLOADED, READY, REFUSED, REMOVED }

data class HelpdeskReportSummary(
    val id: String,
    val number: Long,
    val category: HelpdeskCategory,
    val subject: String,
    val status: HelpdeskStatus,
    val unread: Boolean,
    val createdAtMillis: Long,
    val lastMessageAtMillis: Long,
    /** Who wrote the last message, when the server says. */
    val lastMessageAuthor: HelpdeskAuthor? = null,
    /** The start of that message on one line: empty when it has no text, null when the server says nothing. */
    val lastMessagePreview: String? = null,
)

data class HelpdeskReportPage(
    val items: List<HelpdeskReportSummary>,
    val nextCursor: String?,
    val openCount: Int,
    val openLimit: Int,
)

/**
 * Numbers are zero while unknown; storage addresses never appear. [thumbnailUrl] is a short link to a small
 * copy of a ready picture: it changes on every read, so the copy is kept by [id].
 */
data class HelpdeskFile(
    val id: String,
    val kind: HelpdeskFileKind,
    val state: HelpdeskFileState,
    val bytes: Long,
    val width: Int,
    val height: Int,
    val durationMillis: Long,
    val thumbnailUrl: String? = null,
)

data class HelpdeskMessage(
    val id: String,
    val author: HelpdeskAuthor,
    val body: String,
    val createdAtMillis: Long,
    val files: List<HelpdeskFile>,
)

data class HelpdeskReport(
    val summary: HelpdeskReportSummary,
    val diagnostics: HelpdeskDiagnostics,
    val closedAtMillis: Long?,
    val messages: List<HelpdeskMessage>,
)

/** Shown to the person before it is sent (B-BR-HELP-02); nothing else about the device travels with a report. */
data class HelpdeskDiagnostics(val appVersion: String, val osVersion: String, val deviceModel: String)

data class HelpdeskNewReport(
    val clientToken: String,
    val category: HelpdeskCategory,
    val subject: String,
    val body: String,
    val diagnostics: HelpdeskDiagnostics,
    val fileIds: List<String>,
)

data class HelpdeskReply(val clientToken: String, val body: String, val fileIds: List<String>)

data class HelpdeskFileDeclaration(val clientToken: String, val kind: HelpdeskFileKind, val bytes: Long, val sha256: String)

data class HelpdeskUploadPart(val index: Int, val length: Int, val received: Boolean, val url: String?)

data class HelpdeskUpload(val fileId: String, val state: HelpdeskFileState, val parts: List<HelpdeskUploadPart>)

data class HelpdeskWebCode(val code: String, val expiresAtMillis: Long)

/** A file prepared on this device: already in an accepted format and within its limits. */
data class HelpdeskAttachment(
    val path: String,
    val kind: HelpdeskFileKind,
    val bytes: Long,
    val sha256: String,
    val width: Int,
    val height: Int,
    val durationMillis: Long,
)
