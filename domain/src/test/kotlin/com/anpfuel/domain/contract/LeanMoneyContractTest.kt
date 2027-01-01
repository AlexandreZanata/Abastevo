package com.anpfuel.domain.contract

import com.anpfuel.domain.driver.DriverClock
import com.anpfuel.domain.driver.DriverClockPolicy
import com.anpfuel.domain.driver.DriverShift
import com.anpfuel.domain.driver.DriverShiftAction
import com.anpfuel.domain.driver.DriverShiftCommand
import com.anpfuel.domain.enterprise.AllocationLine
import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.EnterpriseValueException
import com.anpfuel.domain.enterprise.EnterpriseValues
import com.anpfuel.domain.enterprise.ExactRecord
import com.anpfuel.domain.enterprise.ReportingZones
import com.anpfuel.domain.enterprise.fleet.FleetDomainException
import com.anpfuel.domain.enterprise.fleet.FleetIdentifiers
import com.anpfuel.domain.enterprise.meter.MeterAnchor
import com.anpfuel.domain.enterprise.meter.MeterBoundaries
import com.anpfuel.domain.enterprise.meter.MeterDomainException
import com.anpfuel.domain.enterprise.meter.MeterEntryForm
import com.anpfuel.domain.enterprise.meter.MeterFigure
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterPlausibility
import com.anpfuel.domain.enterprise.meter.MeterPoint
import com.anpfuel.domain.enterprise.meter.MeterSeriesEntry
import com.anpfuel.domain.enterprise.meter.MeterSpan
import com.anpfuel.domain.enterprise.meter.MeterTrack
import com.anpfuel.domain.enterprise.meter.MeterValidation
import com.anpfuel.domain.enterprise.meter.MeterValues
import com.anpfuel.domain.enterprise.meter.ReadingFlag
import com.anpfuel.domain.enterprise.meter.ReadingState
import com.anpfuel.domain.enterprise.meter.SegmentReason
import com.anpfuel.domain.enterprise.trip.TripCommand
import com.anpfuel.domain.enterprise.trip.TripDomainException
import com.anpfuel.domain.enterprise.trip.TripLifecycle
import com.anpfuel.domain.enterprise.trip.TripState
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Test

/** Money, meters, trips and running time on the phone against contracts/lean/Abastevo/Rules/Money*.lean. */
class LeanMoneyContractTest {
    @Test
    fun theAmountOfAText() = LeanContract.replay("money/amount-text") { input ->
        val text = input["text"] as String
        try {
            when (input["kind"]) {
                "TOTAL" -> EnterpriseValues.parseCentavos(text)
                "QUANTITY" -> EnterpriseValues.parseQuantityMilli(text)
                else -> EnterpriseValues.parseUnitPriceMilliBRL(text)
            }
        } catch (_: EnterpriseValueException) { null }
    }

    @Test
    fun theArithmeticOfARecord() = LeanContract.replay("money/reconcile") { input ->
        try {
            val got = EnterpriseValues.reconcile(
                ExactRecord(input.long("paid"), input.long("quantity"), input.long("price"), input.long("discount"),
                    input["unit"] as String, "6.4900"),
            )
            check(got.sourcePriceText == "6.4900")
            mapOf("paid" to got.paidCentavos, "gross" to got.grossCentavos, "expected" to got.expectedCentavos,
                "difference" to got.differenceCentavos, "derived" to got.derivedPriceMilliBRL.orEmpty(),
                "unknown" to got.unknown, "warning" to (got.warning == "ARITHMETIC_MISMATCH"))
        } catch (_: EnterpriseValueException) { null }
    }

