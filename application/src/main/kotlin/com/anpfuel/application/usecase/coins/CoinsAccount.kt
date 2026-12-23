package com.anpfuel.application.usecase.coins

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsInstallation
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
 * the wallet for a moment without network and the operation of an exchange
 * whose answer got lost, so that a second tap never spends twice.
 */
class CoinsAccount(
    private val gateway: CoinsGateway,
    private val snapshots: CoinsSnapshotStore,
    private val installation: CoinsInstallation,
    private val sessions: AuthSessionStore,
    private val clock: () -> Instant = Instant::now,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) {
    private data class Read(val owner: String, val wallet: CoinsWallet)

    /** [asked] is set once a request left without a clear answer yet: the server may have done it. */
    private data class Exchange(val owner: String, val offerId: String, val operationId: String, val asked: Boolean = false)

    private val exchangeLock = Mutex()
    @Volatile private var read: Read? = null
    private var open: Exchange? = null

    val signedIn: Boolean get() = owner() != null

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
                if (answer.failure == CoinsFailure.OFF) forget()
                lastKnown(owner, answer.failure)?.takeIf { answer.failure.transient } ?: CoinsWalletView.Failed(answer.failure)
            }
        }
    }

    suspend fun ledger(before: Long? = null): CoinsResult<CoinsLedgerPage> = asOwner { gateway.ledger(it, before) }

    /** B-BR-COIN-01, -02. [termsVersion] is the one of the rules that the person read. */
    suspend fun join(termsVersion: String): CoinsResult<CoinsMembership> = membership { owner ->
        val id = installation.forJoining()
        if (id == null) CoinsResult.Failed(CoinsFailure.UNAVAILABLE) else gateway.join(owner, id, termsVersion)
    }

    suspend fun leave(): CoinsResult<CoinsMembership> = membership { gateway.leave(it) }

    suspend fun showGuardian(show: Boolean): CoinsResult<CoinsMembership> = membership { gateway.showGuardian(it, show) }

    /**
     * B-BR-COIN-16. An exchange without a clear answer repeats the same operation on the next call. When the wallet
     * that was read since then already shows its Premium time, this call is for one more exchange and makes it.
     */
    suspend fun redeem(offerId: String): CoinsResult<CoinsRedemption> = exchangeLock.withLock {
        asOwner { owner ->
            val unanswered = open?.takeIf { it.owner == owner && it.offerId == offerId }
            val shown = read?.takeIf { it.owner == owner }?.wallet?.premiumUntil
            val answer = exchange(unanswered ?: Exchange(owner, offerId, newId()))
            val known = answer is CoinsResult.Ok && shown != null && answer.value.premiumUntil <= shown
            if (unanswered != null && known && owner() == owner) exchange(Exchange(owner, offerId, newId())) else answer
        }
    }

    private suspend fun exchange(exchange: Exchange): CoinsResult<CoinsRedemption> {
        val owner = exchange.owner
        open = exchange.copy(asked = true)
        val answer = gateway.redeem(owner, exchange.offerId, exchange.operationId)
        // A closed program refuses before it looks for an earlier exchange, so it says nothing about that one.
        if (exchange.asked && answer == CoinsResult.Failed(CoinsFailure.OFF)) return CoinsResult.Failed(CoinsFailure.UNAVAILABLE)
        if (answer !is CoinsResult.Failed || !answer.failure.uncertain) open = null
        if (answer is CoinsResult.Ok && owner() == owner) {
            read = null
            snapshots.load(owner)?.let { snapshots.save(it.copy(balance = answer.value.balance, savedAt = clock())) }
        }
        return answer
    }

    /** Call it when the account leaves the phone. */
    fun forget() {
        read = null
        snapshots.clear()
    }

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

    private fun owner(): String? = sessions.load()?.accountId?.takeIf { it.isNotBlank() }

    /** The server may have done it. */
    private val CoinsFailure.uncertain: Boolean get() = transient || this == CoinsFailure.SESSION_REQUIRED
}
