package com.anpfuel.application.usecase.coins

import com.anpfuel.domain.coins.AreaStanding
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentStation
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DeviceLocation
import io.mockk.coEvery
import io.mockk.mockk
import java.time.Duration
import java.time.YearMonth
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CommunityMissionsTest {
    private val city = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")
    private val list = MissionList(20, listOf(CommunityMission("s", "Posto", -12.5, -55.7, 350.0, null)))
    private val gateway = mockk<CommunityMissionsGateway>()
    private val sessions = Sessions()
    private var now = NOW
    private val missions = CommunityMissions(gateway, sessions) { now }

    @Test
    fun `a position wins over the city and nothing is asked without both`() = runTest {
        val queries = mutableListOf<MissionQuery>()
        coEvery { gateway.missions(capture(queries)) } returns CoinsResult.Ok(list)
        assertNull(missions.missions(null, null))
        missions.missions(DeviceLocation.of(-12.5, -55.7), city)
        missions.missions(null, city)
        assertTrue(queries[0] is MissionQuery.Near)
        assertEquals(listOf(MissionQuery.InCity(city)), queries.drop(1))
    }

    @Test
    fun `missions of ten minutes ago prove nothing and a failure keeps the last ones`() = runTest {
        assertNull(missions.recentMissions())
        coEvery { gateway.missions(any()) } returns CoinsResult.Ok(list)
        missions.missions(null, city)
        coEvery { gateway.missions(any()) } returns CoinsResult.Failed(CoinsFailure.OFFLINE)
        assertEquals(CoinsResult.Failed(CoinsFailure.OFFLINE), missions.missions(null, city))
        now = NOW.plus(CommunityMissions.MISSIONS_VALID)
        assertEquals(list, missions.recentMissions())
        now = now.plusSeconds(1)
        assertNull(missions.recentMissions())
        now = NOW.minusSeconds(1)
        assertNull(missions.recentMissions(), "a clock that moved back proves nothing")
    }

    @Test
    fun `the recent missions of a city serve only that city and the ones nearby serve every city`() = runTest {
        val other = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiaba")
        coEvery { gateway.missions(any()) } returns CoinsResult.Ok(list)
        missions.missions(null, city)
        assertEquals(listOf(list, null, null), listOf(city, other, null).map(missions::recentMissions))
        missions.missions(DeviceLocation.of(-12.5, -55.7), city)
        assertEquals(listOf(list, list, list), listOf(city, other, null).map(missions::recentMissions))
        now = NOW.plus(CommunityMissions.MISSIONS_VALID).plusSeconds(1)
        assertNull(missions.recentMissions(city))
    }

    @Test
    fun `B-BR-COIN-09 a visit that was told to earn nothing takes no place of the day`() {
        missions.markSent(SentStation("far", SentCoins.None(NoCoinsYet.NO_LOCATION), null))
        missions.markSent(SentStation("s", SentCoins.Pending(20), null))
        missions.markSent("other")
        assertEquals(setOf("far"), missions.unpaid())
        assertEquals(setOf("far", "s", "other"), missions.sent())
        missions.markSent(SentStation("far", SentCoins.Checking, null))
        assertEquals(emptySet<String>(), missions.unpaid())
    }

    @Test
    fun `a sent station comes back after an hour`() {
        missions.markSent("s")
        now = NOW.plus(CommunityMissions.SENT_VALID)
        assertEquals(setOf("s"), missions.sent())
        now = now.plus(Duration.ofSeconds(1))
        assertEquals(emptySet<String>(), missions.sent())
    }

    @Test
    fun `the last sent station keeps what was said about it for the same hour`() {
        val sent = SentStation("s", SentCoins.Pending(20), list.missions.first())
        missions.markSent(sent)
        assertEquals(setOf("s"), missions.sent())
        assertEquals(sent, missions.lastSent("s"))
        assertNull(missions.lastSent("other"))
        now = NOW.plus(CommunityMissions.SENT_VALID).plusSeconds(1)
        assertNull(missions.lastSent("s"))
    }

    @Test
    fun `standing needs the same account from start to end`() = runTest {
        val standing = OwnStanding(YearMonth.of(2026, 12), AreaStanding(4, 9), AreaStanding(null, null), AreaStanding(null, null), emptyList())
        coEvery { gateway.standing("a", city) } returns CoinsResult.Ok(standing)
        assertEquals(CoinsResult.Ok(standing), missions.standing(city))
        coEvery { gateway.standing("a", city) } coAnswers { sessions.account = "b"; CoinsResult.Ok(standing) }
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), missions.standing(city))
        sessions.account = null
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), missions.standing(city))
    }
}
