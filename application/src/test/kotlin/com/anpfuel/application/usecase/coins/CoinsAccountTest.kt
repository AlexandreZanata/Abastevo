package com.anpfuel.application.usecase.coins

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.coins.CoinsExchange
import com.anpfuel.domain.coins.CoinsExchangeReason
import com.anpfuel.domain.coins.CoinsExchangeStore
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsFirstExchange
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsInstallation
import com.anpfuel.domain.coins.CoinsLedgerEntry
import com.anpfuel.domain.coins.CoinsLedgerKind
import com.anpfuel.domain.coins.CoinsLedgerPage
import com.anpfuel.domain.coins.CoinsLimits
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsOffer
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsSnapshot
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CoinsWalletView
import com.anpfuel.domain.coins.joined
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

internal val NOW: Instant = Instant.parse("2026-12-22T15:00:00Z")

internal class Sessions(var account: String? = "a") : AuthSessionStore {
    override fun save(session: PortableAuth.Session) = error("unused")
    override fun load() = account?.let { PortableAuth.Session("family", it, "access", "refresh", 0, 0) }
    override fun clear() { account = null }
}

internal class Snapshots(var kept: CoinsSnapshot? = null) : CoinsSnapshotStore {
    override fun load(accountId: String) = kept?.takeIf { it.accountId == accountId }
    override fun save(snapshot: CoinsSnapshot) { kept = snapshot }
    override fun clear() { kept = null }
}

internal class Exchanges(var open: CoinsExchange? = null, var writes: Boolean = true) : CoinsExchangeStore {
    override fun load() = open
    override fun save(exchange: CoinsExchange) = writes.also { if (it) open = exchange }
    override fun clear() { open = null }
}

internal fun wallet(joined: Boolean = true, balance: Int = 65) = CoinsWallet(
    true, "terms-1", CoinsMembership(joined), balance, 20, CoinsLimits(1, 3, null, 45, 100, null),
    CoinsFirstExchange(true, null, 5, 5, 3, 3),
    listOf(CoinsOffer("premium-7d", 100, 7, false, CoinsExchangeReason.INSUFFICIENT_BALANCE)), null, emptyList(),
)

class CoinsAccountTest {
    private val gateway = mockk<CoinsGateway>()
    private val sessions = Sessions()
    private val snapshots = Snapshots()
    private var installationsAsked = 0
    private var installationId: String? = "installation"
    private val installation = object : CoinsInstallation {
        override fun forJoining(): String? { installationsAsked++; return installationId }
    }
    private var ids = 0
    private val exchanges = Exchanges()
    private fun process() = CoinsAccount(gateway, snapshots, exchanges, installation, sessions, { NOW }, { "op-${++ids}" })
    private val account = process()

    @Test
    fun `wallet is kept and marked as last known when the network fails`() = runTest {
        assertNull(account.lastKnown())
        coEvery { gateway.wallet("a") } returns CoinsResult.Ok(wallet())
        assertEquals(CoinsWalletView.Current(wallet()), account.wallet())
        assertEquals(CoinsSnapshot("a", true, true, 65, 20, NOW), snapshots.kept)
        listOf(CoinsFailure.OFFLINE, CoinsFailure.UNAVAILABLE).forEach { failure ->
            coEvery { gateway.wallet("a") } returns CoinsResult.Failed(failure)
            assertEquals(CoinsWalletView.LastKnown(snapshots.kept!!, wallet(), failure), account.wallet())
        }
        val restarted = process()
        assertEquals(CoinsWalletView.LastKnown(snapshots.kept!!, null, CoinsFailure.UNAVAILABLE), restarted.wallet())
        assertEquals(65, restarted.lastKnown()?.snapshot?.balance)
        assertEquals(0, installationsAsked)
    }

