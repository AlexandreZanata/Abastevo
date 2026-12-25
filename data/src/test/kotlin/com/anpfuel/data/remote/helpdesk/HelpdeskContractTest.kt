package com.anpfuel.data.remote.helpdesk

import com.anpfuel.data.local.notifications.NotificationJsonCodec
import com.anpfuel.domain.helpdesk.HelpdeskAuthor
import com.anpfuel.domain.helpdesk.HelpdeskCategory
import com.anpfuel.domain.helpdesk.HelpdeskDiagnostics
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskFileDeclaration
import com.anpfuel.domain.helpdesk.HelpdeskFileKind
import com.anpfuel.domain.helpdesk.HelpdeskFileState
import com.anpfuel.domain.helpdesk.HelpdeskNewReport
import com.anpfuel.domain.helpdesk.HelpdeskReply
import com.anpfuel.domain.helpdesk.HelpdeskReportSummary
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.helpdesk.HelpdeskStatus
import com.anpfuel.domain.notification.AppNotificationContent
import java.io.File
import java.time.Instant
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** The client against the shapes and examples of contracts/openapi/v1.yaml itself. */
class HelpdeskContractTest {

    private val contract = File("../contracts/openapi/v1.yaml").readLines()

    private fun schema(name: String): List<String> {
        val start = contract.indexOf("    $name:")
        check(start >= 0) { "schema $name is not in the contract" }
        return contract.drop(start + 1).takeWhile { it.isBlank() || it.startsWith("      ") }
    }

    private fun line(name: String, key: String): String =
        schema(name).first { it.startsWith("      $key: ") }.removePrefix("      $key: ")

    private fun example(name: String): String = line(name, "example")

    private fun list(name: String, key: String): Set<String> =
        line(name, key).removeSurrounding("[", "]").split(',').map(String::trim).filter(String::isNotEmpty).toSet()

    private fun properties(name: String): Set<String> =
        schema(name).dropWhile { it != "      properties:" }.drop(1)
            .filter { it.startsWith("        ") && !it.startsWith("         ") }
            .map { it.trim().substringBefore(':') }.toSet()

    /** The client proves itself with the account session; the computer token is the other form. */
    private fun assertBody(name: String, body: JSONObject) {
        val keys = body.keySet()
        assertTrue(properties(name).containsAll(keys), "$name does not allow ${keys - properties(name)}")
        val required = if (schema(name).any { it.startsWith("      required: ") }) list(name, "required") else emptySet()
        assertTrue(keys.containsAll(required + setOf("family_id", "access_token")), "$name misses ${required - keys}")
        assertTrue("helpdesk_token" !in keys)
    }

    private fun proof() = HelpdeskJson.proof("aac027be-d331-40e4-8d63-52ec3b8d2f41", "tok-access")

    private val diagnostics = HelpdeskDiagnostics("3.1.99", "Android 16 (API 36)", "Example Phone")
    private val token = "f0000000-0000-4000-8000-000000000003"

    @Test
    fun `request bodies carry exactly what the contract asks for`() {
        assertBody("HelpdeskProofRequest", proof())
        assertBody("HelpdeskWebCodeRequest", proof())
        assertBody("HelpdeskReportListRequest", HelpdeskJson.list(proof(), null, 20))
        assertBody("HelpdeskReportListRequest", HelpdeskJson.list(proof(), "next", 20))
        val create = HelpdeskJson.create(
            proof(),
            HelpdeskNewReport(token, HelpdeskCategory.MAP, "The map stays blank", "It stays blank.", diagnostics, listOf(token)),
        )
        assertBody("HelpdeskReportCreateRequest", create)
        assertEquals("MAP", create.getString("category"))
        assertEquals("Android 16 (API 36)", create.getString("os_version"))
        val reply = HelpdeskJson.reply(proof(), HelpdeskReply(token, "Still there.", emptyList()))
        assertBody("HelpdeskMessageCreateRequest", reply)
        assertEquals(0, reply.getJSONArray("file_ids").length())
        val reserve = HelpdeskJson.reserve(
            proof(), HelpdeskFileDeclaration(token, HelpdeskFileKind.PICTURE, 524_288, "a".repeat(64)),
        )
        assertBody("HelpdeskFileReserveRequest", reserve)
        assertEquals(524_288, reserve.getLong("bytes"))
    }

    @Test
    fun `the answer examples of the contract are understood`() {
        val page = HelpdeskJson.page(example("HelpdeskReportPage"))
        assertEquals(listOf(12L), page.items.map { it.number })
        assertEquals(HelpdeskStatus.WAITING_SUPPORT, page.items.single().status)
        assertEquals(Instant.parse("2026-12-24T12:00:00Z").toEpochMilli(), page.items.single().createdAtMillis)
        assertNull(page.nextCursor)
        assertEquals(1, page.openCount)
        assertEquals(3, page.openLimit)

        val report = HelpdeskJson.report(example("HelpdeskReport"))
        assertEquals("The map stays blank", report.summary.subject)
        assertEquals("Example Phone", report.diagnostics.deviceModel)
        assertNull(report.closedAtMillis)
        assertEquals(HelpdeskFileState.READY, report.messages.single().files.single().state)
        assertEquals(2400, report.messages.single().files.single().height)

        assertEquals(524_288, HelpdeskJson.file(example("HelpdeskFile")).bytes)

        val upload = HelpdeskJson.upload(example("HelpdeskUpload"))
        assertEquals(HelpdeskFileState.RESERVED, upload.state)
        assertEquals(524_288, upload.parts.single().length)
        assertTrue(upload.parts.single().url!!.startsWith("/v1/helpdesk/files/"))

        assertTrue(HelpdeskJson.link(example("HelpdeskFileLink")).startsWith("/v1/helpdesk/content/"))
        assertEquals("ABCD2345", HelpdeskJson.webCode(example("HelpdeskWebCode")).code)
    }

