package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.tracking.BufferedFix
import com.anpfuel.domain.enterprise.tracking.LocationPermission
import com.anpfuel.domain.enterprise.tracking.SessionBuffer
import com.anpfuel.domain.enterprise.tracking.StoredTrackingTransition
import com.anpfuel.domain.enterprise.tracking.TrackingActor
import com.anpfuel.domain.enterprise.tracking.TrackingBatching
import com.anpfuel.domain.enterprise.tracking.TrackingCause
import com.anpfuel.domain.enterprise.tracking.TrackingDevice
import com.anpfuel.domain.enterprise.tracking.TrackingDomainException
import com.anpfuel.domain.enterprise.tracking.TrackingDriverAction
import com.anpfuel.domain.enterprise.tracking.TrackingDropped
import com.anpfuel.domain.enterprise.tracking.TrackingEvent
import com.anpfuel.domain.enterprise.tracking.TrackingGap
import com.anpfuel.domain.enterprise.tracking.TrackingGapReason
import com.anpfuel.domain.enterprise.tracking.TrackingInterruptions
import com.anpfuel.domain.enterprise.tracking.TrackingObservation
import com.anpfuel.domain.enterprise.tracking.TrackingOpenInput
import com.anpfuel.domain.enterprise.tracking.TrackingOrigin
import com.anpfuel.domain.enterprise.tracking.TrackingPolicy
import com.anpfuel.domain.enterprise.tracking.TrackingSampler
import com.anpfuel.domain.enterprise.tracking.TrackingSession
import com.anpfuel.domain.enterprise.tracking.TrackingSessionRef
import com.anpfuel.domain.enterprise.tracking.TrackingSessionState
import com.anpfuel.domain.enterprise.tracking.TrackingTripFacts
import com.anpfuel.domain.enterprise.trip.MembershipRef
import com.anpfuel.domain.enterprise.trip.TripRef
import com.anpfuel.domain.enterprise.trip.TripState
import java.time.Instant
import org.junit.jupiter.api.Test

/** What the phone records of a trip,
    against contracts/lean/Abastevo/Rules/Emp5Sampler.lean and Emp5Interruption.lean. */
class LeanEmp5TrackingContractTest {
    private val origin: Instant = Instant.parse("2026-11-13T00:00:00Z")

    private fun id(n: Long): String = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun at(millis: Long): Instant = origin.plusMillis(millis)
    private fun millis(at: Instant): Long = at.toEpochMilli() - origin.toEpochMilli()
    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long
    private fun Map<String, Any?>.word(key: String): String? = (this[key] as String).ifEmpty { null }

    @Suppress("UNCHECKED_CAST")
    private fun rows(raw: Any?): List<Map<String, Any?>> = raw as List<Map<String, Any?>>

    private fun fix(at: Long) = BufferedFix(at(at), at, 0, 0, 5, null, null, false)
    private fun gap(reason: String, start: Long, end: Long?) = TrackingGap(TrackingGapReason.valueOf(reason), at(start),
        end?.let(::at))
    private fun buffer(pending: List<BufferedFix>, gaps: List<TrackingGap> = emptyList()) =
        SessionBuffer(id(1), id(2), "boot-1", 1, pending, TrackingDropped(), null, null, null, null, null, gaps)

    /** B-BR-EMP-501, 502, 503, 505 and 546: every report of the phone,
        the watchdog between them and the end of the period. */
    @Test
    fun theFixesThatThePhoneRecords() = LeanContract.replay("emp5/track-record") { input ->
        val start = input.long("start")
        val waiting = input.long("waiting")
        var buffer = buffer((0 until waiting).map { fix(start - waiting + it) })
        val outcomes = mutableListOf<String>()
        for (event in rows(input["events"])) {
            val now = event.long("now")
            if (event["kind"] == "TICK") {
                buffer = TrackingSampler.tick(buffer, at(now), event["enabled"] as Boolean, at(start))
                continue
            }
            val observation = TrackingObservation(
                (event["place"] as Long?)?.let { it / 10_000_000.0 } ?: Double.NaN, 0.0,
                (event["accuracy"] as Long?)?.toFloat(), (event["speed"] as Long?)?.let { it / 100f },
                (event["bearing"] as Long?)?.toFloat(), event["mock"] as Boolean, now - event.long("age"),
            )
            val (next, outcome) = TrackingSampler.observe(buffer, observation,
                LocationPermission.valueOf(event["precision"] as String),
                event["economy"] as Boolean, at(start), now, at(now))
            buffer = next
            outcomes += outcome.name
        }
        (input["stop"] as Long?)?.let { buffer = TrackingSampler.closePeriod(buffer, at(it)) }
        mapOf(
            "outcomes" to outcomes.toList(),
            "fixes" to buffer.pending.drop(waiting.toInt()).map { fix ->
                mapOf("at" to millis(fix.at), "place" to fix.latE7.toLong(), "accuracy" to fix.accuracyMetres.toLong(),
                    "speed" to fix.speedCmPerSecond?.toLong(), "bearing" to fix.bearingDegrees?.toLong(),
                        "coarse" to fix.coarse)
            },
            "gaps" to buffer.gaps.map { mapOf("reason" to it.reason.name, "start" to millis(it.start),
                "end" to it.end?.let(::millis)) },
            "dropped" to listOf(buffer.dropped.accuracy, buffer.dropped.stale, buffer.dropped.jump,
                buffer.dropped.mock),
            "overflow" to buffer.overflow,
        )
    }

