package com.anpfuel.domain.coins

import java.time.Duration
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class PriceSentTest {
    private val missions = MissionList(20, listOf(mission("a", 40.0, last = TODAY.minusDays(9)), mission("b", 800.0), mission("nopin", 900.0, pin = false)))
    private val facts = PriceSentFacts(
        stationId = "a", program = joined(), missionsBefore = missions, locationSent = true, externalCamera = false,
        goalBefore = goal(5), goalAfter = goal(6), standingAfter = standing(), now = NOW,
    )

    private val MIDNIGHT = Instant.parse("2026-12-23T03:00:00Z")
    private fun at(meters: Double?) = MissionList(20, listOf(mission("a", meters)))

    @Test
    fun `an amount appears only when nothing visible contradicts it`() {
        fun with(wallet: CoinsWallet) = facts.copy(program = joined(wallet))
        val checking = SentCoins.Checking
        listOf(
            "mission, joined, location" to facts to SentCoins.Pending(20),
            "not a mission" to facts.copy(stationId = "z") to checking,
            "missions not read" to facts.copy(missionsBefore = null) to checking,
            "missions without amount" to facts.copy(missionsBefore = missions.copy(coins = null)) to checking,
            "system camera goes to a person" to facts.copy(externalCamera = true) to checking,
            "station without a pin goes to a person" to facts.copy(stationId = "nopin") to checking,
            "near for every accuracy" to facts.copy(missionsBefore = at(150.0)) to SentCoins.Pending(20),
            "near only with a poor accuracy" to facts.copy(missionsBefore = at(151.0)) to checking,
            "distance not known" to facts.copy(missionsBefore = at(null)) to checking,
            "the price is still validated" to facts.copy(stillValidating = true) to checking,
            "ten minutes of review" to facts.copy(readAt = NOW.minus(Duration.ofMinutes(10))) to SentCoins.Pending(20),
            "a longer review" to facts.copy(readAt = NOW.minus(Duration.ofMinutes(11))) to checking,
            "a limit of hours ago" to with(wallet(dayVisits = 3)).copy(readAt = NOW.minus(Duration.ofHours(6))) to checking,
            "the coin day changed" to facts.copy(readAt = MIDNIGHT.minusSeconds(60), now = MIDNIGHT) to checking,
            "last known wallet" to facts.copy(program = joined().copy(lastKnownAt = NOW)) to checking,
            "wallet never read in this process" to facts.copy(program = CoinsProgram.Joined(65, 0, null, NOW)) to checking,
            "no location" to facts.copy(locationSent = false) to SentCoins.None(NoCoinsYet.NO_LOCATION),
            "not joined" to facts.copy(program = CoinsProgram.NotJoined(true)) to SentCoins.None(NoCoinsYet.NOT_JOINED),
            "day full" to with(wallet(dayVisits = 3)) to SentCoins.None(NoCoinsYet.DAY_FULL),
            "week full" to with(wallet(weekCoins = 100)) to SentCoins.None(NoCoinsYet.WEEK_FULL),
            "suspended" to with(wallet(suspended = true)) to SentCoins.None(NoCoinsYet.SUSPENDED),
            "the week limit would cut it" to with(wallet(weekCoins = 81)) to checking,
            "exactly the rest of the week" to with(wallet(weekCoins = 80)) to SentCoins.Pending(20),
            "two stations still settling fill the day" to
                with(wallet(visits = List(2) { visit(CoinVisitState.OPEN, station = "s$it") })) to checking,
            "two photos of one station still settling are one" to
                with(wallet(visits = List(2) { visit(CoinVisitState.OPEN) })) to SentCoins.Pending(20),
            "of those two, one earns nothing" to
                with(wallet(visits = listOf(visit(CoinVisitState.OPEN), visit(CoinVisitState.OPEN, station = "no-location"))))
                    .copy(unpaid = setOf("no-location")) to SentCoins.Pending(20),
            "blocked by community trust" to
                with(wallet(offers = listOf(offer(CoinsExchangeReason.SUSPENDED)))) to SentCoins.None(NoCoinsYet.SUSPENDED),
            "own station" to with(wallet(ownStations = setOf("a"))) to SentCoins.None(NoCoinsYet.OWN_STATION),
            "own station without location" to
                with(wallet(ownStations = setOf("a"))).copy(locationSent = false) to SentCoins.None(NoCoinsYet.OWN_STATION),
            "the program was turned off" to facts.copy(program = CoinsProgram.Paused(65, 20, true, null)) to null,
            "one still settling leaves room" to with(wallet(visits = listOf(visit(CoinVisitState.OPEN)))) to SentCoins.Pending(20),
            "one settling may use the rest of the week" to
                with(wallet(weekCoins = 80, visits = listOf(visit(CoinVisitState.OPEN)))) to checking,
            "yesterday's open visit is not of today" to
                with(wallet(dayVisits = 2, visits = listOf(visit(CoinVisitState.OPEN, at = NOW.minus(Duration.ofDays(1)))))) to SentCoins.Pending(20),
        ).forEach { (case, expected) -> assertEquals(expected, SentCoins.of(case.second), case.first) }
    }

    @Test
    fun `the person is credited with a mark only when the reads prove it`() {
        listOf(
            Triple(goal(5), goal(6), SentGoal.HalfReached(goal(6))),
            Triple(goal(11), goal(12), SentGoal.Completed(goal(12))),
            Triple(goal(2, 5), goal(3, 5), SentGoal.HalfReached(goal(3, 5))),
            Triple(goal(0, 1), goal(1, 1), SentGoal.Completed(goal(1, 1))),
            Triple(goal(6), goal(7), SentGoal.Progress(goal(7))),
            Triple(goal(4), goal(6), SentGoal.Progress(goal(6))),
            Triple(goal(6), goal(6), SentGoal.Progress(goal(6))),
            Triple(goal(5, 11), goal(6), SentGoal.Progress(goal(6))),
            Triple(goal(13), goal(14), SentGoal.Progress(goal(14))),
            Triple(null, goal(6), SentGoal.Progress(goal(6))),
        ).forEach { (before, after, expected) ->
            val said = SentGoal.of(before, after)
            assertEquals(expected, said)
            assertEquals(after, said?.goal)
        }
        assertNull(SentGoal.of(goal(5), null))
    }

    @Test
    fun `visits line`() {
        listOf(
            standing() to SentVisits(MONTH, 10, 4, 3, 1),
            standing(10, 4, 15) to SentVisits(MONTH, 10, 4, 3, 5),
            standing(10, 4, 10) to SentVisits(MONTH, 10, 4, 3, 1),
            standing(10, 1, null) to SentVisits(MONTH, 10, 1, null, null),
            standing(10, 1, 12) to SentVisits(MONTH, 10, 1, null, null),
            standing(10, null, 12) to SentVisits(MONTH, 10, null, null, null),
            standing(0, null, null) to null,
            standing(null, 4, 12) to null,
            null to null,
        ).forEach { (standing, expected) -> assertEquals(expected, SentVisits.of(standing)) }
    }

    @Test
    fun `summary names the mission sent and the next one`() {
        val summary = PriceSentSummary.of(facts)!!
        assertEquals(9, summary.daysWithoutPrice)
        assertEquals("a", summary.mission?.stationId)
        assertEquals("b", summary.next?.stationId)
        assertEquals("nopin", PriceSentSummary.of(facts, sent = setOf("b"))?.next?.stationId)
        val represents = facts.copy(program = joined(wallet(ownStations = setOf("b"))))
        assertEquals("nopin", PriceSentSummary.of(represents)?.next?.stationId, "B-BR-COIN-07")
        assertEquals(SentVisits(MONTH, 10, 4, 3, 1), summary.visits)
        val plain = PriceSentSummary.of(facts.copy(stationId = "z", goalAfter = null, standingAfter = null))!!
        assertNull(plain.goal ?: plain.visits ?: plain.mission ?: plain.daysWithoutPrice)
        assertEquals("a", plain.next?.stationId)
        assertNull(PriceSentSummary.of(facts.copy(program = CoinsProgram.Unavailable)))
        val late = PriceSentSummary.of(facts.copy(readAt = NOW.minus(Duration.ofHours(6))))!!
        assertNull(late.mission ?: late.daysWithoutPrice)
        assertEquals(SentGoal.Progress(goal(6)), late.goal)
        assertEquals("b", late.next?.stationId)
    }
}