    @Test
    fun `another account never sees the wallet of the first one`() = runTest {
        coEvery { gateway.wallet("a") } returns CoinsResult.Ok(wallet())
        account.wallet()
        sessions.account = "b"
        coEvery { gateway.wallet("b") } returns CoinsResult.Failed(CoinsFailure.OFFLINE)
        assertNull(account.lastKnown())
        assertEquals(CoinsWalletView.Failed(CoinsFailure.OFFLINE), account.wallet())
        sessions.account = null
        assertNull(account.wallet())
        assertFalse(account.signedIn)
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), account.join("terms-1"))
        assertEquals(0, installationsAsked)
    }

    @Test
    fun `an answer for an account that left is dropped`() = runTest {
        coEvery { gateway.wallet("a") } coAnswers { sessions.account = "b"; CoinsResult.Ok(wallet()) }
        assertEquals(CoinsWalletView.Failed(CoinsFailure.SESSION_REQUIRED), account.wallet())
        assertNull(snapshots.kept)
        coEvery { gateway.leave("b") } coAnswers { sessions.account = "a"; CoinsResult.Ok(CoinsMembership(false)) }
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), account.leave())
        assertNull(snapshots.kept)
    }

    @Test
    fun `a server without the program ends the membership on the phone`() = runTest {
        snapshots.save(CoinsSnapshot("a", true, true, 65, 0, NOW))
        coEvery { gateway.wallet("a") } returns CoinsResult.Failed(CoinsFailure.OFF)
        assertEquals(CoinsWalletView.Failed(CoinsFailure.OFF), account.wallet())
        assertFalse(snapshots.joined("a"))
    }

    @Test
    fun `joining and leaving change the membership at once`() = runTest {
        coEvery { gateway.join("a", "installation", "terms-1") } returns CoinsResult.Ok(CoinsMembership(true))
        assertEquals(CoinsResult.Ok(CoinsMembership(true)), account.join("terms-1"))
        assertTrue(snapshots.joined("a"))
        coEvery { gateway.wallet("a") } returns CoinsResult.Ok(wallet())
        account.wallet()
        coEvery { gateway.leave("a") } returns CoinsResult.Ok(CoinsMembership(false))
        account.leave()
        assertFalse(snapshots.joined("a"))
        assertEquals(65, snapshots.kept?.balance, "leaving keeps the balance")
        assertEquals(false, account.lastKnown()?.wallet?.membership?.joined)
    }

    @Test
    fun `a refused join changes nothing`() = runTest {
        coEvery { gateway.join(any(), any(), any()) } returns CoinsResult.Failed(CoinsFailure.DEVICE_IN_USE)
        assertEquals(CoinsResult.Failed(CoinsFailure.DEVICE_IN_USE), account.join("terms-1"))
        assertNull(snapshots.kept)
        installationId = null
        assertEquals(CoinsResult.Failed(CoinsFailure.UNAVAILABLE), account.join("terms-1"))
        coVerify(exactly = 1) { gateway.join(any(), any(), any()) }
    }

    @Test
    fun `an exchange without an answer repeats its operation`() = runTest {
        snapshots.save(CoinsSnapshot("a", true, true, 100, 0, NOW))
        val operations = mutableListOf<String>()
        val answers = ArrayDeque(
            listOf(
                CoinsResult.Failed(CoinsFailure.OFFLINE), CoinsResult.Failed(CoinsFailure.UNAVAILABLE),
                CoinsResult.Ok(CoinsRedemption(0, NOW)), CoinsResult.Failed(CoinsFailure.INSUFFICIENT_BALANCE),
                CoinsResult.Failed(CoinsFailure.PREMIUM_ACTIVE),
            ),
        )
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } answers { answers.removeFirst() }
        repeat(5) { account.redeem("premium-7d") }
        assertEquals(listOf("op-1", "op-1", "op-1", "op-2", "op-3"), operations)
        assertEquals(0, snapshots.kept?.balance)
    }

    @Test
    fun `B-BR-COIN-16 a program that closed says nothing about an exchange without an answer`() = runTest {
        val operations = mutableListOf<String>()
        val answers = ArrayDeque(
            listOf(
                CoinsResult.Failed(CoinsFailure.OFF), CoinsResult.Failed(CoinsFailure.OFFLINE), CoinsResult.Failed(CoinsFailure.OFF),
                CoinsResult.Ok(CoinsRedemption(0, NOW)), CoinsResult.Failed(CoinsFailure.OFF),
            ),
        )
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } answers { answers.removeFirst() }
        val told = List(5) { account.redeem("premium-7d") }
        assertEquals(listOf("op-1", "op-2", "op-2", "op-2", "op-3"), operations)
        assertEquals(
            listOf(
                CoinsResult.Failed(CoinsFailure.OFF), CoinsResult.Failed(CoinsFailure.OFFLINE), CoinsResult.Failed(CoinsFailure.UNAVAILABLE),
                CoinsResult.Ok(CoinsRedemption(0, NOW)), CoinsResult.Failed(CoinsFailure.OFF),
            ),
            told,
        )
    }

    @Test
    fun `B-BR-COIN-16 an exchange that was cancelled on its way repeats its operation`() = runTest {
        val operations = mutableListOf<String>()
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } throws CancellationException("screen closed") andThen
            CoinsResult.Failed(CoinsFailure.OFF) andThen CoinsResult.Ok(CoinsRedemption(0, NOW))
        assertThrows<CancellationException> { account.redeem("premium-7d") }
        assertEquals(CoinsResult.Failed(CoinsFailure.UNAVAILABLE), account.redeem("premium-7d"))
        assertEquals(CoinsResult.Ok(CoinsRedemption(0, NOW)), account.redeem("premium-7d"))
        assertEquals(listOf("op-1", "op-1", "op-1"), operations)
    }

    /** The screen says "try again: your coins are never spent twice", also to somebody who has coins for two exchanges. */
    @Test
    fun `B-BR-COIN-16 a repeated tap confirms the lost exchange and never makes a second one`() = runTest {
        val week = NOW.plusSeconds(7 * 86_400)
        val operations = mutableListOf<String>()
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } returns CoinsResult.Failed(CoinsFailure.OFFLINE) andThen
            CoinsResult.Ok(CoinsRedemption(100, week))
        coEvery { gateway.wallet("a") } returns CoinsResult.Ok(wallet(balance = 200))
        account.wallet()
        account.redeem("premium-7d")
        coEvery { gateway.wallet("a") } returns CoinsResult.Ok(wallet(balance = 100).copy(premiumUntil = week))
        account.wallet()
        assertEquals(CoinsResult.Ok(CoinsRedemption(100, week)), account.redeem("premium-7d"))
        assertEquals(listOf("op-1", "op-1"), operations)
        account.redeem("premium-7d")
        assertEquals("op-2", operations.last())
    }

    private fun page(vararg entries: CoinsLedgerEntry) = CoinsResult.Ok(CoinsLedgerPage(entries.toList(), null))
    private fun earned(sequence: Long) = CoinsLedgerEntry(sequence, CoinsLedgerKind.EARN, 20, 100, "visit", null, NOW)
    private fun spent(sequence: Long, until: Instant) = CoinsLedgerEntry(sequence, CoinsLedgerKind.REDEEM, -100, 0, null, until, NOW)

    @Test
    fun `B-BR-COIN-16 the ledger tells the result of a lost exchange once and the next one is new`() = runTest {
        val week = NOW.plusSeconds(7 * 86_400)
        val operations = mutableListOf<String>()
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } returns CoinsResult.Failed(CoinsFailure.OFFLINE) andThen
            CoinsResult.Ok(CoinsRedemption(0, week.plusSeconds(1)))
        coEvery { gateway.ledger("a", null) } returns page(earned(5), spent(1, NOW))
        account.ledger()
        account.redeem("premium-7d")
        assertNull(account.confirmedExchange(), "only an entry newer than the request proves it")
        coEvery { gateway.ledger("a", null) } returns page(spent(6, week), earned(5), spent(1, NOW))
        val restarted = process()
        restarted.ledger()
        sessions.account = "b"
        assertNull(restarted.confirmedExchange())
        sessions.account = "a"
        assertEquals(week, restarted.confirmedExchange())
        assertNull(restarted.confirmedExchange())
        restarted.redeem("premium-7d")
        assertEquals(listOf("op-1", "op-2"), operations)
    }

    @Test
    fun `B-BR-COIN-16 a repetition whose days are over makes the exchange that the person asks for now`() = runTest {
        val operations = mutableListOf<String>()
        val past = CoinsResult.Ok(CoinsRedemption(0, NOW.minusSeconds(1)))
        val fresh = CoinsResult.Ok(CoinsRedemption(0, NOW.plusSeconds(7 * 86_400)))
        exchanges.open = CoinsExchange("a", "premium-7d", "lost")
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } returnsMany listOf(past, past, fresh)
        coEvery { gateway.wallet("a") } returns CoinsResult.Failed(CoinsFailure.OFFLINE) andThen CoinsResult.Ok(wallet(balance = 100))
        assertEquals(CoinsResult.Failed(CoinsFailure.UNAVAILABLE), account.redeem("premium-7d"))
        assertEquals("lost", exchanges.open?.operationId, "nothing is decided without the server")
        assertEquals(fresh, account.redeem("premium-7d"))
        assertEquals(listOf("lost", "lost", "op-1"), operations)
        assertNull(exchanges.open)
    }

    @Test
    fun `B-BR-COIN-16 a phone clock that runs ahead never spends twice`() = runTest {
        val operations = mutableListOf<String>()
        val done = CoinsResult.Ok(CoinsRedemption(100, NOW.minusSeconds(1)))
        exchanges.open = CoinsExchange("a", "premium-7d", "lost")
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } returns done
        coEvery { gateway.wallet("a") } returns CoinsResult.Ok(wallet(balance = 100).copy(premiumUntil = NOW.minusSeconds(1)))
        assertEquals(done, account.redeem("premium-7d"))
        assertEquals(listOf("lost"), operations)
    }

    @Test
    fun `an exchange without an answer survives the process and a program that is off`() = runTest {
        val operations = mutableListOf<String>()
        val answers = ArrayDeque(
            listOf(
                CoinsResult.Failed(CoinsFailure.OFFLINE), CoinsResult.Failed(CoinsFailure.OFF), CoinsResult.Ok(CoinsRedemption(0, NOW)),
                CoinsResult.Failed(CoinsFailure.OFF),
            ),
        )
        coEvery { gateway.redeem("a", "premium-7d", capture(operations)) } answers { answers.removeFirst() }
        coEvery { gateway.wallet("a") } returns CoinsResult.Failed(CoinsFailure.OFF)
        account.redeem("premium-7d")
        assertEquals(CoinsExchange("a", "premium-7d", "op-1"), exchanges.open)
        process().wallet()
        // Off refuses before it looks for the earlier exchange, so nothing is known yet.
        assertEquals(CoinsResult.Failed(CoinsFailure.UNAVAILABLE), process().redeem("premium-7d"))
        assertEquals(CoinsResult.Ok(CoinsRedemption(0, NOW)), process().redeem("premium-7d"))
        assertNull(exchanges.open)
        assertEquals(CoinsResult.Failed(CoinsFailure.OFF), process().redeem("premium-7d"))
        assertEquals(listOf("op-1", "op-1", "op-1", "op-2"), operations)
    }

    @Test
    fun `an exchange that the phone cannot remember is not sent`() = runTest {
        exchanges.writes = false
        assertEquals(CoinsResult.Failed(CoinsFailure.UNAVAILABLE), account.redeem("premium-7d"))
        coVerify(exactly = 0) { gateway.redeem(any(), any(), any()) }
    }

    @Test
    fun `an open exchange belongs to its account`() = runTest {
        val operations = mutableListOf<String>()
        coEvery { gateway.redeem(any(), any(), capture(operations)) } returns CoinsResult.Failed(CoinsFailure.OFFLINE)
        account.redeem("premium-7d")
        sessions.account = "b"
        account.redeem("premium-7d")
        assertNotEquals(operations[0], operations[1])
    }

    @Test
    fun `guardian switch and ledger pass through`() = runTest {
        coEvery { gateway.showGuardian("a", true) } returns CoinsResult.Ok(CoinsMembership(true, showGuardian = true))
        assertEquals(CoinsResult.Ok(CoinsMembership(true, true)), account.showGuardian(true))
        coEvery { gateway.ledger("a", 9) } returns CoinsResult.Ok(CoinsLedgerPage(emptyList(), null))
        assertEquals(CoinsResult.Ok(CoinsLedgerPage(emptyList(), null)), account.ledger(9))
    }
}
