package com.anpfuel.data.remote.coins

import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverRanking
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.time.Duration
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** B-BR-COIN-19: a server without the program costs one request for each route in ten minutes. */
class CoinsClosedMemoryTest {
    private val coins = mockk<CoinsGateway>()
    private val community = mockk<CommunityMissionsGateway>()
    private var now = Instant.parse("2026-12-22T15:00:00Z")
    private val memory = CoinsClosedMemory(coins, community) { now }
    private val off = CoinsResult.Failed(CoinsFailure.OFF)
    private val city = MissionQuery.InCity(CITY)
    private val near = MissionQuery.Near(-12.5, -55.7)

    private fun wallet(enabled: Boolean): CoinsResult<CoinsWallet> =
        CoinsResult.Ok(CoinsJson.wallet(CoinsServerFixture.example("coins-wallet-valid").put("enabled", enabled)))

    @Test
    fun `an older server is asked once for each route`() = runTest {
        coEvery { coins.wallet(any()) } returns off
        coEvery { community.missions(any()) } returns off
        coEvery { community.goal(any()) } returns off
        coEvery { community.monthlyRanking(any()) } returns off
        coEvery { community.guardian(any()) } returns off
        coEvery { community.standing(any(), any()) } returns off
        repeat(3) { round ->
            assertEquals(off, memory.wallet("account-$round"))
            assertEquals(off, memory.missions(if (round == 1) near else city))
            assertEquals(off, memory.goal(CITY))
            assertEquals(off, memory.monthlyRanking(DriverRanking(DriverArea.entries[round], CITY)))
            assertEquals(off, memory.guardian("station-$round"))
            assertEquals(off, memory.standing("account-$round", CITY))
        }
        coVerify(exactly = 1) {
            coins.wallet(any())
            community.missions(any())
            community.goal(any())
            community.monthlyRanking(any())
            community.guardian(any())
            community.standing(any(), any())
        }
        now += CoinsClosedMemory.CLOSED_FOR + Duration.ofSeconds(1)
        memory.wallet("a")
        now -= Duration.ofDays(1)
        memory.wallet("a")
        coVerify(exactly = 3) { coins.wallet(any()) }
    }

    @Test
    fun `a program that is switched off is remembered for the same account and city`() = runTest {
        coEvery { coins.wallet(any()) } returns wallet(enabled = false)
        coEvery { community.missions(any()) } returns CoinsResult.Ok(MissionList(null, emptyList()))
        repeat(3) { memory.wallet("a") }
        memory.wallet("b")
        coVerify(exactly = 1) { coins.wallet("a") }
        coVerify(exactly = 1) { coins.wallet("b") }
        repeat(3) { memory.missions(city) }
        coVerify(exactly = 1) { community.missions(city) }
        memory.missions(MissionQuery.InCity(CITY.copy(code = "3550308")))
        repeat(2) { memory.missions(near) }
        coVerify(exactly = 4) { community.missions(any()) }
    }

    @Test
    fun `an open program and a failure are never remembered`() = runTest {
        coEvery { coins.wallet("a") } returns wallet(enabled = true)
        coEvery { community.missions(city) } returns CoinsResult.Ok(MissionList(20, emptyList()))
        coEvery { community.guardian("s") } returns CoinsResult.Ok(null)
        CoinsFailure.entries.filter { it != CoinsFailure.OFF }.forEach { failure ->
            coEvery { community.goal(CITY) } returns CoinsResult.Failed(failure)
            assertEquals(CoinsResult.Failed(failure), memory.goal(CITY))
        }
        repeat(2) {
            memory.wallet("a")
            memory.missions(city)
            memory.guardian("s")
        }
        coVerify(exactly = 2) {
            coins.wallet("a")
            community.missions(city)
            community.guardian("s")
        }
        coVerify(exactly = CoinsFailure.entries.size - 1) { community.goal(CITY) }
    }

    @Test
    fun `a command always goes to the server and asks everything again`() = runTest {
        coEvery { coins.wallet("a") } returns off
        coEvery { coins.join("a", "i", "t") } returns off
        coEvery { coins.leave("a") } returns CoinsResult.Ok(CoinsMembership(false))
        coEvery { coins.showGuardian("a", true) } returns off
        coEvery { coins.redeem("a", "o", "op") } returns off
        val commands = listOf<suspend () -> Any>(
            { memory.join("a", "i", "t") }, { memory.leave("a") }, { memory.showGuardian("a", true) }, { memory.redeem("a", "o", "op") },
        )
        memory.wallet("a")
        commands.forEach {
            it()
            repeat(2) { memory.wallet("a") }
        }
        coVerify(exactly = commands.size + 1) { coins.wallet("a") }
    }
}