    /** B-BR-EMP-504 and 547: every waiting fix leaves once, in order, in batches that do not cross a gap. */
    @Test
    fun theBatchesOfTheTrack() = LeanContract.replay("emp5/track-batches") { input ->
        val gaps = (input["gaps"] as List<*>).map { gap("SIGNAL_LOST", it as Long, it) }
        var pending = (input["pending"] as List<*>).map { fix(it as Long) }
        val batches = mutableListOf<List<Long>>()
        while (pending.isNotEmpty()) {
            val run = TrackingBatching.nextRun(buffer(pending, gaps))
            check(run.isNotEmpty()) { "a waiting fix never leaves" }
            batches += run.map { millis(it.at) }
            pending = pending.drop(run.size)
        }
        batches.toList()
    }

    /** B-BR-EMP-546: a fix is never finer than the permission of its period or of its report. */
    @Test
    fun thePrecisionOfAFix() = LeanContract.replay("emp5/fix-precision") { input ->
        fun permission(key: String) = (input[key] as String?)?.let(LocationPermission::parse)
        TrackingInterruptions.fixPrecision(permission("period"), permission("granted"))?.name
    }

    /** B-BR-EMP-545: a gap of an earlier run ends with that run. */
    @Test
    fun theGapOfAnEarlierRun() = LeanContract.replay("emp5/track-run") { input ->
        val gaps = rows(input["gaps"]).map { gap(it["reason"] as String, it.long("start"), it["end"] as Long?) }
        TrackingInterruptions.enterRun(buffer(emptyList(), gaps), at(input.long("runStart")),
            (input["previousEnd"] as Long?)?.let(::at))
            .gaps.map { mapOf("reason" to it.reason.name, "start" to millis(it.start), "end" to it.end?.let(::millis)) }
    }

    private fun minute(n: Long): Instant = origin.plusSeconds(60 * n)

    private fun facts(row: Map<String, Any?>, trip: Long) = TrackingTripFacts(TripRef(id(901), id(20 + trip)),
        MembershipRef(id(901), id(30 + row.long("driver"))), row.word("state")?.let { TripState.valueOf(it) })

    private fun author(row: Map<String, Any?>) = MembershipRef(id(901), id(30 + row.long("author")))
    private fun origin(row: Map<String, Any?>) = row.word("origin")?.let { TrackingOrigin.valueOf(it) }

    private fun step(session: TrackingSession, order: Map<String, Any?>): TrackingSession {
        val scope = id(900 + order.long("organization"))
        val trip = facts(order, order.long("trip"))
        val at = minute(order.long("minute"))
        val action = TrackingDriverAction(trip, author(order), origin(order),
            TrackingDevice(order.word("permission")?.let { LocationPermission.valueOf(it) },
                order["visible"] as Boolean), at)
        val event = TrackingEvent(trip, order.word("cause")?.let { TrackingCause.valueOf(it) }, author(order), at)
        return when (order["kind"]) {
            "START" -> session.start(scope, action)
            "RESUME" -> session.resume(scope, action)
            "SUSPEND" -> session.suspend(scope, event)
            "INTERRUPT" -> session.interrupt(scope, event)
            "REDUCE" -> session.reducePrecision(scope, event)
            "END" -> session.end(scope, event)
            "FOLLOW" -> session.follow(scope, trip, at)
            else -> error("unknown order ${order["kind"]}")
        }
    }

    /** B-BR-EMP-500 and 547: only the driver on the trip screen starts a recording,
        and only then the phone collects. */
    @Test
    fun theSessionOfThePhone() = LeanContract.replay("emp5/phone-session") { input ->
        val opened = try {
            TrackingSession.open(id(900 + input.long("organization")),
                TrackingOpenInput(TrackingSessionRef(id(901), id(9)),
                facts(input, 1), author(input), origin(input), input.word("policy")?.let { TrackingPolicy.valueOf(it) },
                    minute(0)))
        } catch (refused: TrackingDomainException) {
            return@replay mapOf("opening" to refused.failure.name, "answers" to emptyList<String>(), "state" to "",
                "collecting" to "NO")
        }
        var session = opened
        val answers = rows(input["orders"]).map { order ->
            try {
                session = step(session, order)
                ""
            } catch (refused: TrackingDomainException) {
                refused.failure.name
            }
        }
        val running = TrackingTripFacts(TripRef(id(901), id(21)), MembershipRef(id(901), id(31)), TripState.IN_PROGRESS)
        mapOf("opening" to "", "answers" to answers, "state" to session.state.name,
            "collecting" to (session.collecting(id(901), running)?.name ?: "NO"))
    }

    /** B-BR-EMP-544: the times without recording and what the phone says about each. */
    @Test
    fun theInterruptionsOfATrip() = LeanContract.replay("emp5/interruptions") { input ->
        val stored = rows(input["rows"]).mapIndexed { n, row ->
            StoredTrackingTransition(TrackingSessionState.valueOf(row["state"] as String),
                row.word("cause")?.let { TrackingCause.valueOf(it) },
                TrackingActor.DEVICE, null, minute(row.long("minute")), id(100L + n))
        }
        fun back(at: Instant) = (at.epochSecond - origin.epochSecond) / 60
        TrackingInterruptions.of(stored).map {
            mapOf("state" to it.state.name, "cause" to it.cause.name, "start" to back(it.start),
                "stop" to it.end?.let(::back))
        }
    }

    /** B-BR-EMP-544: the cause that the phone can prove when nothing collects any more. */
    @Test
    fun theCauseOfAnInterruption() = LeanContract.replay("emp5/interruption-cause") { input ->
        TrackingInterruptions.observedCause((input["boots"] as List<*>).map { "boot-$it" }, "boot-${input["boot"]}",
            (input["permission"] as String?)?.let(LocationPermission::parse), input["visible"] as Boolean?).name
    }
}
