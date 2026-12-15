package com.anpfuel.domain.enterprise.fueling

import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.SyncBinding
import java.io.File
import java.security.MessageDigest
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

/** The Kotlin consumer of fueling-author-v1 (B-BR-EMP-635, EDR-398); the Go author parser consumes the same rows. */
class EnterpriseFuelingAuthorVectorsTest {
    private val hash = "bd13ca72eeb0a13bf4098909776e231be3e646fe5a5f750a3218f94ac35a9d72"
    private val binding = SyncBinding.of("7b0e2a54-0000-4000-8000-000000009501", "https://api.example.invalid", "7b0e2a54-0000-4000-8000-000000009502")
    private class Row(val id: String, val kind: String, val args: Map<String, String>, val outcome: String, val bytes: ByteArray)

    private fun hex(raw: String) = ByteArray(raw.length / 2) { raw.substring(it * 2, it * 2 + 2).toInt(16).toByte() }
    private fun rows(): List<Row> {
        val file = File("../contracts/testdata/enterprise/fueling/fueling-author-v1.psv")
        assertEquals(hash, MessageDigest.getInstance("SHA-256").digest(file.readBytes()).joinToString("") { "%02x".format(it.toInt() and 255) })
        val lines = file.readLines()
        assertEquals("id|operation|args|expected|bytes_hex", lines.first())
        return lines.drop(1).map { line ->
            val cols = line.split('|')
            require(cols.size == 5)
            Row(cols[0], cols[1], cols[2].split(';').associate { it.substringBefore('=') to it.substringAfter('=') }, cols[3], hex(cols[4]))
        }
    }

    private fun build(row: Row, tripId: String? = null): EnterpriseOperation {
        val a = row.args
        val envelope = FuelingEnvelope(binding, "7b0e2a54-0000-4000-8000-000000009503", "7b0e2a54-0000-4000-8000-000000009504", a.getValue("op"),
            TimeDeclaration(EnterpriseTime.parseInstant("2026-11-15T12:00:00.123Z"), "America/Cuiaba", -14400), tripId)
        val revision = a.getValue("revision").toLong()
        return if (row.kind == "CANCEL") FuelingAuthorOperations.cancel(envelope, a.getValue("fueling"), revision, String(hex(a.getValue("reason")), Charsets.UTF_8))
        else FuelingAuthorOperations.correct(envelope, a.getValue("fueling"), revision, a.getValue("quantity"), a.getValue("paid"),
            FillLevel.parse(a.getValue("fill")), a["receipt"])
    }
    private fun refusal(work: () -> Unit): String? = try { work(); null } catch (_: FuelingOperationException) { "MALFORMED" } catch (_: FuelDomainException) { "MALFORMED" }

    @Test fun `the corpus is complete`() {
        val all = rows()
        assertEquals(42, all.map { it.id }.distinct().size)
        assertEquals(mapOf("OK" to 11, "MALFORMED" to 31), all.groupingBy { it.outcome }.eachCount())
    }

    @TestFactory fun vectors(): List<DynamicTest> = rows().map { row ->
        DynamicTest.dynamicTest(row.id) {
            if (row.outcome != "OK") {
                if (row.kind != "DECODE") assertEquals("MALFORMED", refusal { build(row) }, "builder")
                assertEquals("MALFORMED", refusal { FuelingAuthorOperations.read(EnterpriseOperation.seal(row.bytes, binding)) }, "decoder")
                return@dynamicTest
            }
            assertArrayEquals(row.bytes, build(row).canonicalBytes, "builder bytes")
            val change = FuelingAuthorOperations.read(EnterpriseOperation.parse(row.bytes, binding))
            val a = row.args
            assertEquals(listOf(a["op"], a["fueling"], a["revision"]), listOf(change.operationId, change.fuelingId, change.expectedRevision.toString()))
            when (change) {
                is FuelingAuthorChange.Cancellation -> assertEquals(String(hex(a.getValue("reason")), Charsets.UTF_8), change.reason)
                is FuelingAuthorChange.Correction -> assertEquals(listOf(a["quantity"], a["paid"], a["fill"], a["receipt"]),
                    listOf(change.quantity.toString(), change.paid.toString(), change.fill.name, change.receiptDocumentId))
            }
            assertEquals("EnterpriseFuelingAuthorChange(redacted)", change.toString())
        }
    }

    @Test fun `a change never carries a trip or a missing revision`() {
        val row = rows().first()
        assertThrows(FuelingOperationException::class.java) { build(row, "7b0e2a54-0000-4000-8000-000000009741") }
        assertThrows(FuelingOperationException::class.java) { build(Row(row.id, row.kind, row.args + ("revision" to "0"), row.outcome, row.bytes)) }
    }
}