    @Test
    fun thePartsOfAnAmount() = LeanContract.replay("money/allocate") { input ->
        val weights = input["weights"] as List<*>
        val lines = (input["orders"] as List<*>).mapIndexed { i, order ->
            AllocationLine(order as Long, weights[i] as Long?)
        }
        try {
            val got = EnterpriseValues.allocate(input.long("source"), lines)
            val parts = got.parts.orEmpty()
            mapOf("answer" to got.unknown.ifEmpty { "parts" }, "orders" to parts.map { it.order },
                "centavos" to parts.map { it.centavos })
        } catch (_: EnterpriseValueException) {
            mapOf("answer" to "refused", "orders" to emptyList<Long>(), "centavos" to emptyList<Long>())
        }
    }

    @Test
    fun theDayOfARecord() = LeanContract.replay("money/reporting-day") { input ->
        val got = EnterpriseTime.attributeReportingDay(Instant.ofEpochSecond(input["at"] as Long),
            ReportingZones(input["organization"] as String, input["unit"] as String?))
        mapOf("day" to LocalDate.parse(got.day).toEpochDay(), "zone" to got.zone, "source" to got.source)
    }

    @Test
    fun theKeyOfAnAsset() = LeanContract.replay("money/asset-key") { input ->
        val text = input["text"] as String
        try {
            if (input["plate"] as Boolean) FleetIdentifiers.plate(text) else FleetIdentifiers.fleetNumber(text)
        } catch (_: FleetDomainException) { "" }
    }

    @Test
    fun aTypedReading() = LeanContract.replay("money/meter-entry") { input ->
        try {
            MeterValues.parse(MeterKind.parse(input["kind"] as String), MeterEntryForm.parse(input["form"] as String),
                input["text"] as String, input["minutes"] as String, input.long("modulus")).units
        } catch (_: MeterDomainException) { null }
    }

    @Test
    fun aReadingBetweenItsNeighbours() = LeanContract.replay("money/meter-verdict") { input ->
        val got = MeterValidation.checkMeter(policy(input), kind(input), input.long("modulus"), series(input, ::nanos),
            point(part(input["candidate"]), ::nanos))
        mapOf("state" to got.state.name, "flags" to got.flags.map { it.name }, "retroactive" to got.retroactive,
            "previous" to got.previous.orEmpty(), "next" to got.next.orEmpty())
    }

    @Test
    fun suspectReadingsAfterAChange() = LeanContract.replay("money/meter-reevaluate") { input ->
        val series = series(input, ::nanos)
        val changes = MeterValidation.reevaluateMeter(policy(input), kind(input), input.long("modulus"), series)
            .associateBy { it.id }
        series.map { one ->
            val now = changes[one.point.id]?.verdict
            mapOf("id" to one.point.id, "state" to (now?.state ?: one.state).name,
                "flags" to (now?.flags ?: one.flags).map { it.name })
        }
    }

    @Test
    fun theUsageAcrossSegments() = LeanContract.replay("money/meter-usage") { input ->
        val spans = (input["spans"] as List<*>).mapIndexed { i, raw ->
            val one = part(raw)
            MeterSpan("s$i", one["meter"] as String, SegmentReason.valueOf(one["reason"] as String),
                seconds(one["opened"] as Long), one["open"] as Long, one.long("closed")?.let(::seconds),
                one.long("close"))
        }
        // The store may answer in any order; the track sorts.
        val anchors = (input["anchors"] as List<*>).reversed().map { raw ->
            val one = part(raw)
            val at = seconds(one["occurred"] as Long)
            MeterAnchor("${one["id"]}", "s${one["span"]}", one["value"] as Long, at, at)
        }
        val track = MeterTrack.of(MeterKind.ODOMETER, spans, anchors)
        val from = seconds(input["from"] as Long)
        val to = seconds(input["to"] as Long)
        val between = track.between(from, to)
        fun why(figure: MeterFigure): String = figure.reason?.name.orEmpty()
        val before = track.cumulative(from)
        val after = track.cumulative(to)
        mapOf("between" to why(between), "betweenValue" to between.value, "before" to why(before),
            "beforeValue" to before.value, "after" to why(after), "afterValue" to after.value,
            "from" to (between.from?.toLong() ?: 0L), "to" to (between.to?.toLong() ?: 0L))
    }

