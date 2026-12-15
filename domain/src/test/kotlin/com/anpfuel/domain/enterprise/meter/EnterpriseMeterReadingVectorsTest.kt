package com.anpfuel.domain.enterprise.meter

import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.SyncBinding
import java.io.File
import java.security.MessageDigest
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

/** The Kotlin producer of meter-reading-record-v1 (B-BR-EMP-643, EDR-405); the Go intake reads the same rows. */
class EnterpriseMeterReadingVectorsTest {
    private val binding = SyncBinding.of("9e5b0000-0000-4000-8000-000000009501", "https://api.example.invalid", "9e5b0000-0000-4000-8000-000000009502")

    @TestFactory fun vectors(): List<DynamicTest> {
        val file = File("../contracts/testdata/enterprise/meter/meter-reading-record-v1.psv")
        assertEquals("681a470f080133a0b5d798da3f4ceddc5d4e03fceadcdf8541535c07ed9b5e4d",
            MessageDigest.getInstance("SHA-256").digest(file.readBytes()).joinToString("") { "%02x".format(it.toInt() and 255) })
        val lines = file.readLines()
        assertEquals("id|args|expected|bytes_hex", lines.first())
        assertEquals(12, lines.size - 1)
        return lines.drop(1).map { line ->
            val (name, fields, expected, hex) = line.split('|')
            DynamicTest.dynamicTest(name) {
                val args = fields.split(';').associate { it.substringBefore('=') to it.substringAfter('=') }
                val bytes = ByteArray(hex.length / 2) { hex.substring(it * 2, it * 2 + 2).toInt(16).toByte() }
                val operation = if (expected == "OK") EnterpriseOperation.parse(bytes, binding) else EnterpriseOperation.seal(bytes, binding)
                if (expected != "OK") { assertThrows(MeterDomainException::class.java) { MeterReadingOperations.read(operation) }; return@dynamicTest }
                val declared = TimeDeclaration(EnterpriseTime.parseInstant(args["at"] ?: "2026-11-15T12:00:00.123Z"), args["zone"] ?: "America/Cuiaba",
                    (args["offset"] ?: "-14400").toLong())
                val built = MeterReadingOperations.record(MeterReadingEnvelope(binding, "9e5b0000-0000-4000-8000-000000009503",
                    "9e5b0000-0000-4000-8000-000000009504", args.getValue("op"), declared), args.getValue("reading"), args.getValue("asset"),
                    args.getValue("meter"), args.getValue("segment"), MeterValue.of(MeterKind.parse(args.getValue("kind")), args.getValue("value").toLong()))
                assertArrayEquals(bytes, built.canonicalBytes)
                val fact = MeterReadingOperations.read(operation)
                assertEquals(listOf(args["op"], args["reading"], args["asset"], args["meter"], args["segment"], args["kind"], args["value"]),
                    listOf(fact.operationId, fact.readingId, fact.assetId, fact.meterId, fact.segmentId, fact.value.kind.name, fact.value.units.toString()))
                assertEquals(declared.occurredAt, fact.declared.occurredAt)
                assertFalse(fact.toString().contains(fact.assetId))
            }
        }
    }

    @Test fun `a typed value accepts a comma or a dot and refuses a thousands separator`() {
        assertEquals(123_456_700L, MeterValues.typed(MeterKind.ODOMETER, " 123456,7 ").units)
        assertEquals(4_506_300L, MeterValues.typed(MeterKind.HOUR_METER, "1251.75").units)
        for (raw in listOf("123.456,7", "", "-1", "12,3456")) assertThrows(MeterDomainException::class.java) { MeterValues.typed(MeterKind.ODOMETER, raw) }
        assertThrows(MeterDomainException::class.java) { MeterValues.typed(MeterKind.ODOMETER, "1000", 1_000_000L) }
    }
}
