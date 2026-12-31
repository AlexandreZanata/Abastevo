package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.meter.MeterDomainException
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterReadingFact
import com.anpfuel.domain.enterprise.meter.MeterReadingHints
import com.anpfuel.domain.enterprise.meter.MeterReadingView
import com.anpfuel.domain.enterprise.meter.MeterValue
import com.anpfuel.domain.enterprise.meter.MeterValues
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import java.time.Instant
import org.junit.jupiter.api.Test

/** A reading typed apart from a trip, against contracts/lean/Abastevo/Rules/Emp6Reading.lean. */
class LeanEmp6ContractTest {
    private fun id(n: Long) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun Map<*, *>.long(key: String): Long = this[key] as Long

    /** B-BR-EMP-643: the metres or the seconds of what a driver types; null when nothing is saved. */
    @Test
    fun aReadingAsTyped() = LeanContract.replay("emp6/meter-typed") { input ->
        try {
            MeterValues.typed(MeterKind.parse(input["kind"] as String), input["text"] as String,
                input["modulus"] as Long?).units
        } catch (_: MeterDomainException) { null }
    }

    /** B-BR-EMP-643: when the phone warns that the value is lower than the last one it kept. */
    @Test
    fun theHintOfALowerReading() = LeanContract.replay("emp6/meter-hint") { input ->
        val kept = (input["kept"] as List<*>).mapIndexed { index, item ->
            val row = item as Map<*, *>
            val order = index + 1L
            MeterReadingView(MeterReadingFact(id(order),
                TimeDeclaration(Instant.ofEpochSecond(1_763_208_000 - order), "America/Cuiaba", -14_400),
                id(100 + order), id(200), id(300 + row.long("meter")), id(400 + row.long("segment")),
                MeterValue.of(MeterKind.parse(row["kind"] as String), row.long("units"))),
                EnterpriseSyncStatus.valueOf(row["sync"] as String), null)
        }
        MeterReadingHints.belowLast(kept, id(300 + input.long("meter")), id(400 + input.long("segment")),
            MeterKind.parse(input["kind"] as String), input["text"] as String)
    }
}
