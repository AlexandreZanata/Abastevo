package com.anpfuel.data.remote.helpdesk

import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFile
import com.anpfuel.domain.helpdesk.HelpdeskFileDeclaration
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskMessage
import com.anpfuel.domain.helpdesk.HelpdeskNewReport
import com.anpfuel.domain.helpdesk.HelpdeskReply
import com.anpfuel.domain.helpdesk.HelpdeskReport
import com.anpfuel.domain.helpdesk.HelpdeskReportPage
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import com.anpfuel.domain.helpdesk.HelpdeskUpload
import com.anpfuel.domain.helpdesk.HelpdeskUploadPart
import com.anpfuel.domain.helpdesk.HelpdeskWebCode
import java.time.OffsetDateTime
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

/**
 * The wire shapes of the helpdesk operations in contracts/openapi/v1.yaml. Unknown fields are
 * ignored; an unusable answer is [HelpdeskError.INVALID].
 */
internal object HelpdeskJson {

    fun proof(familyId: String, accessToken: String): JSONObject =
        JSONObject().put("family_id", familyId).put("access_token", accessToken)

    fun list(proof: JSONObject, cursor: String?, limit: Int): JSONObject =
        proof.put("limit", limit).apply { if (cursor != null) put("cursor", cursor) }

    fun create(proof: JSONObject, report: HelpdeskNewReport): JSONObject = proof
        .put("client_token", report.clientToken)
        .put("category", report.category.name)
        .put("subject", report.subject)
        .put("body", report.body)
        .put("app_version", report.diagnostics.appVersion)
        .put("os_version", report.diagnostics.osVersion)
        .put("device_model", report.diagnostics.deviceModel)
        .put("file_ids", JSONArray(report.fileIds))

    fun reply(proof: JSONObject, reply: HelpdeskReply): JSONObject = proof
        .put("client_token", reply.clientToken)
        .put("body", reply.body)
        .put("file_ids", JSONArray(reply.fileIds))

    fun reserve(proof: JSONObject, declaration: HelpdeskFileDeclaration): JSONObject = proof
        .put("client_token", declaration.clientToken)
        .put("kind", declaration.kind.name)
        .put("bytes", declaration.bytes)
        .put("sha256", declaration.sha256)

    fun page(text: String): HelpdeskReportPage = parse(text) { root ->
        HelpdeskReportPage(
            items = root.getJSONArray("items").objects(::summary),
            nextCursor = root.optionalString("next_cursor"),
            openCount = root.getInt("open_count"),
            openLimit = root.getInt("open_limit"),
        )
    }

    fun report(text: String): HelpdeskReport = parse(text) { root ->
        HelpdeskReport(
            summary = summary(root.getJSONObject("report")),
            diagnostics = HelpdeskDiagnostics(
                appVersion = root.getString("app_version"),
                osVersion = root.getString("os_version"),
                deviceModel = root.getString("device_model"),
            ),
            closedAtMillis = root.optionalString("closed_at")?.let(::millis),
            messages = root.getJSONArray("messages").objects(::message),
        )
    }

    fun file(text: String): HelpdeskFile = parse(text, ::file)

    fun upload(text: String): HelpdeskUpload = parse(text) { root ->
        if (root.getInt("part_bytes") != PART_BYTES) invalid()
        HelpdeskUpload(
            fileId = id(root.getString("file_id")),
            state = enum<HelpdeskFileState>(root.getString("state")),
            parts = root.getJSONArray("parts").objects { part ->
                HelpdeskUploadPart(
                    index = part.getInt("index"),
                    length = part.getInt("length"),
                    received = part.getBoolean("received"),
                    url = part.optionalString("url"),
                )
            },
        )
    }

    /** The address of one processed file, as the server gave it. */
    fun link(text: String): String = parse(text) { it.getString("url") }

    fun webCode(text: String): HelpdeskWebCode = parse(text) { root ->
        val code = root.getString("code")
        if (!code.matches(WEB_CODE)) invalid()
        HelpdeskWebCode(code, millis(root.getString("expires_at")))
    }

    /** The stable code of an error envelope, or null when the body is not one. */
    fun errorCode(text: String): String? = try {
        JSONObject(text).optJSONObject("error")?.optionalString("code")
    } catch (_: JSONException) {
        null
    }

    fun id(value: String): String = if (value.matches(UUID)) value else invalid()

    private fun summary(item: JSONObject) = HelpdeskReportSummary(
        id = id(item.getString("id")),
        number = item.getLong("number"),
        // A category added later must not hide the whole list of an older app.
        category = HelpdeskCategory.entries.firstOrNull { it.name == item.getString("category") }
            ?: HelpdeskCategory.OTHER,
        subject = item.getString("subject"),
        status = enum<HelpdeskStatus>(item.getString("status")),
        unread = item.getBoolean("unread"),
        createdAtMillis = millis(item.getString("created_at")),
        lastMessageAtMillis = millis(item.getString("last_message_at")),
        // Both may be absent; a value added later only loses the name in front of the line.
        lastMessageAuthor = item.optionalString("last_message_author")
            ?.let { author -> HelpdeskAuthor.entries.firstOrNull { it.name == author } },
        lastMessagePreview = item.optionalString("last_message_preview")
            ?.let { HelpdeskRules.clip(it, HelpdeskRules.MAX_PREVIEW) },
    )

    private fun message(item: JSONObject) = HelpdeskMessage(
        id = id(item.getString("id")),
        author = enum<HelpdeskAuthor>(item.getString("author")),
        body = item.getString("body"),
        createdAtMillis = millis(item.getString("created_at")),
        files = item.getJSONArray("files").objects(::file),
    )

    private fun file(item: JSONObject) = HelpdeskFile(
        id = id(item.getString("id")),
        kind = enum<HelpdeskFileKind>(item.getString("kind")),
        state = enum<HelpdeskFileState>(item.getString("state")),
        bytes = item.getLong("bytes"),
        width = item.getInt("width"),
        height = item.getInt("height"),
        durationMillis = item.getLong("duration_ms"),
        thumbnailUrl = item.optionalString("thumbnail_url")?.takeIf { it.length <= MAX_ADDRESS },
    )

    private fun <T> parse(text: String, read: (JSONObject) -> T): T = try {
        read(JSONObject(text))
    } catch (error: HelpdeskException) {
        throw error
    } catch (_: Exception) {
        invalid()
    }

    private fun <T> JSONArray.objects(read: (JSONObject) -> T): List<T> =
        (0 until length()).map { read(getJSONObject(it)) }

    private fun JSONObject.optionalString(name: String): String? = if (isNull(name)) null else getString(name)

    private inline fun <reified T : Enum<T>> enum(value: String): T =
        enumValues<T>().firstOrNull { it.name == value } ?: invalid()

    private fun millis(value: String): Long = OffsetDateTime.parse(value).toInstant().toEpochMilli()

    private fun invalid(): Nothing = throw HelpdeskException(HelpdeskError.INVALID)

    private const val PART_BYTES = 1 shl 20
    private const val MAX_ADDRESS = 2048
    private val UUID = Regex("[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}")
    private val WEB_CODE = Regex("[A-HJ-NP-Z2-9]{8}")
}
