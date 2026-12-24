package com.anpfuel.app.coins

import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWalletView
import com.anpfuel.domain.coins.CommunityTab
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.RankingBoard
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** The example answers go through the real rules and give the numbers of the approved pictures. */
class InMemoryCoinsTest {
    private val now = Instant.parse("2026-12-22T13:00:00Z")
    private val city = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")
    private val coins = InMemoryCoins(now)

    @Test
    fun `the community tab reads like the approved picture`() = runTest {
        val missions = coins.missions(MissionQuery.Near(-12.55, -55.72))
        val program = CoinsProgram.of(true, CoinsWalletView.Current(coins.wallet("a").valueOrNull()!!), missions)
        val standing = coins.standing("a", city).valueOrNull()
        val tab = CommunityTab.of(program, missions.valueOrNull(), standing, now) as CommunityTab.WithCoins
        assertEquals("Posto Avenida", tab.board.hero?.stationName)
        assertEquals(listOf("Posto do Trevo", "Posto Industrial", "Posto São Jorge"), tab.board.rows.map { it.stationName })
        assertEquals(35, tab.exchange?.missingCoins)
        assertEquals("Posto Central", tab.guardian?.stationName)
        val board = RankingBoard.of(coins.monthlyRanking(DriverRanking(DriverArea.CITY, city)).valueOrNull()!!, DriverArea.CITY, null, standing)
        assertEquals(listOf(true, false, false, false), board.rows.map { it.own })
    }

    @Test
    fun `one phone serves one account and an operation spends once`() = runTest {
        assertEquals(true, coins.join("a", "phone", InMemoryCoins.TERMS).valueOrNull()?.joined)
        assertEquals(CoinsResult.Failed(CoinsFailure.DEVICE_IN_USE), coins.join("b", "phone", InMemoryCoins.TERMS))
        assertEquals(CoinsResult.Failed(CoinsFailure.INSUFFICIENT_BALANCE), coins.redeem("a", InMemoryCoins.OFFER, "1"))
        coins.balance = 200
        val first = coins.redeem("a", InMemoryCoins.OFFER, "2")
        assertEquals(first, coins.redeem("a", InMemoryCoins.OFFER, "2"))
        assertEquals(100, coins.balance)
        coins.failure = CoinsFailure.OFFLINE
        assertEquals(CoinsResult.Failed(CoinsFailure.OFFLINE), coins.wallet("a"))
    }
}