    @Test
    fun `the client knows every value the contract lists`() {
        assertEquals(list("HelpdeskCategory", "enum"), HelpdeskCategory.entries.map { it.name }.toSet())
        assertEquals(list("HelpdeskStatus", "enum"), HelpdeskStatus.entries.map { it.name }.toSet())
        assertEquals(list("HelpdeskFileKind", "enum"), HelpdeskFileKind.entries.map { it.name }.toSet())
        assertEquals(list("HelpdeskFileState", "enum"), HelpdeskFileState.entries.map { it.name }.toSet())
    }

    @Test
    fun `a category added later does not hide the list and an unusable answer is refused`() {
        val later = example("HelpdeskReportPage").replace("\"MAP\"", "\"COINS\"")
        assertEquals(HelpdeskCategory.OTHER, HelpdeskJson.page(later).items.single().category)

        listOf(
            "not json",
            "{}",
            example("HelpdeskReportPage").replace("WAITING_SUPPORT", "UNKNOWN_STATE"),
            example("HelpdeskReportPage").replace("f0000000-0000-4000-8000-000000000001", "../x"),
        ).forEach { answer ->
            val error = assertThrows(HelpdeskException::class.java) { HelpdeskJson.page(answer) }
            assertEquals(HelpdeskError.INVALID, error.error)
        }
    }

    @Test
    fun `the list line and the small copy are read when the server sends them`() {
        assertTrue(properties("HelpdeskReportSummary").containsAll(setOf("last_message_author", "last_message_preview")))
        assertTrue("thumbnail_url" in properties("HelpdeskFile"))
        assertEquals("120", schema("HelpdeskReportSummary")
            .dropWhile { it != "        last_message_preview:" }.first { it.trim().startsWith("maxLength:") }
            .substringAfter(':').trim())

        fun summary(extra: JSONObject.() -> Unit): HelpdeskReportSummary {
            val page = JSONObject(example("HelpdeskReportPage"))
            page.getJSONArray("items").getJSONObject(0).extra()
            return HelpdeskJson.page(page.toString()).items.single()
        }
        val listed = JSONObject(example("HelpdeskReportPage")).getJSONArray("items").getJSONObject(0)
        assertEquals(listed.optString("last_message_preview", "-"), summary {}.lastMessagePreview ?: "-")
        assertEquals(listed.optString("last_message_author", "-"), summary {}.lastMessageAuthor?.name ?: "-")

        // Both are optional: an older answer is understood as it is, and so is a file without a small copy.
        val bare = summary {
            remove("last_message_author")
            remove("last_message_preview")
        }
        assertNull(bare.lastMessageAuthor)
        assertNull(bare.lastMessagePreview)
        assertNull(HelpdeskJson.file(example("HelpdeskFile")).thumbnailUrl)
        HelpdeskAuthor.entries.forEach { author ->
            val item = summary { put("last_message_author", author.name).put("last_message_preview", "See the map") }
            assertEquals(author, item.lastMessageAuthor)
            assertEquals("See the map", item.lastMessagePreview)
        }
        val later = summary { put("last_message_author", "ROBOT").put("last_message_preview", "x".repeat(500)) }
        assertNull(later.lastMessageAuthor)
        assertEquals(HelpdeskRules.MAX_PREVIEW, later.lastMessagePreview?.length)
        assertEquals("", summary { put("last_message_preview", "") }.lastMessagePreview)
        assertNull(summary { put("last_message_preview", JSONObject.NULL) }.lastMessagePreview)

        val address = "/v1/helpdesk/content/f0000000-0000-4000-8000-000000000002?expires=1&token=t&variant=thumbnail"
        val file = JSONObject(example("HelpdeskFile")).put("thumbnail_url", address)
        assertEquals(address, HelpdeskJson.file(file.toString()).thumbnailUrl)
        file.put("thumbnail_url", "/" + "a".repeat(5_000))
        assertNull(HelpdeskJson.file(file.toString()).thumbnailUrl)
    }

    @Test
    fun `B-BR-HELP-07 the reply notification payload names the report`() {
        assertEquals(setOf("report_id", "number", "subject"), properties("NotificationHelpdeskReplyPayload"))
        val item = JSONObject()
            .put("notification_id", "f0000000-0000-4000-8000-000000000009")
            .put("kind", "helpdesk.reply")
            .put("payload", JSONObject().put("report_id", "f0000000-0000-4000-8000-000000000001").put("number", 12).put("subject", "The map stays blank"))
            .put("created_at", "2026-12-24T12:00:00Z")
            .put("read", false)

        val decoded = NotificationJsonCodec.decodeServerItem(item)!!

        assertEquals(
            AppNotificationContent.HelpdeskReply("f0000000-0000-4000-8000-000000000001", 12, "The map stays blank"),
            decoded.content,
        )
        // It survives the device cache.
        assertEquals(decoded, NotificationJsonCodec.decodeList(NotificationJsonCodec.encode(listOf(decoded))).single())
        item.getJSONObject("payload").put("report_id", "not-an-id")
        assertNull(NotificationJsonCodec.decodeServerItem(item))
    }
}
