package com.anpfuel.domain.coins

import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CommunityVisitsTest {
    private val near = MissionList(
        20,
        listOf(mission("c", 1400.0), mission("a", 350.0), mission("a", 350.0), mission("d", 2100.0), mission("b", 800.0), mission("e", 3000.0)),
    )

    @Test
    fun `nearest mission is the hero and three rows follow`() {
        val board = MissionBoard.of(near)
        assertEquals("a", board.hero?.stationId)
        assertTrue(board.heroIsNearest)
        assertEquals(listOf("b", "c", "d"), board.rows.map { it.stationId })
        assertEquals(listOf("a", "b", "c", "d", "e"), board.all.map { it.stationId })
        assertEquals(20, board.coins)
    }

    @Test
    fun `missions of a city go by name and never claim to be near`() {
        val board = MissionBoard.of(MissionList(20, listOf(mission("1", name = "Zé"), mission("2", name = "Álamo"), mission("3", name = "beta"))))
        assertEquals(listOf("2", "3", "1"), board.all.map { it.stationId })
        assertFalse(board.heroIsNearest)
    }

    @Test
    fun `a station sent just now is no mission and an empty list has no hero`() {
        assertEquals("b", MissionBoard.of(near, sent = setOf("a")).hero?.stationId)
        assertNull(MissionBoard.of(MissionList(20, listOf(mission("a"))), sent = setOf("a")).hero)
        assertEquals(MissionBoard.EMPTY, MissionBoard.of(null))
    }

    @Test
    fun `days without price use calendar days`() {
        listOf(TODAY.minusDays(9) to 9, TODAY to 0, TODAY.plusDays(1) to 0, null to null).forEach { (last: LocalDate?, expected: Int?) ->
            assertEquals(expected, mission("a", last = last).daysWithoutPrice(TODAY))
        }
        assertFalse(mission("a", pin = false).hasPin)
    }

    @Test
    fun `the tab without the program is the tab of today`() {
        assertEquals(CommunityTab.Today, CommunityTab.of(CoinsProgram.Unavailable, near, standing(), NOW))
        assertEquals(CommunityTab.Today, CommunityTab.of(CoinsProgram.Paused(65, 20, true, wallet(enabled = false)), near, standing(), NOW))
    }

    @Test
    fun `the tab shows room and guardian only from real answers`() {
        val titles = listOf(OwnGuardianship("1", "Posto B", 4), OwnGuardianship("2", "Posto A", 4), OwnGuardianship("3", "Posto C", 3))
        val tab = CommunityTab.of(joined(), near, standing(guardianOf = titles), NOW, setOf("a")) as CommunityTab.WithCoins
        assertEquals("b", tab.board.hero?.stationId)
        assertEquals(EarningRoom.Open(2), tab.room)
        assertEquals(35, tab.exchange?.missingCoins)
        assertEquals("Posto A", tab.guardian?.stationName)

        val guest = CommunityTab.of(CoinsProgram.NotJoined(false), near, null, NOW) as CommunityTab.WithCoins
        assertEquals("a", guest.board.hero?.stationId)
        assertNull(guest.room ?: guest.exchange ?: guest.guardian ?: guest.standing)

        val represents = joined(wallet(ownStations = setOf("b"), visits = listOf(visit(CoinVisitState.OPEN))))
        val own = CommunityTab.of(represents, near, null, NOW, setOf("a")) as CommunityTab.WithCoins
        assertEquals("c", own.board.hero?.stationId, "B-BR-COIN-07: the own station is no mission")
        assertEquals(EarningRoom.Open(1), own.room)

        val stale = CommunityTab.of(joined().copy(lastKnownAt = NOW), null, standing(), NOW) as CommunityTab.WithCoins
        assertNull(stale.room, "yesterday's limits promise nothing")
        assertEquals(35, stale.exchange?.missingCoins)
        assertNull(stale.board.hero ?: stale.guardian)
    }

    @Test
    fun `B-BR-COIN-09 a mission names no amount to who can earn no more now`() {
        fun coins(wallet: CoinsWallet, lastKnownAt: Instant? = null, unpaid: Set<String> = emptySet()) =
            (CommunityTab.of(joined(wallet).copy(lastKnownAt = lastKnownAt), near, null, NOW, unpaid = unpaid) as CommunityTab.WithCoins).board
                .also { assertEquals("a", it.hero?.stationId, "the station still needs its price") }.coins
        val settling = List(2) { visit(CoinVisitState.OPEN, station = "s$it") }
        listOf(
            wallet() to 20,
            wallet(dayVisits = 3) to null,
            wallet(visits = settling) to null,
            wallet(weekCoins = 100) to null,
            wallet(suspended = true) to null,
        ).forEach { (wallet, expected) -> assertEquals(expected, coins(wallet), "$wallet") }
        assertEquals(20, coins(wallet(visits = settling), unpaid = setOf("s0")))
        assertEquals(20, coins(wallet(dayVisits = 3), lastKnownAt = NOW), "the limits of an old answer are not those of now")
        assertEquals(20, MissionBoard.of(near).coins)
    }

    @Test
    fun `goal marks`() {
        listOf(
            goal(0) to Triple(0f, false, false), goal(6) to Triple(0.5f, true, false),
            goal(12) to Triple(1f, true, true), goal(30) to Triple(1f, true, true), goal(2, 5) to Triple(0.4f, false, false),
        ).forEach { (goal, expected) -> assertEquals(expected, Triple(goal.fraction, goal.halfReached, goal.reached)) }
    }

    @Test
    fun `podium holds none to three drivers and the own row appears once`() {
        val own = "aaaa-bbbb-0004"
        val five = MonthlyRanking(MONTH, listOf(driver(1, 18), driver(2, 14), driver(3, 11), driver(4, 9), driver(5, 6)))
        val board = RankingBoard.of(five, DriverArea.CITY, own, standing(9, 4))
        assertEquals(listOf(1, 2, 3), board.podium.map { it.entry.place })
        assertEquals(listOf(4 to true, 5 to false), board.rows.map { it.entry.place to it.own })
        assertNull(board.ownBelow)

        assertEquals(listOf(true, false), RankingBoard.of(five, DriverArea.CITY, null, standing(9, 4)).rows.map { it.own })
        val moved = RankingBoard.of(five, DriverArea.CITY, null, standing(10, 4))
        assertTrue(moved.rows.none { it.own } && moved.ownBelow == null, "a changed count is not guessed and not repeated")
        assertTrue(RankingBoard.of(five, DriverArea.CITY, "aaaa-bbbb-0002", null).podium[1].own)

        assertEquals(OwnRankingRow(30, 12), RankingBoard.of(five, DriverArea.STATE, own.replace('4', '9'), standing()).ownBelow)
        assertNull(RankingBoard.of(five, DriverArea.BRAZIL, "zzzz-zzzz-zzzz", standing()).ownBelow)
        assertEquals(OwnRankingRow(null, 3), RankingBoard.of(five, DriverArea.CITY, "zzzz-zzzz-zzzz", standing(3, null, null)).ownBelow)
        assertNull(RankingBoard.of(five, DriverArea.CITY, "zzzz-zzzz-zzzz", standing(0, null, null)).ownBelow)
        assertNull(RankingBoard.of(five, DriverArea.CITY, "zzzz-zzzz-zzzz", standing(9, 40, month = MONTH.minusMonths(1))).ownBelow)

        listOf(0, 1, 2).forEach { count ->
            val few = RankingBoard.of(MonthlyRanking(MONTH, five.drivers.take(count)), DriverArea.CITY, null, null)
            assertEquals(count, few.podium.size)
            assertTrue(few.rows.isEmpty())
            assertEquals(count == 0, few.empty)
        }
    }

    @Test
    fun `invalid community data is refused and a position never prints`() {
        assertEquals("Near(private)", MissionQuery.Near(-12.5, -55.7).toString())
        assertEquals(CITY, MissionQuery.InCity(CITY).city)
        assertEquals(4, StationGuardian(DriverProfile("aaaa-bbbb-cccc", 0, false), 4).days)
        listOf<() -> Any>(
            { MissionQuery.Near(91.0, 0.0) }, { MissionQuery.Near(0.0, Double.NaN) },
            { CommunityMission("a", "A", 1.0, null, null, null) }, { mission("a", -1.0) }, { mission(" ") },
            { MissionList(0, emptyList()) }, { goal(1, 0) }, { AreaStanding(0, 1) }, { AreaStanding(1, -1) },
            { OwnGuardianship("a", "A", 0) }, { driver(0, 1) }, { driver(1, 0) },
            { StationGuardian(DriverProfile("aaaa-bbbb-cccc", 0, false), 0) },
            { MonthlyRanking(MONTH, listOf(driver(2, 5), driver(1, 4))) }, { MonthlyRanking(MONTH, listOf(driver(1, 4), driver(2, 5))) },
        ).forEach { build -> assertThrows(IllegalArgumentException::class.java) { build() } }
    }

    @Test
    fun `a goal of another city is never compared`() {
        val other = goal(5).copy(city = FeedCity("3550308", BrazilianState.SAO_PAULO, "São Paulo"))
        assertEquals(SentGoal.Progress(goal(6)), SentGoal.of(other, goal(6)))
    }
}