    @Test
    fun aNewSegment() = LeanContract.replay("money/meter-boundary") { input ->
        val series = series(input, ::seconds)
        val modulus = input.long("modulus")
        val at = seconds(input["at"] as Long)
        val after = input["after"] as Long
        try {
            val got = when (input["plan"]) {
                "REPLACEMENT" -> MeterBoundaries.replacement(kind(input), modulus, series, at, input.long("final"),
                    input.long("newModulus"), after)
                "RESET" -> MeterBoundaries.reset(kind(input), modulus, series, at, input["final"] as Long, after)
                else -> MeterBoundaries.rollover(kind(input), modulus, series, input["target"] as String)
            }
            mapOf("previous" to got.previous, "close" to got.close, "open" to got.open,
                "implied" to got.implied.takeIf { got.reason == null })
        } catch (_: MeterDomainException) { null }
    }

    @Test
    fun theStatesOfATrip() = LeanContract.replay("money/trip-transition") { input ->
        try {
            val to = TripLifecycle.transition(TripState.parse(input["from"] as String),
                TripCommand.parse(input["command"] as String))
            mapOf("to" to to.name, "refusal" to "")
        } catch (refused: TripDomainException) { mapOf("to" to "", "refusal" to refused.failure.name) }
    }

    @Test
    fun theTimeOfARunningActivity() = LeanContract.replay("money/shift-clock") { input ->
        val policy = DriverClockPolicy(input["maximumGap"] as Long, input["tolerance"] as Long)
        var shift = DriverShift("shift", "owner", "origin", "vehicle", "America/Sao_Paulo")
        val answers = (input["commands"] as List<*>).map { raw ->
            val one = part(raw)
            try {
                val command = DriverShiftCommand("c${one["id"]}", DriverShiftAction.valueOf(one["action"] as String),
                    one["expected"] as Long,
                    DriverClock("boot-${one["boot"]}", one["mono"] as Long, one["wall"] as Long),
                    one.long("gap")?.let { "c$it" }, one.long("reviewed"))
                shift = shift.apply(command, policy).shift
                ""
            } catch (refused: IllegalStateException) {
                refused.message
            } catch (_: IllegalArgumentException) { "invalid" }
        }
        mapOf("answers" to answers, "state" to shift.state.name, "version" to shift.version,
            "active" to shift.activeMillis,
            "stated" to shift.manuallyReviewedMillis, "complete" to shift.completeWorkSeconds,
            "gaps" to shift.gaps.map {
                mapOf("id" to it.id.drop(1).toLong(), "reason" to it.reason, "reviewed" to it.reviewedWorkMillis)
            })
    }

    private fun part(value: Any?): Map<*, *> = value as Map<*, *>
    private fun Map<*, *>.long(key: String): Long? = this[key] as Long?
    private fun kind(input: Map<*, *>): MeterKind = MeterKind.parse(input["kind"] as String)
    private fun policy(input: Map<*, *>): MeterPlausibility =
        MeterPlausibility.of(input["limit"] as Long, input["skew"] as Long)
    private fun nanos(n: Long): Instant = Instant.ofEpochSecond(0, n)
    private fun seconds(n: Long): Instant = Instant.parse("2026-11-10T08:00:00Z").plusSeconds(n)
    private fun point(one: Map<*, *>, at: (Long) -> Instant): MeterPoint =
        MeterPoint(one["id"] as String, one["value"] as Long, at(one["occurred"] as Long), at(one["received"] as Long))
    private fun series(input: Map<*, *>, at: (Long) -> Instant): List<MeterSeriesEntry> =
        (input["series"] as List<*>).map { raw ->
            val one = part(raw)
            MeterSeriesEntry(point(one, at), ReadingState.parse(one["state"] as String),
                (one["flags"] as List<*>).map { ReadingFlag.valueOf(it as String) })
        }
}
