package com.anpfuel.application.usecase.coins

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.coins.CoinsExchange
import com.anpfuel.domain.coins.CoinsExchangeStore
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsInstallation
import com.anpfuel.domain.coins.CoinsLedgerEntry
import com.anpfuel.domain.coins.CoinsLedgerKind
import com.anpfuel.domain.coins.CoinsLedgerPage
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsSnapshot
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CoinsWalletView
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * The signed-in person's side of Abastevo Coins: wallet, joining, leaving,
 * guardian title and exchange. Keep one instance per process: it remembers
 * the wallet for a moment without network. The operation of an exchange whose
 * answer got lost is on disk, so that a second try never spends twice, also
 * after the app closed.
 */
class CoinsAccount(
    private val gateway: CoinsGateway,
    private val snapshots: CoinsSnapshotStore,
    private val exchanges: CoinsExchangeStore,
    private val installation: CoinsInstallation,
    private val sessions: AuthSessionStore,
    private val clock: () -> Instant = Instant::now,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) {
    private data class Read(val owner: String, val wallet: CoinsWallet)
    private data class Newest(val owner: String, val entries: List<CoinsLedgerEntry>)

    private val exchangeLock = Mutex()
    @Volatile private var read: Read? = null

    /** The first page of the ledger, as last read. */
    @Volatile private var newest: Newest? = null

    val signedIn: Boolean get() = owner() != null

    /** The account that the next call speaks for; what a screen keeps belongs to it alone. */
    fun owner(): String? = sessions.load()?.accountId?.takeIf { it.isNotBlank() }

    /** What the phone already knows, for the first frame. */
    fun lastKnown(): CoinsWalletView.LastKnown? = owner()?.let { lastKnown(it, CoinsFailure.OFFLINE) }

    /** Null without an account. */
    suspend fun wallet(): CoinsWalletView? {
        val owner = owner() ?: return null
        val answer = gateway.wallet(owner)
        if (owner() != owner) return CoinsWalletView.Failed(CoinsFailure.SESSION_REQUIRED)
        return when (answer) {
            is CoinsResult.Ok -> {
                read = Read(owner, answer.value)
                snapshots.save(CoinsSnapshot.of(owner, answer.value, clock()))
                CoinsWalletView.Current(answer.value)
            }
            is CoinsResult.Failed -> {
                // A server without the program has no member, so no photo carries a position either.
                if (answer.failure == CoinsFailure.OFF) {
                    read = null
                    snapshots.clear()
                }
                lastKnown(owner, answer.failure)?.takeIf { answer.failure.transient } ?: CoinsWalletView.Failed(answer.failure)
            }
        }
    }

    suspend fun ledger(before: Long? = null): CoinsResult<CoinsLedgerPage> = asOwner { owner ->
        gateway.ledger(owner, before).also { if (before == null && it is CoinsResult.Ok) newest = Newest(owner, it.value.entries) }
    }

    /** B-BR-COIN-01, -02. [termsVersion] is the one of the rules that the person read. */
    suspend fun join(termsVersion: String): CoinsResult<CoinsMembership> = membership { owner ->
        val id = installation.forJoining()
        if (id == null) CoinsResult.Failed(CoinsFailure.UNAVAILABLE) else gateway.join(owner, id, termsVersion)
    }

    suspend fun leave(): CoinsResult<CoinsMembership> = membership { gateway.leave(it) }

    suspend fun showGuardian(show: Boolean): CoinsResult<CoinsMembership> = membership { gateway.showGuardian(it, show) }

    /** B-BR-COIN-16. An exchange without a clear answer repeats the same operation on the next call. */
    suspend fun redeem(offerId: String): CoinsResult<CoinsRedemption> = exchangeLock.withLock {
        asOwner { owner ->
            val unanswered = exchanges.load()?.takeIf { it.accountId == owner && it.offerId == offerId }
            var answer = send(unanswered ?: started(owner, offerId))
            // A closed program refuses before it looks for an earlier exchange, so it says nothing about that one.
            if (unanswered != null && answer == CoinsResult.Failed(CoinsFailure.OFF)) return@asOwner CoinsResult.Failed(CoinsFailure.UNAVAILABLE)
            if (unanswered != null && answer is CoinsResult.Ok && answer.value.premiumUntil.isBefore(clock())) {
                // The days of the earlier exchange are over, so the person asks for new ones now. The clock of the
                // phone only raises the doubt: with a wrong one this would spend twice, so the server answers it.
                val now = (gateway.wallet(owner) as? CoinsResult.Ok)?.value ?: return@asOwner CoinsResult.Failed(CoinsFailure.UNAVAILABLE)
                if (now.premiumUntil == null) answer = send(started(owner, offerId))
            }
            if (answer !is CoinsResult.Failed || !answer.failure.uncertain) exchanges.clear()
            if (answer is CoinsResult.Ok && owner() == owner) {
                read = null
                snapshots.load(owner)?.let { snapshots.save(it.copy(balance = answer.value.balance, savedAt = clock())) }
            }
            answer
        }
    }

    /**
     * The end of Premium of an exchange without an answer that the ledger read
     * since then shows (B-BR-COIN-16), once: with this the person knows the
     * result, and the next exchange is a new one. Null when nothing is proven.
     */
    suspend fun confirmedExchange(): Instant? = exchangeLock.withLock {
        val owner = owner() ?: return@withLock null
        val open = exchanges.load()?.takeIf { it.accountId == owner } ?: return@withLock null
        val known = open.ledgerBefore ?: return@withLock null
        val until = newest?.takeIf { it.owner == owner }?.entries
            ?.filter { it.kind == CoinsLedgerKind.REDEEM && it.sequence > known }?.mapNotNull { it.premiumUntil }?.maxOrNull()
        until?.also { exchanges.clear() }
    }

    private fun started(owner: String, offerId: String) = CoinsExchange(
        owner, offerId, newId(), newest?.takeIf { it.owner == owner }?.let { it.entries.firstOrNull()?.sequence ?: 0 },
    )

    private suspend fun send(exchange: CoinsExchange): CoinsResult<CoinsRedemption> =
        // An operation that a closed app would forget is not sent at all.
        if (exchanges.save(exchange)) gateway.redeem(exchange.accountId, exchange.offerId, exchange.operationId)
        else CoinsResult.Failed(CoinsFailure.UNAVAILABLE)

    private suspend fun membership(call: suspend (String) -> CoinsResult<CoinsMembership>): CoinsResult<CoinsMembership> =
        asOwner { owner ->
            val answer = call(owner)
            if (answer is CoinsResult.Ok && owner() == owner) {
                read = read?.takeIf { it.owner == owner }?.let { it.copy(wallet = it.wallet.copy(membership = answer.value)) }
                val before = snapshots.load(owner) ?: CoinsSnapshot(owner, true, false, 0, 0, clock())
                snapshots.save(before.copy(joined = answer.value.joined))
            }
            answer
        }

    private suspend fun <T> asOwner(call: suspend (String) -> CoinsResult<T>): CoinsResult<T> {
        val owner = owner() ?: return CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED)
        val answer = call(owner)
        return if (owner() == owner) answer else CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED)
    }

    private fun lastKnown(owner: String, failure: CoinsFailure): CoinsWalletView.LastKnown? =
        snapshots.load(owner)?.let { CoinsWalletView.LastKnown(it, read?.takeIf { kept -> kept.owner == owner }?.wallet, failure) }

    /** The server may have done it. */
    private val CoinsFailure.uncertain: Boolean get() = transient || this == CoinsFailure.SESSION_REQUIRED
}
